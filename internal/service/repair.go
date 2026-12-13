package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
)

const repairTokenLifetime = 30 * time.Minute

// RepairIDPInput is the body of POST /api/repair.
type RepairIDPInput struct {
	Token        string `json:"token" validate:"required,max=100"`
	IDPID        string `json:"idp_id" validate:"required,max=30"`
	ClientID     string `json:"client_id" validate:"max=300"` // empty: keep the old one
	ClientSecret string `json:"client_secret" validate:"required,max=1000"`
}

// PrepareRepair is a server command for when nobody can log in (design 11.6).
// It makes a one-time token that changes only the client of an IdP.
func (s *Service) PrepareRepair(ctx context.Context) (string, error) {
	setup, err := s.setup(ctx)
	if err != nil {
		return "", err
	}
	if setup.CompletedAt == nil {
		return "", errors.New("setup is not finished: use the setup token that the server prints on start")
	}
	token := rand.Text()
	hash := sha256.Sum256([]byte(token))
	err = s.inTx(ctx, func(ctx context.Context) error {
		_, err := s.db.Collection(model.SettingsCollection).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: model.RepairID}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "token_hash", Value: hash[:]}, {Key: "expires_at", Value: s.now().Add(repairTokenLifetime)}}}},
			options.UpdateOne().SetUpsert(true))
		if err != nil {
			return fmt.Errorf("save repair token: %w", err)
		}
		return s.audit(ctx, model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionRepairTokenCreated})
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// RepairIDP changes the client of an IdP with the token of PrepareRepair. The
// token works once. It gives no login and no other rights.
func (s *Service) RepairIDP(ctx context.Context, in RepairIDPInput) error {
	if in.IDPID == model.LocalIDP {
		return errSetByServer
	}
	hash := sha256.Sum256([]byte(in.Token))
	set := bson.D{{Key: "client_secret", Value: s.box.Seal([]byte(in.ClientSecret), secret.IDPSecret, in.IDPID)}}
	if in.ClientID != "" {
		set = append(set, bson.E{Key: "client_id", Value: in.ClientID})
	}
	err := s.inTx(ctx, func(ctx context.Context) error {
		// The token is used up only if the change is saved too.
		err := s.db.Collection(model.SettingsCollection).FindOneAndDelete(ctx, bson.D{
			{Key: "_id", Value: model.RepairID},
			{Key: "token_hash", Value: hash[:]},
			{Key: "expires_at", Value: bson.D{{Key: "$gt", Value: s.now()}}},
		}).Err()
		if errors.Is(err, mongo.ErrNoDocuments) {
			return errInvalidRepairToken
		}
		if err != nil {
			return fmt.Errorf("use repair token: %w", err)
		}
		return s.changeIDP(ctx, model.AuditEvent{Actor: model.ActorRepair}, in.IDPID, model.ActionIDPChanged, set)
	})
	if errors.Is(err, errInvalidRepairToken) {
		if err := s.audit(ctx, model.AuditEvent{Actor: model.ActorRepair, Action: model.ActionRepairRejected}); err != nil {
			return err
		}
	}
	return err
}
