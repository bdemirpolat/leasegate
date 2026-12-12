//go:build integration && clusters

// Tests of revoke on whole clusters: docs/design.md section 12. Start them
// with `docker compose --profile clusters up -d --wait`.
package target

import (
	"context"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

// connectCluster returns the admin with the smallest role and root, both from
// the URI of the root user.
func connectCluster(t *testing.T, env, members string) (admin, root *Cluster) {
	t.Helper()
	uri := os.Getenv(env)
	if uri == "" {
		t.Fatalf("%s is missing", env)
	}
	root, err := Connect(uri)
	if err != nil {
		t.Fatal(err)
	}
	admin, err = Connect("mongodb://jit:jit@" + members)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(context.Background()); root.Close(context.Background()) })
	return admin, root
}

// revokeElsewhere removes a user through admin while the user reads and runs a
// slow query on another server, at userHost.
func revokeElsewhere(t *testing.T, admin, root *Cluster, userHost, options string) {
	t.Helper()
	ctx := t.Context()
	db := root.client.Database("target_clusters")
	t.Cleanup(func() { _ = db.Drop(context.Background()) })
	docs := make([]bson.D, 200)
	for i := range docs {
		docs[i] = bson.D{{Key: "n", Value: i}}
	}
	if _, err := db.Collection("items").InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}

	g := Grant{Username: "jit_target_clusters", Password: "pw", Resources: []string{"target_clusters.items"}}
	_ = admin.RemoveUser(ctx, g.Username) // left over from a stopped run
	if err := admin.CreateUser(ctx, g); err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	t.Cleanup(func() { _ = admin.RemoveUser(context.Background(), g.Username) })
	uri := "mongodb://" + g.Username + ":" + g.Password + "@" + userHost + "/?authSource=admin&" + options
	user, err := mongo.Connect(clientOptions(uri).SetTimeout(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = user.Disconnect(context.Background()) })
	items := user.Database("target_clusters").Collection("items")
	// Replication and the first login take a moment.
	until(t, "the new user can read all documents", func() bool {
		n, err := items.CountDocuments(ctx, bson.D{})
		return err == nil && n == 200
	})

	done := make(chan error, 1)
	go func() {
		slow := bson.D{{Key: "$expr", Value: bson.D{{Key: "$function", Value: bson.D{
			{Key: "body", Value: "function() { sleep(100); return true }"}, {Key: "args", Value: bson.A{}}, {Key: "lang", Value: "js"}}}}}}
		_, err := items.CountDocuments(ctx, slow)
		done <- err
	}()
	server, err := mongo.Connect(clientOptions("mongodb://root:root@" + userHost + "/?authSource=admin&directConnection=true"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Disconnect(context.Background()) })
	waitForOp(t, &Cluster{client: server}, g.Username)

	start := time.Now()
	if err := admin.RemoveUser(ctx, g.Username); err != nil {
		t.Fatalf("RemoveUser() error = %v", err)
	}
	if err := <-done; err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("the running query ended after %v with error %v; want it stopped at once", time.Since(start), err)
	}
	until(t, "the removed user cannot read", func() bool { return items.FindOne(ctx, bson.D{}).Err() != nil })
}

// until waits at most 5 seconds, far less than the 25 to 30 seconds that a
// mongos keeps a dropped user.
func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not true after 5 seconds: %s", what)
		}
	}
}

func TestRemoveUserOnSecondary(t *testing.T) {
	const members = "localhost:27021,localhost:27022,localhost:27023/?replicaSet=rs"
	admin, root := connectCluster(t, "LEASEGATE_TEST_REPLSET_URI", members)
	if err := admin.client.Ping(t.Context(), readpref.Primary()); err != nil {
		t.Fatal(err)
	}
	revokeElsewhere(t, admin, root, "localhost:27022", "directConnection=true&readPreference=secondary")
}

// The admin knows only the first mongos; the user works through the second one.
func TestRemoveUserOnOtherMongos(t *testing.T) {
	admin, root := connectCluster(t, "LEASEGATE_TEST_SHARDED_URI", "localhost:27033/")
	if steps, ok := admin.Check(t.Context(), false); !ok {
		t.Fatalf("Check() with the smallest role = %+v", steps)
	}
	revokeElsewhere(t, admin, root, "localhost:27034", "")
}

// A mongos that does not answer: the user is still removed everywhere else,
// and the error makes the job try again.
func TestRemoveUserWithDeadMongos(t *testing.T) {
	admin, root := connectCluster(t, "LEASEGATE_TEST_SHARDED_URI", "localhost:27033/")
	ctx := t.Context()
	routers := root.client.Database("config").Collection("mongos")
	dead := bson.D{{Key: "_id", Value: "localhost:1"}}
	entry := append(dead, bson.E{Key: "ping", Value: time.Now()}, bson.E{Key: "up", Value: int64(1)},
		bson.E{Key: "waiting", Value: true}) // the fields a mongos expects
	if _, err := routers.InsertOne(ctx, entry); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = routers.DeleteOne(context.Background(), dead) })

	g := Grant{Username: "jit_target_dead", Password: "pw", Resources: []string{"target_clusters.items"}}
	if err := admin.CreateUser(ctx, g); err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	if err := admin.RemoveUser(ctx, g.Username); err == nil {
		t.Fatal("RemoveUser() = nil with a mongos that does not answer")
	}
	var info struct {
		Users []bson.M `bson:"users"`
	}
	if err := root.client.Database(authDB).RunCommand(ctx, bson.D{{Key: "usersInfo", Value: g.Username}}).Decode(&info); err != nil || len(info.Users) != 0 {
		t.Fatalf("user still exists: %v, %v", info.Users, err)
	}
}
