//go:build integration

package service

import (
	"bytes"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
)

func TestChangeSecretKey(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	newBox, err := secret.New(bytes.Repeat([]byte{9}, 32))
	c.want(err, nil)
	sealed := c.box.Seal([]byte("totp-key"), secret.Authenticator, c.dev.ID.Hex())
	_, err = c.db.Collection(model.AuthenticatorCollection).InsertOne(ctx, model.Authenticator{UserID: c.dev.ID, Secret: sealed})
	c.want(err, nil)
	oldBox := c.box

	c.want(c.ChangeSecretKey(ctx, newBox), nil)
	c.want(c.ChangeSecretKey(ctx, newBox), nil) // again: nothing to move

	app, err := findOne[model.Authenticator](ctx, c.db.Collection(model.AuthenticatorCollection), c.dev.ID)
	c.want(err, nil)
	if _, err := newBox.Open(app.Secret, secret.Authenticator, c.dev.ID.Hex()); err != nil {
		t.Fatalf("the authenticator key does not open with the new key: %v", err)
	}
	if _, err := oldBox.Open(app.Secret, secret.Authenticator, c.dev.ID.Hex()); err == nil {
		t.Fatal("the authenticator key still opens with the old key")
	}
	c.box = newBox
	c.take(c.mustAsk(c.dev)) // the cluster works with the new key

	// A wrong current key changes nothing.
	other, err := secret.New(bytes.Repeat([]byte{5}, 32))
	c.want(err, nil)
	before, err := findOne[model.Cluster](ctx, c.db.Collection(model.ClusterCollection), "prod")
	c.want(err, nil)
	c.box = other
	third, err := secret.New(bytes.Repeat([]byte{6}, 32))
	c.want(err, nil)
	if err := c.ChangeSecretKey(ctx, third); err == nil {
		t.Fatal("ChangeSecretKey() with a wrong current key = nil, want an error")
	}
	after, err := findOne[model.Cluster](ctx, c.db.Collection(model.ClusterCollection), "prod")
	c.want(err, nil)
	if !bytes.Equal(before.URI, after.URI) {
		t.Fatal("a failed change moved a secret")
	}
	n, err := c.db.Collection(model.AuditEventCollection).CountDocuments(ctx, bson.D{{Key: "action", Value: model.ActionSecretKeyChanged}})
	c.want(err, nil)
	if n != 2 {
		t.Fatalf("audit has %d key changes, want 2", n)
	}
	c.box = newBox // so the cleanup can remove the temporary user
}
