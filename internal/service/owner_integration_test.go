//go:build integration

package service

import (
	"encoding/json"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// Only the owner decides who sees the history, and other admins cannot take
// that place.
func TestOwner(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	other := c.newUser("partner", "root@x.com")
	other.IsAdmin = true
	_, err := c.db.Collection(model.UserCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: other.ID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "is_admin", Value: true}}}})
	c.want(err, nil)
	no := false

	// An admin is not enough for the history, nor for query texts.
	p := c.policy
	p.Name, p.Queries = "one read", true
	req, err := c.CreateRequest(ctx, c.dev, CreateRequestInput{PolicyID: c.newPolicy(p), Reason: "look",
		Query: &QueryArgs{Operation: "count", Database: c.data.Name(), Collection: "coupons", Filter: json.RawMessage(`{}`)}})
	c.want(err, nil)
	seen, err := c.GetRequest(ctx, other, req.ID)
	c.want(err, nil)
	if seen.Query == nil || seen.Query.Text != "" || seen.Query.Collection != "coupons" {
		t.Fatalf("an admin reads %+v", seen.Query)
	}
	_, err = c.HistoryQueries(ctx, other, "")
	c.want(err, errForbidden)
	_, err = c.GetHistoryViewers(ctx, other)
	c.want(err, errOwnerOnly)
	c.want(c.SaveHistoryViewers(ctx, other, SaveHistoryViewersInput{Users: []string{other.ID.Hex()}}), errOwnerOnly)
	c.want(c.SaveOwner(ctx, other, SaveOwnerInput{UserID: other.ID.Hex()}), errOwnerOnly)

	// The owner cannot be removed by others.
	c.want(c.SetAdmin(ctx, other, c.admin.ID.Hex(), SetAdminInput{IsAdmin: &no}), errIsOwner)
	c.want(c.ResetAuthenticator(ctx, other, c.admin.ID.Hex()), errIsOwner)
	c.want(c.SetIDPEnabled(ctx, other, "acme", SetIDPEnabledInput{Enabled: &no}), errOwnerIDP)

	// Nor can another admin get into a group, or an account, that sees it.
	c.want(c.PreparePasswordLogin(ctx, true, "", ""), nil)
	c.want(c.SaveLocalGroup(ctx, other, "auditors", SaveGroupInput{}), nil)
	_, err = c.InviteUser(ctx, other, InviteUserInput{Email: "auditor@x.com", Name: "Auditor"})
	c.want(err, nil)
	var auditor model.User
	c.want(c.db.Collection(model.UserCollection).FindOne(ctx, bson.D{{Key: "email", Value: "auditor@x.com"}}).Decode(&auditor), nil)
	c.want(c.SaveHistoryViewers(ctx, c.admin, SaveHistoryViewersInput{
		Groups: []string{"local/auditors"}, Users: []string{auditor.ID.Hex()}}), nil)
	c.want(c.SaveLocalGroup(ctx, other, "auditors", SaveGroupInput{Members: []string{other.ID.Hex()}}), errOwnerOnly)
	_, err = c.ResetLogin(ctx, other, auditor.ID.Hex())
	c.want(err, errOwnerOnly)
	c.want(c.SaveLocalGroup(ctx, c.admin, "auditors", SaveGroupInput{}), nil)

	// The owner hands the role to another admin.
	c.want(c.SaveOwner(ctx, c.admin, SaveOwnerInput{UserID: c.dev.ID.Hex()}), errOwnerNotAdmin)
	c.want(c.SaveOwner(ctx, c.admin, SaveOwnerInput{UserID: other.ID.Hex()}), nil)
	c.want(c.SaveHistoryViewers(ctx, c.admin, SaveHistoryViewersInput{}), errOwnerOnly)
	if me, err := c.Profile(ctx, other); err != nil || !me.IsOwner || !me.CanSeeHistory {
		t.Fatalf("the new owner: %+v, %v", me, err)
	}

	// The server command, when the owner is gone.
	c.want(c.ResetOwner(ctx, "dev@x.com"), errNoSuchAdmin)
	c.want(c.ResetOwner(ctx, "ADMIN@x.com"), nil)
	c.want(c.SaveHistoryViewers(ctx, c.admin, SaveHistoryViewersInput{}), nil)

	// An older version: who finished the setup becomes the owner.
	_, err = c.db.Collection(model.SettingsCollection).DeleteOne(ctx, bson.D{{Key: "_id", Value: model.OwnerID}})
	c.want(err, nil)
	c.want(c.audit(ctx, byUser(other, model.ActionSetupCompleted)), nil)
	c.want(c.adoptOwner(ctx), nil)
	if owner, err := c.owner(ctx); err != nil || owner != other.ID {
		t.Fatalf("adopted owner = %v, %v", owner, err)
	}
}
