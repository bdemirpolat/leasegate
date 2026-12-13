// Package target creates and removes temporary users on the MongoDB clusters
// that leasegate manages. Its errors never hold a host, port, user name or
// password (design 9.1): driver errors are replaced by our own reasons.
package target

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// authDB is where temporary users and roles live.
const authDB = "admin"

// MongoDB error codes.
const (
	codeUserNotFound = 11
	codeUnauthorized = 13
	codeRoleNotFound = 31
)

// Grant says what a temporary user may do.
type Grant struct {
	Username  string
	Password  string
	Resources []string // "db.collection", or "db.*" for the whole database
	Write     bool     // read is always included
}

// Cluster is a connection to a managed cluster with its admin user.
type Cluster struct {
	uri    string
	client *mongo.Client
	// Writer is the write user of a cluster without temporary users, or nil.
	Writer *Cluster
}

// Connect opens a connection. Nothing is sent until the first command. The
// error never contains the URI, because it holds a password.
func Connect(uri string) (*Cluster, error) {
	client, err := mongo.Connect(clientOptions(uri))
	if err != nil {
		return nil, errors.New("the connection string is not valid")
	}
	return &Cluster{uri: uri, client: client}, nil
}

func clientOptions(uri string) *options.ClientOptions {
	return options.Client().ApplyURI(uri).SetAppName("leasegate").
		SetServerSelectionTimeout(5 * time.Second).SetTimeout(10 * time.Second)
}

// Close closes the connection.
func (c *Cluster) Close(ctx context.Context) {
	_ = c.client.Disconnect(ctx) // only frees local resources
}

// CreateUser creates a role with exactly the granted rights, and a user with
// only that role.
func (c *Cluster) CreateUser(ctx context.Context, g Grant) error {
	actions := bson.A{"find"}
	if g.Write {
		actions = append(actions, "insert", "update", "remove")
	}
	privileges := make(bson.A, len(g.Resources))
	for i, r := range g.Resources {
		db, collection, _ := strings.Cut(r, ".")
		if collection == "*" {
			collection = "" // MongoDB: all collections, but not the system ones
		}
		privileges[i] = bson.D{
			{Key: "resource", Value: bson.D{{Key: "db", Value: db}, {Key: "collection", Value: collection}}},
			{Key: "actions", Value: actions},
		}
	}
	if err := c.run(ctx, bson.D{{Key: "createRole", Value: g.Username}, {Key: "privileges", Value: privileges}, {Key: "roles", Value: bson.A{}}}); err != nil {
		return fmt.Errorf("create role: %w", safe(err))
	}
	if err := c.run(ctx, bson.D{{Key: "createUser", Value: g.Username}, {Key: "pwd", Value: g.Password}, {Key: "roles", Value: bson.A{g.Username}}}); err != nil {
		return fmt.Errorf("create user: %w", safe(err))
	}
	return nil
}

// RemoveUser removes a temporary user, its role and its running operations.
// It can run again after a failure: what is already gone is not an error.
// Dropping the user alone is not enough, see docs/design.md section 12.
func (c *Cluster) RemoveUser(ctx context.Context, username string) error {
	if err := c.run(ctx, bson.D{{Key: "dropUser", Value: username}}); err != nil && !hasCode(err, codeUserNotFound) {
		return fmt.Errorf("drop user: %w", safe(err))
	}
	if err := c.run(ctx, bson.D{{Key: "dropRole", Value: username}}); err != nil && !hasCode(err, codeRoleNotFound) {
		return fmt.Errorf("drop role: %w", safe(err))
	}
	return c.eachServer(ctx, func(server *mongo.Client, isMongos bool) error {
		if isMongos {
			if err := server.Database(authDB).RunCommand(ctx, bson.D{{Key: "invalidateUserCache", Value: 1}}).Err(); err != nil {
				return fmt.Errorf("clear user cache: %w", safe(err))
			}
		}
		return killOps(ctx, server, username)
	})
}

