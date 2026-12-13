package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// SetupStatus tells the web app which screen to show before login.
type SetupStatus struct {
	Completed bool `json:"completed"`
	// IDPs are the enabled IdPs, one login button each.
	IDPs []LoginOption `json:"idps"`
	// PasswordLogin shows the email and password form.
	PasswordLogin bool `json:"password_login"`
	// RedirectBase + an IdP id is the redirect URI to register at that IdP.
	RedirectBase string `json:"redirect_base"`
}

// LoginOption is an IdP on the login page.
type LoginOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// VerifySetupTokenInput is the body of POST /api/setup/verify.
type VerifySetupTokenInput struct {
	Token string `json:"token" validate:"required,max=100"`
}

// PrepareSetup runs on every start. While setup is not finished, it creates
// a new one-time setup token, stores only its hash, and returns it so main
// can print it. Older tokens stop working. Once setup is finished it
// returns "".
func (s *Service) PrepareSetup(ctx context.Context) (string, error) {
	setup, err := s.setup(ctx)
	if err != nil {
		return "", err
	}
	if setup.CompletedAt != nil {
		return "", nil
	}

	token := rand.Text()
	hash := sha256.Sum256([]byte(token))
	err = s.inTx(ctx, func(ctx context.Context) error {
		_, err := s.db.Collection(model.SettingsCollection).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: model.SetupID}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "token_hash", Value: hash[:]}}}},
			options.UpdateOne().SetUpsert(true))
		if err != nil {
			return fmt.Errorf("save setup token: %w", err)
		}
		return s.audit(ctx, model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionSetupTokenCreated})
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// GetSetupStatus reports whether setup is finished and which IdPs can be used to log in.
func (s *Service) GetSetupStatus(ctx context.Context) (SetupStatus, error) {
	setup, err := s.setup(ctx)
	if err != nil {
		return SetupStatus{}, err
	}
	docs, err := s.findIDPs(ctx, bson.D{{Key: "enabled", Value: true}})
	if err != nil {
		return SetupStatus{}, err
	}
	res := SetupStatus{Completed: setup.CompletedAt != nil, IDPs: []LoginOption{}, RedirectBase: s.redirectBase}
	for _, d := range docs {
		if d.Kind == model.KindPassword {
			res.PasswordLogin = true
		} else {
			res.IDPs = append(res.IDPs, LoginOption{ID: d.ID, Name: d.Name})
		}
	}
	return res, nil
}

// VerifySetupToken checks a setup token. Rejected tokens are written to the
// audit log, because they can mean someone is trying to take over setup.
func (s *Service) VerifySetupToken(ctx context.Context, in VerifySetupTokenInput) error {
	setup, err := s.setup(ctx)
	if err != nil {
		return err
	}
	if setup.CompletedAt != nil {
		return errSetupCompleted
	}
	hash := sha256.Sum256([]byte(in.Token))
	if subtle.ConstantTimeCompare(hash[:], setup.TokenHash) != 1 {
		if err := s.audit(ctx, model.AuditEvent{Actor: model.ActorSetup, Action: model.ActionSetupTokenRejected}); err != nil {
			return err
		}
		return errInvalidSetupToken
	}
	return nil
}

// finishSetup closes the setup. Call it inside inTx.
func (s *Service) finishSetup(ctx context.Context) error {
	_, err := s.db.Collection(model.SettingsCollection).UpdateOne(ctx,
		bson.D{{Key: "_id", Value: model.SetupID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "completed_at", Value: s.now()}}}},
		options.UpdateOne().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("finish setup: %w", err)
	}
	return nil
}

// setup reads the setup document. Before the first PrepareSetup it does not
// exist yet, which means "not finished, no token".
func (s *Service) setup(ctx context.Context) (model.Setup, error) {
	var setup model.Setup
	err := s.db.Collection(model.SettingsCollection).
		FindOne(ctx, bson.D{{Key: "_id", Value: model.SetupID}}).Decode(&setup)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return model.Setup{}, fmt.Errorf("read setup state: %w", err)
	}
	return setup, nil
}
