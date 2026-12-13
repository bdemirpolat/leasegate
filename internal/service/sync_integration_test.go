//go:build integration

package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
	"github.com/bdemirpolat/leasegate/internal/testidp"
)

// The directory has the groups and members that newCompany made, so syncing it
// changes only what a test changes.
func companyDirectory() testidp.Directory {
	return testidp.Directory{Loners: []string{"new@x.com"}, Groups: []testidp.Group{
		{ID: "developers", Name: "Developers", Members: []string{"dev@x.com", "both@x.com"}},
		{ID: "leads", Name: "Leads", Members: []string{"lead@x.com", "both@x.com"}},
		{ID: "dba", Name: "DBA", Members: []string{"dba@x.com", "both@x.com"}},
	}}
}

// syncedCompany turns the IdP "acme" into one with group sync against a fake.
func syncedCompany(t *testing.T, kind string) (*company, *testidp.Server) {
	t.Helper()
	c := newCompany(t)
	idp := testidp.New(t)
	idp.SetDirectory(companyDirectory())
	set := bson.D{{Key: "kind", Value: kind}, {Key: "issuer", Value: idp.URL}, {Key: "client_id", Value: testidp.ClientID},
		{Key: "client_secret", Value: c.box.Seal([]byte(testidp.ClientSecret), secret.IDPSecret, "acme")}}
	if kind == "google" {
		set = append(set, bson.E{Key: "admin_email", Value: "admin@x.com"},
			bson.E{Key: "service_account", Value: c.box.Seal([]byte(idp.ServiceAccountKey(t)), secret.ServiceAccount, "acme")})
	}
	_, err := c.db.Collection(model.IDPCollection).UpdateOne(t.Context(), bson.D{{Key: "_id", Value: "acme"}},
		bson.D{{Key: "$set", Value: set}})
	c.want(err, nil)
	return c, idp
}

func TestSyncGroups(t *testing.T) {
	for _, kind := range []string{"entra", "google"} {
		t.Run(kind, func(t *testing.T) {
			c, idp := syncedCompany(t, kind)
			ctx := t.Context()
			c.want(c.SyncIDP(ctx, c.dev, "acme"), errForbidden)

			// dev has access now; lead has a session and asks too.
			devRequest := c.mustAsk(c.dev)
			cred := c.take(devRequest)
			otherRequest := c.mustAsk(c.both)
			_, err := c.db.Collection(model.SessionCollection).InsertOne(ctx,
				model.Session{ID: []byte("s"), UserID: c.both.ID, IDPID: "acme", ExpiresAt: c.clock.Add(time.Hour)})
			c.want(err, nil)

			c.want(c.SyncIDP(ctx, c.admin, "acme"), nil)
			labels, err := c.GroupLabels(ctx, c.admin)
			c.want(err, nil)
			if labels["acme/developers"] != "acme/Developers" {
				t.Fatalf("labels = %v", labels)
			}
			c.wantStatus(devRequest, model.StatusActive)

			// A person who never logged in is known now, with no rights of their own.
			var fresh model.User
			c.want(c.db.Collection(model.UserCollection).FindOne(ctx,
				bson.D{{Key: "idp_id", Value: "acme"}, {Key: "subject", Value: "new@x.com"}}).Decode(&fresh), nil)
			if fresh.Email != "new@x.com" || fresh.Name != "Name of new@x.com" || fresh.IsAdmin || !fresh.LastLoginAt.IsZero() {
				t.Fatalf("new person = %+v", fresh)
			}

			// dev leaves the group; "both" is blocked at the IdP.
			dir := companyDirectory()
			dir.Groups[0].Members = []string{"both@x.com"}
			dir.Blocked = []string{"both@x.com"}
			idp.SetDirectory(dir)
			c.want(c.SyncIDP(ctx, c.admin, "acme"), nil)

			groups, err := find[model.Group](ctx, c.db.Collection(model.GroupCollection), bson.D{{Key: "_id", Value: "acme/developers"}})
			c.want(err, nil)
			if len(groups) != 1 || len(groups[0].Members) != 0 {
				t.Fatalf("developers = %+v", groups)
			}
			c.wantStatus(otherRequest, model.StatusCancelled)
			sessions, err := c.db.Collection(model.SessionCollection).CountDocuments(ctx, bson.D{})
			c.want(err, nil)
			if sessions != 0 {
				t.Fatal("the blocked user still has a session")
			}
			c.want(c.endLostRights(ctx), nil) // the job does this
			c.want(c.removeExpired(ctx, bson.D{}), nil)
			c.wantStatus(devRequest, model.StatusRevoked)
			c.wantGone(cred)

			// A failed read changes nothing and tells the admin why.
			dir.Status = 403
			dir.Groups = nil
			idp.SetDirectory(dir)
			var svcErr *Error
			if err := c.SyncIDP(ctx, c.admin, "acme"); !errors.As(err, &svcErr) || svcErr.Code != "sync_failed" {
				t.Fatalf("SyncIDP() = %v", err)
			}
			list, err := c.ListIDPs(ctx, c.admin)
			c.want(err, nil)
			acme := list[slices.IndexFunc(list, func(p IDP) bool { return p.ID == "acme" })]
			if !acme.Syncs || acme.SyncedAt == nil || acme.SyncError == "" {
				t.Fatalf("IdP = %+v", acme)
			}
			n, err := c.db.Collection(model.GroupCollection).CountDocuments(ctx, bson.D{{Key: "idp_id", Value: "acme"}})
			c.want(err, nil)
			if n != 3 {
				t.Fatalf("%d groups after a failed sync", n)
			}
		})
	}
}

// The job syncs an IdP at most once in 15 minutes.
func TestSyncDue(t *testing.T) {
	c, idp := syncedCompany(t, "entra")
	ctx := t.Context()
	members := func() int {
		n, err := c.db.Collection(model.GroupCollection).CountDocuments(context.Background(),
			bson.D{{Key: "_id", Value: "acme/dba"}, {Key: "members", Value: "new@x.com"}})
		c.want(err, nil)
		return int(n)
	}
	c.want(c.syncDue(ctx), nil)
	dir := companyDirectory()
	dir.Groups[2].Members = append(dir.Groups[2].Members, "new@x.com")
	idp.SetDirectory(dir)
	c.want(c.syncDue(ctx), nil)
	if members() != 0 {
		t.Fatal("synced again too early")
	}
	c.clock = c.clock.Add(syncEvery + time.Second)
	c.want(c.syncDue(ctx), nil)
	if members() != 1 {
		t.Fatal("not synced after 15 minutes")
	}
}
