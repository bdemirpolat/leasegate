//go:build integration

package service

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/testdb"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	cfg := testdb.Config(t)
	svc, err := New(t.Context(), cfg, testdb.Box(t, cfg), slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(func() {
		if err := svc.Close(context.Background()); err != nil { // t.Context() is done in cleanup
			t.Errorf("Close() error = %v", err)
		}
	})
	return svc
}

func auditActions(t *testing.T, svc *Service) []string {
	t.Helper()
	cur, err := svc.db.Collection(model.AuditEventCollection).Find(t.Context(), bson.D{})
	if err != nil {
		t.Fatalf("read audit events: %v", err)
	}
	var events []model.AuditEvent
	if err := cur.All(t.Context(), &events); err != nil {
		t.Fatalf("decode audit events: %v", err)
	}
	actions := make([]string, len(events))
	for i, e := range events {
		actions[i] = e.Action
	}
	return actions
}

func TestSetupTokenFlow(t *testing.T) {
	svc := newTestService(t)
	ctx := t.Context()

	status, err := svc.GetSetupStatus(ctx)
	if err != nil || status.Completed {
		t.Fatalf("GetSetupStatus() on a new database = %+v, %v; want not completed", status, err)
	}

	first, err := svc.PrepareSetup(ctx)
	if err != nil || first == "" {
		t.Fatalf("PrepareSetup() = %q, %v; want a token", first, err)
	}
	if err := svc.VerifySetupToken(ctx, VerifySetupTokenInput{Token: first}); err != nil {
		t.Fatalf("VerifySetupToken(first) error = %v", err)
	}

	// A restart makes a new token; the old one stops working.
	second, err := svc.PrepareSetup(ctx)
	if err != nil || second == "" || second == first {
		t.Fatalf("PrepareSetup() again = %q, %v; want a new token", second, err)
	}
	if err := svc.VerifySetupToken(ctx, VerifySetupTokenInput{Token: first}); !errors.Is(err, errInvalidSetupToken) {
		t.Fatalf("VerifySetupToken(old token) error = %v, want errInvalidSetupToken", err)
	}
	if err := svc.VerifySetupToken(ctx, VerifySetupTokenInput{Token: second}); err != nil {
		t.Fatalf("VerifySetupToken(second) error = %v", err)
	}

	want := []string{model.ActionSetupTokenCreated, model.ActionSetupTokenCreated, model.ActionSetupTokenRejected}
	if got := auditActions(t, svc); !slices.Equal(got, want) {
		t.Fatalf("audit actions = %v, want %v", got, want)
	}

	// The token is stored only as a hash.
	var setup model.Setup
	if err := svc.db.Collection(model.SettingsCollection).FindOne(ctx, bson.D{{Key: "_id", Value: model.SetupID}}).Decode(&setup); err != nil {
		t.Fatalf("read setup: %v", err)
	}
	if string(setup.TokenHash) == second || len(setup.TokenHash) != 32 {
		t.Fatalf("token_hash = %x, want a 32-byte hash, not the token", setup.TokenHash)
	}
}

func TestSetupCompleted(t *testing.T) {
	svc := newTestService(t)
	ctx := t.Context()
	token, err := svc.PrepareSetup(ctx)
	if err != nil {
		t.Fatalf("PrepareSetup() error = %v", err)
	}
	// The first admin login (next plan step) sets completed_at; simulate it.
	_, err = svc.db.Collection(model.SettingsCollection).UpdateOne(ctx,
		bson.D{{Key: "_id", Value: model.SetupID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "completed_at", Value: time.Now()}}}})
	if err != nil {
		t.Fatalf("mark setup completed: %v", err)
	}

	if status, err := svc.GetSetupStatus(ctx); err != nil || !status.Completed {
		t.Fatalf("GetSetupStatus() = %+v, %v; want completed", status, err)
	}
	if err := svc.VerifySetupToken(ctx, VerifySetupTokenInput{Token: token}); !errors.Is(err, errSetupCompleted) {
		t.Fatalf("VerifySetupToken() after setup = %v, want errSetupCompleted", err)
	}
	if again, err := svc.PrepareSetup(ctx); err != nil || again != "" {
		t.Fatalf("PrepareSetup() after setup = %q, %v; want no token", again, err)
	}
}

func TestIndexes(t *testing.T) {
	svc := newTestService(t)
	for collection, models := range indexes {
		specs, err := svc.db.Collection(collection).Indexes().ListSpecifications(t.Context())
		if err != nil {
			t.Fatalf("list indexes of %s: %v", collection, err)
		}
		if got, want := len(specs), len(models)+1; got != want { // +1 for _id
			t.Errorf("%s has %d indexes, want %d", collection, got, want)
		}
	}
}