// eachServer calls fn with a direct connection to every mongos router, or to
// every replica set member, because operations and user caches are per server.
// One server that fails does not stop the others.
func (c *Cluster) eachServer(ctx context.Context, fn func(server *mongo.Client, isMongos bool) error) error {
	var hello struct {
		Msg      string   `bson:"msg"`
		Hosts    []string `bson:"hosts"`
		Passives []string `bson:"passives"`
	}
	if err := c.client.Database(authDB).RunCommand(ctx, bson.D{{Key: "hello", Value: 1}}).Decode(&hello); err != nil {
		return fmt.Errorf("say hello: %w", safe(err))
	}
	isMongos := hello.Msg == "isdbgrid"
	hosts := slices.Concat(hello.Hosts, hello.Passives)
	if isMongos {
		cur, err := c.client.Database("config").Collection("mongos").Find(ctx, bson.D{})
		if err != nil {
			return fmt.Errorf("list mongos routers: %w", safe(err))
		}
		var routers []struct {
			Host string    `bson:"_id"`
			Ping time.Time `bson:"ping"`
		}
		if err := cur.All(ctx, &routers); err != nil {
			return fmt.Errorf("list mongos routers: %w", safe(err))
		}
		for _, r := range routers {
			if time.Since(r.Ping) < 10*time.Minute { // the list also keeps routers that are long gone
				hosts = append(hosts, r.Host)
			}
		}
	}
	if len(hosts) == 0 { // a standalone server
		return fn(c.client, isMongos)
	}
	var errs []error
	for i, host := range hosts {
		opts := clientOptions(c.uri)
		opts.ReplicaSet = nil // not with a direct connection to a mongos
		server, err := mongo.Connect(opts.SetHosts([]string{host}).SetDirect(true))
		if err != nil {
			errs = append(errs, fmt.Errorf("server %d of %d: %w", i+1, len(hosts), safe(err)))
			continue
		}
		err = fn(server, isMongos)
		_ = server.Disconnect(ctx) // only frees local resources
		if err != nil {
			errs = append(errs, fmt.Errorf("server %d of %d: %w", i+1, len(hosts), err))
		}
	}
	return errors.Join(errs...)
}

func killOps(ctx context.Context, server *mongo.Client, username string) error {
	cur, err := server.Database(authDB).Aggregate(ctx, mongo.Pipeline{
		{{Key: "$currentOp", Value: bson.D{{Key: "allUsers", Value: true}}}},
		{{Key: "$match", Value: bson.D{{Key: "effectiveUsers.user", Value: username}}}},
		{{Key: "$project", Value: bson.D{{Key: "opid", Value: 1}}}},
	})
	if err != nil {
		return fmt.Errorf("list running operations: %w", safe(err))
	}
	var ops []struct {
		ID any `bson:"opid"` // a number, or "shard:number" on mongos
	}
	if err := cur.All(ctx, &ops); err != nil {
		return fmt.Errorf("list running operations: %w", safe(err))
	}
	for _, op := range ops {
		if err := server.Database(authDB).RunCommand(ctx, bson.D{{Key: "killOp", Value: 1}, {Key: "op", Value: op.ID}}).Err(); err != nil {
			return fmt.Errorf("kill operation: %w", safe(err))
		}
	}
	return nil
}

// PlainHosts returns the hosts that are reached without TLS or without a
// certificate check.
func (c *Cluster) PlainHosts() []string {
	opts := clientOptions(c.uri)
	if opts.TLSConfig != nil && !opts.TLSConfig.InsecureSkipVerify {
		return nil
	}
	hosts := make([]string, len(opts.Hosts))
	for i, h := range opts.Hosts {
		hosts[i] = h
		if name, _, err := net.SplitHostPort(h); err == nil {
			hosts[i] = name
		}
	}
	return hosts
}

// Ping checks that the admin user can log in.
func (c *Cluster) Ping(ctx context.Context) error {
	return safe(c.run(ctx, bson.D{{Key: "ping", Value: 1}}))
}

