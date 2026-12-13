//go:build integration

package target

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// smallRole is the smallest role for the admin user, from docs/design.md section 12.
func smallRole(skip string) bson.A {
	anywhere, cluster := bson.A{}, bson.A{}
	for _, a := range []string{"createUser", "dropUser", "createRole", "dropRole", "grantRole", "revokeRole", "viewUser", "viewRole", "changeOwnPassword"} {
		if a != skip {
			anywhere = append(anywhere, a)
		}
	}
	for _, a := range []string{"inprog", "killop", "invalidateUserCache"} {
		if a != skip {
			cluster = append(cluster, a)
		}
	}
	return bson.A{
		bson.D{{Key: "resource", Value: bson.D{{Key: "db", Value: ""}, {Key: "collection", Value: ""}}}, {Key: "actions", Value: anywhere}},
		bson.D{{Key: "resource", Value: bson.D{{Key: "cluster", Value: true}}}, {Key: "actions", Value: cluster}},
	}
}

// newAdmin makes an admin user with the smallest role, without one action.
func newAdmin(t *testing.T, name, skip string) *Cluster {
	t.Helper()
	uri := os.Getenv("LEASEGATE_TEST_URI")
	root, err := Connect(uri)
	if err != nil || uri == "" {
		t.Fatalf("LEASEGATE_TEST_URI is missing or wrong: %v", err)
	}
	drop := func() {
		_ = root.run(context.Background(), bson.D{{Key: "dropUser", Value: name}}) // may not exist
		_ = root.run(context.Background(), bson.D{{Key: "dropRole", Value: name}})
	}
	drop()
	t.Cleanup(func() { drop(); root.Close(context.Background()) })
	if err := root.run(t.Context(), bson.D{{Key: "createRole", Value: name}, {Key: "privileges", Value: smallRole(skip)}, {Key: "roles", Value: bson.A{}}}); err != nil {
		t.Fatal(err)
	}
	if err := root.run(t.Context(), bson.D{{Key: "createUser", Value: name}, {Key: "pwd", Value: "x"}, {Key: "roles", Value: bson.A{name}}}); err != nil {
		t.Fatal(err)
	}
	c, err := Connect(userURI(uri, name, "x"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(context.Background()) })
	return c
}

func TestCheck(t *testing.T) {
	tests := []struct{ skip, wantFailed string }{
		{"", ""},
		{"createUser", "Create a test user"},
		{"grantRole", "Create a test user"},
		{"dropUser", "Remove the test user"},
		{"inprog", "Remove the test user"},
		{"killop", "The admin user can stop running queries"},
		{"changeOwnPassword", "The admin user can change its own password"},
	}
	for _, tt := range tests {
		t.Run("without "+tt.skip, func(t *testing.T) {
			steps, ok := newAdmin(t, "target_check", tt.skip).Check(t.Context(), true)
			last := steps[len(steps)-1]
			if ok != (tt.wantFailed == "") || !strings.HasPrefix(last.Name, tt.wantFailed) || ok != (last.Error == "") {
				t.Fatalf("Check() = %+v, %v; want failure at %q", steps, ok, tt.wantFailed)
			}
		})
	}
}

// TestRemoveUserStopsRunningQuery is the spike result that matters most: a
// query that already runs when the user is dropped must stop too.
func TestRemoveUserStopsRunningQuery(t *testing.T) {
	ctx := t.Context()
	c := newAdmin(t, "target_remove", "")
	root, err := Connect(os.Getenv("LEASEGATE_TEST_URI"))
	if err != nil {
		t.Fatal(err)
	}
	db := root.client.Database("target_remove")
	t.Cleanup(func() { _ = db.Drop(context.Background()); root.Close(context.Background()) })
	docs := make([]bson.D, 200)
	for i := range docs {
		docs[i] = bson.D{{Key: "n", Value: i}}
	}
	if _, err := db.Collection("items").InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}

	g := Grant{Username: "jit_target_remove", Password: "pw", Resources: []string{"target_remove.items"}}
	if err := c.CreateUser(ctx, g); err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	t.Cleanup(func() { _ = c.RemoveUser(context.Background(), g.Username) })
	user, err := mongo.Connect(clientOptions(c.UserURI(g.Username, g.Password)).SetTimeout(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = user.Disconnect(context.Background()) })
	items := user.Database("target_remove").Collection("items")
	if _, err := items.InsertOne(ctx, bson.D{}); !hasCode(err, codeUnauthorized) {
		t.Fatalf("a read user can insert: %v", err)
	}

	// 200 documents, 100 ms each: 20 seconds if nothing stops it.
	done := make(chan error, 1)
	go func() {
		slow := bson.D{{Key: "$expr", Value: bson.D{{Key: "$function", Value: bson.D{
			{Key: "body", Value: "function() { sleep(100); return true }"}, {Key: "args", Value: bson.A{}}, {Key: "lang", Value: "js"}}}}}}
		_, err := items.CountDocuments(ctx, slow)
		done <- err
	}()
	waitForOp(t, root, g.Username)

	start := time.Now()
	if err := c.RemoveUser(ctx, g.Username); err != nil {
		t.Fatalf("RemoveUser() error = %v", err)
	}
	if err := <-done; err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("the running query ended after %v with error %v; want it stopped at once", time.Since(start), err)
	}
	if err := items.FindOne(ctx, bson.D{}).Err(); err == nil {
		t.Fatal("the open connection of a removed user can still read")
	}
	if err := c.RemoveUser(ctx, g.Username); err != nil {
		t.Fatalf("RemoveUser() again error = %v, want nil", err)
	}
}

// waitForOp waits until the user has a running operation.
func waitForOp(t *testing.T, root *Cluster, username string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		cur, err := root.client.Database(authDB).Aggregate(t.Context(), mongo.Pipeline{
			{{Key: "$currentOp", Value: bson.D{{Key: "allUsers", Value: true}}}},
			{{Key: "$match", Value: bson.D{{Key: "effectiveUsers.user", Value: username}, {Key: "active", Value: true}}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if cur.Next(t.Context()) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the slow query did not start")
}
