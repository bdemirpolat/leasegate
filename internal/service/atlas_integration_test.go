//go:build integration

package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// TestAtlasQueries is a cluster without temporary users: Atlas, or a
// self-hosted one without an admin user. The test MongoDB stands in for both,
// with a user of the role read and one of readWrite.
func TestAtlasQueries(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	user := func(role string) string {
		t.Helper()
		name := c.db.Name() + "_" + role
		admin := c.client.Database("admin")
		c.want(admin.RunCommand(ctx, bson.D{{Key: "createUser", Value: name}, {Key: "pwd", Value: "test-only-password"},
			{Key: "roles", Value: bson.A{bson.D{{Key: "role", Value: role}, {Key: "db", Value: c.data.Name()}}}}}).Err(), nil)
		t.Cleanup(func() {
			_ = admin.RunCommand(context.Background(), bson.D{{Key: "dropUser", Value: name}}).Err() // t.Context() is done in cleanup
		})
		uri, err := url.Parse(os.Getenv("LEASEGATE_TEST_URI"))
		c.want(err, nil)
		uri.User = url.UserPassword(name, "test-only-password")
		q := uri.Query()
		q.Set("authSource", "admin")
		uri.RawQuery = q.Encode()
		return uri.String()
	}
	reader, writer := user("read"), user("readWrite")

	add := func(id, uri, writeURI string) (SaveClusterResult, error) {
		return c.AddCluster(ctx, c.admin, AddClusterInput{ID: id, SaveClusterInput: SaveClusterInput{
			Name: id, Kind: model.ClusterAtlas, URI: uri, WriteURI: writeURI, AllowedIDPs: []string{"acme"}}})
	}
	// A user that is too strong is refused: the admin, or a writer as reader.
	for _, uri := range []string{os.Getenv("LEASEGATE_TEST_URI"), writer} {
		res, err := add("atlas", uri, "")
		if err != nil || res.Saved || !strings.Contains(res.Steps[len(res.Steps)-1].Error, "too many rights") {
			t.Fatalf("AddCluster() = %+v, %v; want refused", res, err)
		}
	}
	for id, writeURI := range map[string]string{"atlas": writer, "readonly": ""} {
		if res, err := add(id, reader, writeURI); err != nil || !res.Saved {
			t.Fatalf("AddCluster(%s) = %+v, %v", id, res, err)
		}
	}

	// Self-hosted, with the same two users and no admin user.
	limited := func(uri string, queriesOnly bool) SaveClusterInput {
		return SaveClusterInput{Name: "limited", URI: uri, WriteURI: writer, QueriesOnly: queriesOnly, AllowedIDPs: []string{"acme"}}
	}
	added, err := c.AddCluster(ctx, c.admin, AddClusterInput{ID: "limited", SaveClusterInput: limited(reader, true)})
	c.want(err, nil)
	if !added.Saved || len(added.Steps) != 3 { // access control, read user, write user: no password change
		t.Fatalf("AddCluster(limited) = %+v", added)
	}
	admin := limited(os.Getenv("LEASEGATE_TEST_URI"), true)
	admin.WriteURI = ""
	if res, err := c.UpdateCluster(ctx, c.admin, "limited", admin); err != nil || res.Saved {
		t.Fatalf("UpdateCluster(admin user) = %+v, %v; want refused", res, err)
	}
	_, err = c.UpdateCluster(ctx, c.admin, "limited", limited("", false))
	c.want(err, errClusterKind)
	list, err := c.ListClusters(ctx, c.admin)
	c.want(err, nil)
	for _, cl := range list {
		if want := cl.ID == "atlas" || cl.ID == "readonly" || cl.ID == "limited"; cl.QueriesOnly != want {
			t.Fatalf("ListClusters(): %s queries_only = %v", cl.ID, cl.QueriesOnly)
		}
	}

	coupons := c.data.Name() + ".coupons"
	p := c.policy
	p.ClusterID, p.Name, p.Access, p.Steps = "atlas", "atlas queries", model.AccessWrite, p.Steps[:1]
	c.want(c.SavePolicy(ctx, c.admin, "", p), errQueriesOnly)
	p.Agents = model.AgentCredential
	c.want(c.SavePolicy(ctx, c.admin, "", p), errQueriesOnly)
	p.Agents, p.ClusterID = "", "limited"
	c.want(c.SavePolicy(ctx, c.admin, "", p), errQueriesOnly)
	p.Agents, p.Queries, p.ClusterID = "", true, "readonly"
	c.want(c.SavePolicy(ctx, c.admin, "", p), errNoWriteUser)
	p.ClusterID = "atlas"
	people := c.newPolicy(p)
	p.ClusterID, p.Name = "limited", "limited queries"
	noAdmin := c.newPolicy(p)

	ask := func(policyID, operation, collection, args string) (Request, error) {
		t.Helper()
		q := QueryArgs{}
		c.want(json.Unmarshal([]byte(args), &q), nil)
		q.Operation, q.Database, q.Collection = operation, c.data.Name(), collection
		return c.CreateRequest(ctx, c.dev, CreateRequestInput{PolicyID: policyID, Reason: "bug", Query: &q})
	}
	_, err = ask(people, "find", "customers", `{}`)
	c.want(err, errOutsidePolicy)
	var refused *Error
	if _, err := ask(people, "aggregate", "coupons", `{"pipeline":[{"$lookup":{"from":"customers","as":"x","pipeline":[]}}]}`); !errors.As(err, &refused) || refused.Code != "query_not_allowed" {
		t.Fatalf("$lookup: error = %v", err)
	}
	_, err = c.ask(c.dev, model.AccessRead, 10) // no query, on the self-hosted policy: still fine
	c.want(err, nil)

	// run asks and lets the lead approve. leasegate runs it by itself.
	run := func(policyID, operation, args string) (string, RequestResult) {
		t.Helper()
		req, err := ask(policyID, operation, "coupons", args)
		c.want(err, nil)
		c.want(c.runApproved(ctx), nil) // not approved yet: nothing runs
		c.wantStatus(req.ID, model.StatusPending)
		c.want(c.approve(c.lead, req.ID, ""), nil)
		c.want(c.runApproved(ctx), nil)
		c.want(c.runApproved(ctx), nil) // once
		c.wantStatus(req.ID, model.StatusDone)
		for _, other := range []model.User{c.lead, c.admin} {
			_, err = c.GetResult(ctx, other, req.ID)
			c.want(err, errForbidden) // only the requester sees the result
			got, err := c.GetRequest(ctx, other, req.ID)
			if err != nil || got.ResultUntil != nil {
				t.Fatalf("GetRequest() = %+v, %v; want no result time for others", got, err)
			}
		}
		res, err := c.GetResult(ctx, c.dev, req.ID)
		c.want(err, nil)
		return req.ID, res
	}
	if _, res := run(noAdmin, "find", `{}`); res.Error != "" || res.Result == nil || len(res.Result.Documents) != 1 {
		t.Fatalf("find without an admin user = %+v", res)
	}
	id, res := run(people, "find", `{}`)
	if res.Error != "" || res.Result == nil || len(res.Result.Documents) != 1 {
		t.Fatalf("find = %+v", res)
	}
	saved, err := c.ListQueries(ctx, c.lead, id)
	if err != nil || len(saved) != 1 || saved[0].Documents != 1 {
		t.Fatalf("ListQueries() = %+v, %v", saved, err)
	}
	// One query gives two messages: approved, and ran. No "access has ended".
	notes, err := c.ListNotifications(ctx, c.dev)
	c.want(err, nil)
	for _, n := range notes {
		if strings.Contains(n.Text, "access has ended") {
			t.Fatalf("notification of one query = %q", n.Text)
		}
	}
	// The result is sealed, and gone after its time.
	var stored model.QueryResult
	oid, err := bson.ObjectIDFromHex(id)
	c.want(err, nil)
	c.want(c.db.Collection(model.ResultCollection).FindOne(ctx, bson.D{{Key: "_id", Value: oid}}).Decode(&stored), nil)
	if strings.Contains(string(stored.Data), "coupons") {
		t.Fatal("the result is stored in plain text")
	}
	c.clock = c.clock.Add(31 * time.Minute)
	_, err = c.GetResult(ctx, c.dev, id)
	c.want(err, errResultGone)
	if got, err := c.GetRequest(ctx, c.dev, id); err != nil || !got.ResultDeleted || got.ResultUntil != nil {
		t.Fatalf("GetRequest() = %+v, %v; want the result deleted", got, err)
	}
	c.want(c.SaveResultSettings(ctx, c.dev, SaveResultSettingsInput{Minutes: 5}), errForbidden)
	c.want(c.SaveResultSettings(ctx, c.admin, SaveResultSettingsInput{Minutes: 5}), nil)

	if _, res := run(people, "updateMany", `{"filter":{},"update":{"$set":{"used":true}}}`); res.Error != "" || res.Result.Count != 1 {
		t.Fatalf("updateMany = %+v", res)
	}
	n, err := c.data.Collection("coupons").CountDocuments(ctx, bson.D{{Key: "used", Value: true}})
	if err != nil || n != 1 {
		t.Fatalf("changed documents = %d, %v", n, err)
	}
	// Why a write failed can hold data: only the requester gets it.
	failedID, res := run(people, "updateMany", `{"filter":{},"update":{"$inc":{"name":1}}}`)
	if !strings.Contains(res.Error, "coupons") && !strings.Contains(res.Error, "$inc") || res.Result != nil {
		t.Fatalf("failed updateMany = %+v; want the reason of MongoDB", res)
	}
	if res.ExpiresAt.Sub(c.clock) != 5*time.Minute {
		t.Fatalf("kept until %s, want 5 minutes", res.ExpiresAt)
	}
	for _, u := range []model.User{c.lead, c.dev} {
		saved, err = c.ListQueries(ctx, u, failedID)
		if err != nil || len(saved) != 1 || saved[0].Status != model.QueryFailed || saved[0].Error != "" {
			t.Fatalf("ListQueries() = %+v, %v; want no reason in the log of queries", saved, err)
		}
	}
	// The requester lost the right between the approval and the run.
	req, err := ask(people, "find", "coupons", `{}`)
	c.want(err, nil)
	c.want(c.approve(c.lead, req.ID, ""), nil)
	c.want(c.setGroups(ctx, c.dev, nil), nil)
	c.want(c.runApproved(ctx), nil)
	c.wantStatus(req.ID, model.StatusCancelled)
	c.want(c.setGroups(ctx, c.dev, []string{"developers"}), nil)

	// The same for people on a self-hosted cluster, with a temporary user.
	p.ClusterID, p.Name = "prod", "exact queries"
	selfHosted, res := run(c.newPolicy(p), "count", `{}`)
	if res.Result == nil || res.Result.Count != 1 {
		t.Fatalf("count on self-hosted = %+v", res)
	}
	notes, err = c.ListNotifications(ctx, c.dev)
	c.want(err, nil)
	for _, n := range notes {
		if n.RequestID.Hex() == selfHosted && strings.Contains(n.Text, "access has ended") {
			t.Fatalf("notification of one query = %q", n.Text)
		}
	}
	c.noQueryUsers()

	// Agents on Atlas: reads run, writes wait for a person.
	p.ClusterID, p.Name, p.Queries, p.Agents = "atlas", "atlas agents", false, model.AgentQuery
	agents := c.newPolicy(p)
	c.dev.LoggedInAt = c.clock // the clock moved past the fresh login
	agent := c.agentOf(c.dev, "helper")
	req, err = c.CreateRequest(ctx, agent, CreateRequestInput{PolicyID: agents, Resources: []string{coupons},
		Access: model.AccessWrite, Minutes: 10, Reason: "fix"})
	c.want(err, nil)
	c.want(c.approve(c.lead, req.ID, ""), nil)
	got, err := c.query(agent, req.ID, "find", `{}`)
	if err != nil || got.Result == nil || len(got.Result.Documents) != 1 {
		t.Fatalf("agent find = %+v, %v", got, err)
	}
	write, err := c.query(agent, req.ID, "deleteMany", `{"filter":{}}`)
	if err != nil || write.Status != model.QueryPending || write.Matched != 1 {
		t.Fatalf("agent deleteMany = %+v, %v", write, err)
	}
	c.want(c.ApproveQuery(ctx, c.lead, req.ID, write.ID.Hex(), CodeInput{}), nil)
	n, err = c.data.Collection("coupons").CountDocuments(ctx, bson.D{})
	if err != nil || n != 0 {
		t.Fatalf("documents after delete = %d, %v", n, err)
	}
	c.noQueryUsers()
}