// ChangePasswordTo sets the password of c's admin user to the one of next.
func (c *Cluster) ChangePasswordTo(ctx context.Context, next *Cluster) error {
	auth := clientOptions(next.uri).Auth
	if auth == nil || auth.Password == "" {
		return errors.New("the connection string has no password")
	}
	var status struct {
		AuthInfo struct {
			Users []struct {
				User string `bson:"user"`
				DB   string `bson:"db"`
			} `bson:"authenticatedUsers"`
		} `bson:"authInfo"`
	}
	if err := c.client.Database(authDB).RunCommand(ctx, bson.D{{Key: "connectionStatus", Value: 1}}).Decode(&status); err != nil {
		return safe(err)
	}
	if len(status.AuthInfo.Users) != 1 {
		return errors.New("the connection string does not log in as one user")
	}
	user := status.AuthInfo.Users[0]
	return safe(c.client.Database(user.DB).RunCommand(ctx, bson.D{{Key: "updateUser", Value: user.User}, {Key: "pwd", Value: auth.Password}}).Err())
}

// WithPassword returns the connection string with another password. The
// password must be safe in a URI, like one from rand.Text.
func WithPassword(uri, password string) string {
	scheme, rest, _ := strings.Cut(uri, "://")
	end := strings.IndexByte(rest, '/')
	if end < 0 {
		end = len(rest)
	}
	at := strings.LastIndexByte(rest[:end], '@')
	if at < 0 {
		return uri // no user: nothing to change
	}
	user, _, _ := strings.Cut(rest[:at], ":")
	return scheme + "://" + user + ":" + password + rest[at:]
}

var errSkipStep = errors.New("step not wanted")

// Step is one step of Check, for the admin who adds the cluster.
type Step struct {
	Name  string `json:"name" bson:"name"`
	Error string `json:"error,omitempty" bson:"error,omitempty"` // the MongoDB error; empty: passed
}

// Check proves that the admin user can do everything leasegate needs. It does
// the real steps with a test user and cleans up. It stops at the first
// failure; ok is true when every step passed. With ownPassword it also checks
// that the admin user can change its password, by setting the same one again.
func (c *Cluster) Check(ctx context.Context, ownPassword bool) (steps []Step, ok bool) {
	g := Grant{Username: "jit_check_" + strings.ToLower(rand.Text()[:12]), Password: rand.Text(), Resources: []string{"leasegate_check.allowed"}}
	var created bool
	for _, step := range []struct {
		name string
		run  func() error
	}{
		{"Connect", func() error { return c.Ping(ctx) }},
		{"The admin user can change its own password", func() error {
			if !ownPassword {
				return errSkipStep
			}
			return c.ChangePasswordTo(ctx, c)
		}},
		{"Create a test user", func() error { created = true; return c.CreateUser(ctx, g) }},
		{"The test user can read only what it should", func() error { return c.checkRights(ctx, g) }},
		// No query of the test user runs, so removing it does not prove this.
		{"The admin user can stop running queries", func() error { return c.checkKillOp(ctx) }},
		{"Remove the test user and its running operations", func() error { return c.RemoveUser(ctx, g.Username) }},
		{"The test user cannot log in any more", func() error {
			err := c.find(ctx, g, "allowed")
			if err == nil {
				return errors.New("the removed user can still read")
			}
			if !isAuthError(err) {
				return safe(err)
			}
			return nil
		}},
	} {
		err := step.run()
		if errors.Is(err, errSkipStep) {
			continue
		}
		if err != nil {
			if created {
				_ = c.RemoveUser(ctx, g.Username) // best effort; the failed step is the one to show
			}
			return append(steps, Step{Name: step.name, Error: err.Error()}), false
		}
		steps = append(steps, Step{Name: step.name})
	}
	return steps, true
}

func (c *Cluster) checkRights(ctx context.Context, g Grant) error {
	if err := c.find(ctx, g, "allowed"); err != nil {
		return fmt.Errorf("read the allowed collection: %w", safe(err))
	}
	err := c.find(ctx, g, "denied")
	if err == nil {
		return errors.New("the test user can read a collection it has no right to; is access control turned on?")
	}
	if !hasCode(err, codeUnauthorized) {
		return fmt.Errorf("read the denied collection: %w", safe(err))
	}
	return nil
}

