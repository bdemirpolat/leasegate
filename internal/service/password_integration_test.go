//go:build integration

package service

import (
	"context"
	"os"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
	"github.com/bdemirpolat/leasegate/internal/target"
)

// The admin password of a new cluster is changed to one that nobody knows
// (design 9.1), and a crash between the steps does not lock us out.
func TestAdminPasswordIsChanged(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	const user, typed = "jit_own_password_admin", "typed-by-the-admin"
	admin := c.client.Database("admin")
	drop := func() { _ = admin.RunCommand(context.Background(), bson.D{{Key: "dropUser", Value: user}}).Err() } // may not exist
	drop()
	t.Cleanup(drop)
	c.want(admin.RunCommand(ctx, bson.D{{Key: "createUser", Value: user}, {Key: "pwd", Value: typed}, {Key: "roles", Value: bson.A{"root"}}}).Err(), nil)
	uri := strings.Replace(os.Getenv("LEASEGATE_TEST_URI"), "root:root@", user+":"+typed+"@", 1)
	works := func(uri string) bool {
		client, err := mongo.Connect(options.Client().ApplyURI(uri))
		c.want(err, nil)
		defer client.Disconnect(context.Background()) //nolint:errcheck // only frees local resources
		return client.Ping(ctx, nil) == nil
	}

	res, err := c.AddCluster(ctx, c.admin, AddClusterInput{ID: "own",
		SaveClusterInput: SaveClusterInput{Name: "Own", URI: uri, AllowedIDPs: []string{"acme"}}})
	if err != nil || !res.Saved || res.Steps[len(res.Steps)-1].Error != "" {
		t.Fatalf("AddCluster() = %+v, %v", res, err)
	}
	if works(uri) {
		t.Fatal("the password the admin typed still works")
	}
	doc, err := findOne[model.Cluster](ctx, c.db.Collection(model.ClusterCollection), "own")
	c.want(err, nil)
	if doc.NextURI != nil {
		t.Fatal("the change is still open")
	}
	c.want(c.withCluster(ctx, "own", func(cluster *target.Cluster) error { return cluster.Ping(ctx) }), nil)

	// A crash after saving the next password, before and after MongoDB got it.
	current, err := c.box.Open(doc.URI, secret.ClusterURI, "own")
	c.want(err, nil)
	for _, inMongoDB := range []bool{false, true} {
		password := "next-password-" + map[bool]string{false: "a", true: "b"}[inMongoDB]
		next := target.WithPassword(string(current), password)
		_, err := c.db.Collection(model.ClusterCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: "own"}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "next_uri", Value: c.box.Seal([]byte(next), secret.ClusterURI, "own")}}}})
		c.want(err, nil)
		if inMongoDB {
			c.want(admin.RunCommand(ctx, bson.D{{Key: "updateUser", Value: user}, {Key: "pwd", Value: password}}).Err(), nil)
		}
		c.want(c.withCluster(ctx, "own", func(cluster *target.Cluster) error { return cluster.Ping(ctx) }), nil)
		if works(string(current)) || !works(next) {
			t.Fatalf("in MongoDB %v: the next password is not the one that works", inMongoDB)
		}
		current = []byte(next)
	}
}

func TestTLSRequired(t *testing.T) {
	c := newCompany(t)
	in := AddClusterInput{ID: "far", SaveClusterInput: SaveClusterInput{Name: "Far",
		URI: "mongodb://u:p@db.example.invalid/?serverSelectionTimeoutMS=300", AllowedIDPs: []string{"acme"}}}
	_, err := c.AddCluster(t.Context(), c.admin, in)
	c.want(err, errTLSRequired)
	in.AllowNoTLS = true
	res, err := c.AddCluster(t.Context(), c.admin, in)
	if err != nil || res.Saved {
		t.Fatalf("AddCluster(allowed without TLS) = %+v, %v; want the check to run and fail", res, err)
	}
}
