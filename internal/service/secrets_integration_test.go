//go:build integration

package service

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
)

// The host, port, user and password of a cluster are in no answer, log line,
// audit event or error (design 9.1).
func TestClusterCredentialsStaySecret(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	var log bytes.Buffer
	c.log = slog.New(slog.NewJSONHandler(&log, nil))
	const unreachable = "mongodb://secretuser:secretpass@secrethost.invalid:27999/?serverSelectionTimeoutMS=300"

	// The check of a new cluster fails: the answer says why.
	res, err := c.AddCluster(ctx, c.admin, AddClusterInput{ID: "lost",
		SaveClusterInput: SaveClusterInput{Name: "Lost", URI: unreachable, AllowedIDPs: []string{"acme"}, AllowNoTLS: true}})
	if err != nil || res.Saved || res.Steps[0].Error == "" {
		t.Fatalf("AddCluster() = %+v, %v; want a failed first step", res, err)
	}

	// A saved cluster stops answering: take and revoke fail.
	id := c.mustAsk(c.dev)
	c.want(c.approve(c.lead, id, ""), nil)
	c.want(c.approve(c.dba, id, ""), nil)
	_, err = c.db.Collection(model.ClusterCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: "prod"}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "uri", Value: c.box.Seal([]byte(unreachable), secret.ClusterURI, "prod")}}}})
	c.want(err, nil)
	_, err = c.TakeAccess(ctx, c.dev, id)
	c.want(err, errTakeFailed)
	removeErr := c.removeExpired(ctx, bson.D{})
	if removeErr == nil {
		t.Fatal("removeExpired() = nil, want an error for the unreachable cluster")
	}

	events, err := find[bson.M](ctx, c.db.Collection(model.AuditEventCollection), bson.D{})
	c.want(err, nil)
	clusters, err := c.ListClusters(ctx, c.admin)
	c.want(err, nil)
	answers, err := json.Marshal([]any{res, events, clusters})
	c.want(err, nil)
	all := string(answers) + log.String() + removeErr.Error()
	for _, secret := range []string{"secretuser", "secretpass", "secrethost", "27999"} {
		if strings.Contains(all, secret) {
			t.Errorf("%q leaked:\n%s", secret, all)
		}
	}
}
