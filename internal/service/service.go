// Package service holds the business logic of leasegate.
package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	"github.com/bdemirpolat/leasegate/internal/config"
	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
	"github.com/bdemirpolat/leasegate/internal/telemetry"
)

// Service holds the dependencies of the business logic. Build it once with New.
type Service struct {
	client    *mongo.Client
	db        *mongo.Database
	box       *secret.Box
	publicURL string // for links in emails
	listen    string // shown on the settings page
	level     *LogLevel
	// Monitoring (design 8.2 and 8.4).
	tel           *telemetry.Telemetry
	monitorListen string
	monitor       atomic.Pointer[model.Monitoring] // the last settings that were read
	redirectBase  string                           // OIDC redirect URL without the IdP id
	log           *slog.Logger
	now           func() time.Time // replaced in tests

	providersMu sync.Mutex
	providers   map[string]cachedProvider // by IdP id, loaded on first use

	wake    chan struct{} // tells the revoke job not to wait for its next turn
	hashing chan struct{} // limits password checks at the same time
}

// New connects to the metadata database and checks that it can be used.
// box encrypts stored secrets; main makes it from LEASEGATE_SECRET_KEY.
// tel may be nil: then nothing is sent anywhere.
func New(ctx context.Context, cfg config.Config, box *secret.Box, log *slog.Logger, tel *telemetry.Telemetry) (*Service, error) {
	if tel == nil {
		var err error
		if tel, err = telemetry.New("test"); err != nil {
			return nil, fmt.Errorf("start telemetry: %w", err)
		}
	}
	client, err := mongo.Connect(options.Client().
		ApplyURI(cfg.DatabaseURI).
		SetMonitor(tel.CommandMonitor()).
		SetTimeout(10 * time.Second)) // default for every operation without its own deadline
	if err != nil {
		return nil, fmt.Errorf("connect to metadata database: %w", err)
	}
	s := &Service{
		client:        client,
		db:            client.Database(cfg.DatabaseName),
		box:           box,
		publicURL:     cfg.PublicURL,
		listen:        cfg.Listen,
		tel:           tel,
		monitorListen: cfg.MonitorListen,
		level:         new(LogLevel),
		redirectBase:  cfg.PublicURL + CallbackPath,
		providers:     map[string]cachedProvider{},
		wake:          make(chan struct{}, 1),
		hashing:       make(chan struct{}, hashAtOnce),
		log:           log,
		now:           time.Now,
	}
	if err := s.checkDatabase(ctx); err != nil {
		_ = client.Disconnect(ctx) // the check error is the one that matters
		return nil, err
	}
	if err := s.ensureIndexes(ctx); err != nil {
		_ = client.Disconnect(ctx)
		return nil, err
	}
	if err := s.addQueryClusters(ctx); err != nil {
		_ = client.Disconnect(ctx)
		return nil, err
	}
	if err := s.adoptOwner(ctx); err != nil {
		_ = client.Disconnect(ctx)
		return nil, err
	}
	log.Info("connected to metadata database", "database", cfg.DatabaseName)
	tel.UseState(s.state)
	return s, nil
}

// Telemetry holds the numbers of this server.
func (s *Service) Telemetry() *telemetry.Telemetry { return s.tel }

// Close closes the database connections.
func (s *Service) Close(ctx context.Context) error {
	return s.client.Disconnect(ctx)
}

// Ping checks that the metadata database answers.
func (s *Service) Ping(ctx context.Context) error {
	return s.client.Ping(ctx, readpref.Primary())
}

// inTx runs fn in one transaction. fn must use the ctx it gets, so its
// writes join the transaction. The driver may run fn more than once.
func (s *Service) inTx(ctx context.Context, fn func(ctx context.Context) error) error {
	sess, err := s.client.StartSession()
	if err != nil {
		return fmt.Errorf("start session: %w", err)
	}
	defer sess.EndSession(ctx)
	var events []model.AuditEvent // logged only if they are saved
	_, err = sess.WithTransaction(context.WithValue(ctx, txEventsKey{}, &events), func(ctx context.Context) (any, error) {
		events = events[:0] // the driver may run fn again
		return nil, fn(ctx)
	})
	if err != nil {
		return err
	}
	for _, e := range events {
		s.logEvent(ctx, e)
	}
	return nil
}

type txEventsKey struct{}

// objectID reads an id from a URL or a form. A bad one is not found.
func objectID(hex string) (bson.ObjectID, error) {
	id, err := bson.ObjectIDFromHex(hex)
	if err != nil {
		return bson.NilObjectID, errNotFound
	}
	return id, nil
}

// newToken makes a random token and the hash that is stored for it.
func newToken() (string, []byte) {
	token := rand.Text()
	return token, tokenHash(token)
}

func tokenHash(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

// readSetting reads a settings document. found is false when it was never saved.
func readSetting[T any](ctx context.Context, s *Service, id string) (doc T, found bool, err error) {
	doc, err = findOne[T](ctx, s.db.Collection(model.SettingsCollection), id)
	if errors.Is(err, errNotFound) {
		return doc, false, nil
	}
	return doc, err == nil, err
}

// saveSetting replaces a settings document, with its audit event.
func (s *Service) saveSetting(ctx context.Context, id string, doc any, event model.AuditEvent) error {
	return s.inTx(ctx, func(ctx context.Context) error {
		_, err := s.db.Collection(model.SettingsCollection).ReplaceOne(ctx, bson.D{{Key: "_id", Value: id}}, doc,
			options.Replace().SetUpsert(true))
		if err != nil {
			return fmt.Errorf("save %s settings: %w", id, err)
		}
		return s.audit(ctx, event)
	})
}

// byName sorts a list by its name field.
var byName = options.Find().SetSort(bson.D{{Key: "name", Value: 1}})

// find reads all documents that match the filter. No match is an empty list,
// never nil, so it becomes [] in JSON.
func find[T any](ctx context.Context, c *mongo.Collection, filter bson.D, opts ...options.Lister[options.FindOptions]) ([]T, error) {
	cur, err := c.Find(ctx, filter, opts...)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", c.Name(), err)
	}
	docs := []T{}
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("read %s: %w", c.Name(), err)
	}
	return docs, nil
}

// findOne reads one document by its _id.
func findOne[T any](ctx context.Context, c *mongo.Collection, id any) (T, error) {
	var doc T
	err := c.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return doc, errNotFound
	}
	if err != nil {
		return doc, fmt.Errorf("read %s: %w", c.Name(), err)
	}
	return doc, nil
}

// checkDatabase makes sure the metadata database answers and supports
// transactions, which every state change needs (design.md section 6).
func (s *Service) checkDatabase(ctx context.Context) error {
	var hello helloResult
	if err := s.client.Database("admin").RunCommand(ctx, bson.D{{Key: "hello", Value: 1}}).Decode(&hello); err != nil {
		return fmt.Errorf("reach metadata database: %w", err)
	}
	if !hello.supportsTransactions() {
		return errors.New("the metadata database must be a replica set or a sharded cluster, " +
			"because leasegate uses transactions; a single-node replica set is enough")
	}
	return nil
}

type helloResult struct {
	SetName string `bson:"setName"`
	Msg     string `bson:"msg"`
}

// supportsTransactions is true for replica set members and mongos routers.
func (h helloResult) supportsTransactions() bool {
	return h.SetName != "" || h.Msg == "isdbgrid"
}