func (c *Cluster) checkKillOp(ctx context.Context) error {
	_, actions, err := c.ownActions(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(actions, "killop") && !slices.Contains(actions, "anyAction") {
		return fmt.Errorf("%w (killop)", ErrRights)
	}
	return nil
}

// ownActions returns how many users the connection is logged in as, and every
// action they may do somewhere.
func (c *Cluster) ownActions(ctx context.Context) (users int, actions []string, err error) {
	var status struct {
		AuthInfo struct {
			Users      []bson.Raw `bson:"authenticatedUsers"`
			Privileges []struct {
				Actions []string `bson:"actions"`
			} `bson:"authenticatedUserPrivileges"`
		} `bson:"authInfo"`
	}
	cmd := bson.D{{Key: "connectionStatus", Value: 1}, {Key: "showPrivileges", Value: true}}
	if err := c.client.Database(authDB).RunCommand(ctx, cmd).Decode(&status); err != nil {
		return 0, nil, safe(err)
	}
	for _, p := range status.AuthInfo.Privileges {
		actions = append(actions, p.Actions...)
	}
	return len(status.AuthInfo.Users), actions, nil
}

// find reads a collection of the check database as the user of g.
func (c *Cluster) find(ctx context.Context, g Grant, collection string) error {
	client, err := mongo.Connect(clientOptions(c.uri).SetAuth(options.Credential{Username: g.Username, Password: g.Password, AuthSource: authDB}))
	if err != nil {
		return err
	}
	defer client.Disconnect(ctx) //nolint:errcheck // only frees local resources
	err = client.Database("leasegate_check").Collection(collection).FindOne(ctx, bson.D{}).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil
	}
	return err
}

func (c *Cluster) run(ctx context.Context, cmd bson.D) error {
	return c.client.Database(authDB).RunCommand(ctx, cmd).Err()
}

func hasCode(err error, code int) bool {
	var serverErr mongo.ServerError
	return errors.As(err, &serverErr) && serverErr.HasErrorCode(code)
}

// Reasons that trying again does not fix: an admin must change something.
var (
	ErrAuth   = errors.New("wrong user name or password")
	ErrRights = errors.New("the admin user is missing a right")
)

// safe turns a driver or server error into our own reason, because their texts
// can hold a host, a port or a user name. nil stays nil.
func safe(err error) error {
	if err == nil {
		return nil
	}
	var command mongo.CommandError
	msg := err.Error()
	switch {
	case isAuthError(err):
		return ErrAuth
	case strings.Contains(msg, "x509:") || strings.Contains(msg, "tls:"):
		return errors.New("TLS problem: check the certificate and the tls option")
	case hasCode(err, codeUnauthorized):
		return ErrRights
	case mongo.IsTimeout(err) || mongo.IsNetworkError(err) || errors.Is(err, context.Canceled) || strings.Contains(msg, "server selection"):
		return errors.New("cannot connect to the database, or it does not answer in time")
	case errors.As(err, &command) && command.Name != "":
		return fmt.Errorf("the database refused the command (%s)", command.Name) // a fixed name like "IllegalOperation"
	default:
		return errors.New("the database operation failed")
	}
}

// isAuthError is true when a login was refused.
func isAuthError(err error) bool {
	return strings.Contains(err.Error(), "AuthenticationFailed") // the driver has no typed error for this
}

// Actions that a stored user of a cluster without temporary users must not have.
var (
	adminActions = []string{"anyAction", "applyOps", "changePassword", "createRole", "createUser", "dropDatabase", "dropRole", "dropUser",
		"grantRole", "impersonate", "killop", "revokeRole", "shutdown", "updateRole", "updateUser"}
	writeActions = []string{"convertToCapped", "createCollection", "createIndex", "dropCollection", "dropIndex",
		"insert", "remove", "renameCollectionSameDB", "update"}
)

