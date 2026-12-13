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

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// TestAtlasQueries is a cluster without temporary users. The test MongoDB
// stands in for Atlas, with a user of the role read and one of readWrite.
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
		if err != nil || res.Saved || !strings.Contains(res.Steps[0].Error, "too many rights") {
			t.Fatalf("AddCluster() = %+v, %v; want refused", res, err)
		}
	}
	for id, writeURI := range map[string]string{"atlas": writer, "readonly": ""} {
		if res, err := add(id, reader, writeURI); err != nil || !res.Saved {
			t.Fatalf("AddCluster(%s) = %+v, %v", id, res, err)
		}
	}

	coupons := c.data.Name() + ".coupons"
	p := c.policy
	p.ClusterID, p.Name, p.Access, p.Steps = "atlas", "atlas queries", model.AccessWrite, p.Steps[:1]
	c.want(c.SavePolicy(ctx, c.admin, "", p), errAtlasQueriesOnly)
	p.Agents = model.AgentCredential
	c.want(c.SavePolicy(ctx, c.admin, "", p), errAtlasQueriesOnly)
	p.Agents, p.Queries, p.ClusterID = "", true, "readonly"
	c.want(c.SavePolicy(ctx, c.admin, "", p), errNoWriteUser)
	p.ClusterID = "atlas"
	people := c.newPolicy(p)

	ask := func(policyID, operation, collection, args string) (Request, error) {
		t.Helper()
		q := QueryArgs{}
		c.want(json.Unmarshal([]byte(args), &q), nil)
		q.Operation, q.Database, q.Collection = operation, c.data.Name(), collection
		return c.CreateRequest(ctx, c.dev, CreateRequestInput{PolicyID: policyID, Reason: "bug", Query: &q})
	}
	_, err := ask(people, "find", "customers", `{}`)
	c.want(err, errOutsidePolicy)
	var refused *Error
	if _, err := ask(people, "aggregate", "coupons", `{"pipeline":[{"$lookup":{"from":"customers","as":"x","pipeline":[]}}]}`); !errors.As(err, &refused) || refused.Code != "query_not_allowed" {
		t.Fatalf("$lookup: error = %v", err)
	}
	_, err = c.ask(c.dev, model.AccessRead, 10) // no query, on the self-hosted policy: still fine
	c.want(err, nil)

	// run asks, lets the lead approve and runs it as the developer.
	run := func(policyID, operation, args string) (string, QueryResult) {
		t.Helper()
		req, err := ask(policyID, operation, "coupons", args)
		c.want(err, nil)
		_, err = c.RunRequest(ctx, c.dev, req.ID)
		c.want(err, errRequestChanged) // not approved yet
		c.want(c.approve(c.lead, req.ID, ""), nil)
		_, err = c.RunRequest(ctx, c.lead, req.ID)
		c.want(err, errForbidden) // only the requester sees the result
		res, err := c.RunRequest(ctx, c.dev, req.ID)
		c.want(err, nil)
		c.wantStatus(req.ID, model.StatusDone)
		_, err = c.RunRequest(ctx, c.dev, req.ID)
		c.want(err, errRequestChanged) // once
		return req.ID, res
	}
	id, res := run(people, "find", `{}`)
	if res.Status != model.QueryDone || res.Result == nil || len(res.Result.Documents) != 1 {
		t.Fatalf("find = %+v", res)
	}
	saved, err := c.ListQueries(ctx, c.lead, id)
	if err != nil || len(saved) != 1 || saved[0].Documents != 1 {
		t.Fatalf("ListQueries() = %+v, %v", saved, err)
	}
	if _, res := run(people, "updateMany", `{"filter":{},"update":{"$set":{"used":true}}}`); res.Status != model.QueryDone || res.Documents != 1 {
		t.Fatalf("updateMany = %+v", res)
	}
	n, err := c.data.Collection("coupons").CountDocuments(ctx, bson.D{{Key: "used", Value: true}})
	if err != nil || n != 1 {
		t.Fatalf("changed documents = %d, %v", n, err)
	}

	// The same for people on a self-hosted cluster, with a temporary user.
	p.ClusterID, p.Name = "prod", "exact queries"
	if _, res := run(c.newPolicy(p), "count", `{}`); res.Result == nil || res.Result.Count != 1 {
		t.Fatalf("count on self-hosted = %+v", res)
	}
	c.noQueryUsers()

	// Agents on Atlas: reads run, writes wait for a person.
	p.ClusterID, p.Name, p.Queries, p.Agents = "atlas", "atlas agents", false, model.AgentQuery
	agents := c.newPolicy(p)
	agent := c.agentOf(c.dev, "helper")
	req, err := c.CreateRequest(ctx, agent, CreateRequestInput{PolicyID: agents, Resources: []string{coupons},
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
