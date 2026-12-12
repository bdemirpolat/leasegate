//go:build integration

package service

import (
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
)

func TestRepairIDP(t *testing.T) {
	s := newTestService(t)
	ctx := t.Context()
	now := time.Now()
	s.now = func() time.Time { return now }
	want := func(got, want error) {
		t.Helper()
		(&company{Service: s, t: t}).want(got, want)
	}
	_, err := s.PrepareRepair(ctx)
	if err == nil {
		t.Fatal("PrepareRepair() before setup = nil error")
	}
	_, err = s.db.Collection(model.SettingsCollection).InsertOne(ctx, model.Setup{ID: model.SetupID, CompletedAt: &now})
	want(err, nil)
	_, err = s.db.Collection(model.IDPCollection).InsertOne(ctx, model.IDP{ID: "acme", ClientID: "old", Enabled: true})
	want(err, nil)

	token, err := s.PrepareRepair(ctx)
	want(err, nil)
	in := RepairIDPInput{Token: "wrong", IDPID: "acme", ClientSecret: "new-secret"}
	want(s.RepairIDP(ctx, in), errInvalidRepairToken)
	in.Token = token
	in.IDPID = "nobody"
	want(s.RepairIDP(ctx, in), errIDPNotAvailable) // the token stays
	in.IDPID = "acme"
	want(s.RepairIDP(ctx, in), nil)
	want(s.RepairIDP(ctx, in), errInvalidRepairToken) // once only

	idp, err := findOne[model.IDP](ctx, s.db.Collection(model.IDPCollection), "acme")
	want(err, nil)
	got, err := s.box.Open(idp.ClientSecret, secret.IDPSecret, "acme")
	if err != nil || string(got) != "new-secret" || idp.ClientID != "old" {
		t.Fatalf("IdP = client %q, secret %q, %v; want the old id and the new secret", idp.ClientID, got, err)
	}

	in.Token, err = s.PrepareRepair(ctx)
	want(err, nil)
	now = now.Add(repairTokenLifetime + time.Second)
	want(s.RepairIDP(ctx, in), errInvalidRepairToken)
	n, err := s.db.Collection(model.AuditEventCollection).CountDocuments(ctx, bson.D{{Key: "actor", Value: model.ActorRepair}})
	want(err, nil)
	if n != 4 { // three refused tries and one change
		t.Fatalf("audit has %d repair events, want 4", n)
	}
}