// CheckLimited proves that the stored users of a cluster without temporary users
// can log in and are not stronger than leasegate needs: the read user cannot
// change anything, and neither is an administrator.
func (c *Cluster) CheckLimited(ctx context.Context) (steps []Step, ok bool) {
	// Without access control the rights of a user limit nothing.
	const accessControl = "Access control is on"
	if err := c.checkAccessControl(ctx); err != nil {
		return []Step{{Name: accessControl, Error: err.Error()}}, false
	}
	steps = append(steps, Step{Name: accessControl})
	users := []struct {
		name  string
		conn  *Cluster
		write bool
	}{{"The read user can read, and cannot change data or users", c, false},
		{"The write user can write, and cannot manage users or drop databases", c.Writer, true}}
	for _, u := range users {
		if u.conn == nil {
			continue
		}
		if err := u.conn.checkActions(ctx, u.write); err != nil {
			return append(steps, Step{Name: u.name, Error: err.Error()}), false
		}
		steps = append(steps, Step{Name: u.name})
	}
	return steps, true
}

// checkAccessControl fails when the server answers without any login.
func (c *Cluster) checkAccessControl(ctx context.Context) error {
	opts := clientOptions(c.uri)
	opts.Auth = nil
	client, err := mongo.Connect(opts)
	if err != nil {
		return safe(err)
	}
	defer client.Disconnect(ctx) //nolint:errcheck // only frees local resources
	if client.Database(authDB).RunCommand(ctx, bson.D{{Key: "listDatabases", Value: 1}}).Err() == nil {
		return errors.New("the database answers without a login; turn access control on")
	}
	return nil
}

func (c *Cluster) checkActions(ctx context.Context, write bool) error {
	users, actions, err := c.ownActions(ctx)
	if err != nil {
		return err
	}
	if users != 1 {
		return errors.New("the connection string does not log in as one user")
	}
	forbidden := adminActions
	if !write {
		forbidden = slices.Concat(adminActions, writeActions)
	}
	if i := slices.IndexFunc(actions, func(a string) bool { return slices.Contains(forbidden, a) }); i >= 0 {
		return fmt.Errorf("the user has too many rights (%s)", actions[i])
	}
	need := "find"
	if write {
		need = "insert"
	}
	if !slices.Contains(actions, need) {
		return fmt.Errorf("the user cannot %s anything", need)
	}
	return nil
}

// SameServers is true when uri names the servers this cluster is on.
func (c *Cluster) SameServers(uri string) bool {
	return sameHosts(c.uri, uri)
}

func sameHosts(a, b string) bool {
	schemeA, hostsA, _ := splitURI(a)
	schemeB, hostsB, _ := splitURI(b)
	return schemeA == schemeB && strings.EqualFold(hostsA, hostsB)
}

func splitURI(uri string) (scheme, hosts, query string) {
	scheme, rest, _ := strings.Cut(uri, "://")
	authority, tail, _ := strings.Cut(rest, "/")
	_, query, _ = strings.Cut(tail, "?")
	return scheme, authority[strings.LastIndex(authority, "@")+1:], query
}

// UserURI returns the connection string for a temporary user of this cluster.
func (c *Cluster) UserURI(username, password string) string {
	return userURI(c.uri, username, password)
}

// userURI has the hosts of the admin's connection string, without its user and
// password. Only options that cannot hold a secret are copied.
func userURI(adminURI, username, password string) string {
	scheme, hosts, query := splitURI(adminURI)
	old, _ := url.ParseQuery(query) // the driver has accepted it when the cluster was saved
	q := url.Values{"authSource": {authDB}}
	for key, values := range old {
		switch strings.ToLower(key) {
		case "replicaset", "tls", "ssl", "directconnection", "loadbalanced", "srvservicename":
			q[key] = values
		}
	}
	return scheme + "://" + url.UserPassword(username, password).String() + "@" + hosts + "/?" + q.Encode()
}
