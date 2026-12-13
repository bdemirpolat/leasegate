//go:build integration

package service

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/target"
)

// agentOf makes a key for u and returns u as its agent sees itself.
func (c *company) agentOf(u model.User, name string) model.User {
	c.t.Helper()
	key, err := c.CreateAgent(c.t.Context(), u, CreateAgentInput{Name: name})
	c.want(err, nil)
	agent, err := c.UserByAgentKey(c.t.Context(), key.Token)
	c.want(err, nil)
	return agent
}

// agentPolicy adds a policy that only agents can use.
func (c *company) agentPolicy(mode, access string) {
	c.t.Helper()
	p := c.policy
	p.Name, p.Agents, p.Access = "agents "+mode+" "+access, mode, access
	p.Steps = p.Steps[:1] // leads
	c.policyID, c.policy = c.newPolicy(p), p
}

// open asks as the agent and lets the lead approve.
func (c *company) open(agent model.User, access string) string {
	c.t.Helper()
	id, err := c.ask(agent, access, 10)
	c.want(err, nil)
	c.want(c.approve(c.lead, id, ""), nil)
	return id
}

func (c *company) query(agent model.User, id, operation, args string) (QueryResult, error) {
	c.t.Helper()
	in := RunQueryInput{}
	c.want(json.Unmarshal([]byte(args), &in), nil)
	in.RequestID, in.Operation, in.Database = id, operation, c.data.Name()
	if in.Collection == "" {
		in.Collection = "coupons"
	}
	return c.RunQuery(c.t.Context(), agent, in)
}

func (c *company) noQueryUsers() {
	c.t.Helper()
	n, err := c.db.Collection(model.GrantCollection).CountDocuments(c.t.Context(),
		bson.D{{Key: "removed_at", Value: nil}, {Key: "end_status", Value: ""}})
	c.want(err, nil)
	if n != 0 {
		c.t.Fatalf("%d query users are still there", n)
	}
}

func TestAgentIsSeparateFromItsOwner(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	peoplePolicy := c.policyID
	c.admin.LoggedInAt = c.clock
	adminAgent := c.agentOf(c.admin, "boss")
	agent := c.agentOf(c.dev, "helper")

	// A policy for people gives agents nothing, and the other way round.
	_, err := c.ask(agent, model.AccessRead, 10)
	c.want(err, errPolicyNotForYou)
	c.agentPolicy(model.AgentCredential, model.AccessRead)
	_, err = c.ask(c.dev, model.AccessRead, 10)
	c.want(err, errPolicyNotForYou)
	access, err := c.ListAccess(ctx, agent)
	c.want(err, nil)
	if len(access) != 1 || access[0].ID == peoplePolicy {
		t.Fatalf("agent access = %+v, want only the agent policy", access)
	}

	id := c.open(agent, model.AccessRead)
	// The owner cannot approve it, the owner cannot take it.
	c.want(c.approve(c.dev, id, ""), errRequestChanged)
	_, err = c.TakeAccess(ctx, c.dev, id)
	c.want(err, errForbidden)
	// Another agent, also of an admin, does not even see it.
	for _, other := range []model.User{adminAgent, c.agentOf(c.dev, "second")} {
		_, err = c.GetRequest(ctx, other, id)
		c.want(err, errNotFound)
	}
	c.want(c.approve(adminAgent, id, ""), errNotFound)

	cred, err := c.TakeAccess(ctx, agent, id)
	c.want(err, nil)
	c.want(c.read(c.login(cred), "coupons"), nil)
	view, err := c.GetRequest(ctx, c.dev, id)
	c.want(err, nil)
	if view.Requester.Agent != "helper" || !view.CanRevoke || view.CanNewPassword {
		t.Fatalf("owner view = %+v", view)
	}

	// Removing the key ends the access.
	c.want(c.DeleteAgent(ctx, c.lead, agent.Agent.ID.Hex()), errNotFound) // not theirs
	c.want(c.DeleteAgent(ctx, c.dev, agent.Agent.ID.Hex()), nil)
	c.want(c.removeExpired(ctx, bson.D{}), nil)
	c.wantGone(cred)
	c.wantStatus(id, model.StatusRevoked)
}

func TestAgentKeyExpires(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	key, err := c.CreateAgent(ctx, c.dev, CreateAgentInput{Name: "a"})
	c.want(err, nil)
	_, err = c.CreateAgent(ctx, c.dev, CreateAgentInput{Name: "a"})
	c.want(err, errAgentExists)
	c.clock = c.clock.Add(agentKeyLifetime)
	_, err = c.UserByAgentKey(ctx, key.Token)
	c.want(err, ErrNotAuthenticated)
	_, err = c.CreateAgent(ctx, c.dev, CreateAgentInput{Name: "b"}) // the login is 30 days old
	c.want(err, errLoginAgain)
}

func TestAgentReadQueries(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	agent := c.agentOf(c.dev, "helper")
	c.agentPolicy(model.AgentQuery, model.AccessRead)
	for range target.MaxDocuments {
		_, err := c.data.Collection("coupons").InsertOne(ctx, bson.D{{Key: "name", Value: "more"}})
		c.want(err, nil)
	}
	id, err := c.ask(agent, model.AccessRead, 10)
	c.want(err, nil)
	_, err = c.query(agent, id, "find", `{}`)
	c.want(err, errAccessNotOpen) // not approved yet
	c.want(c.approve(c.lead, id, ""), nil)
	_, err = c.TakeAccess(ctx, agent, id)
	c.want(err, errQueryOnly) // never a password
	_, err = c.query(c.dev, id, "find", `{}`)
	c.want(err, errNotQueryAccess)

	res, err := c.query(agent, id, "find", `{}`)
	c.want(err, nil)
	if res.Status != model.QueryDone || len(res.Result.Documents) != target.MaxDocuments || !res.Result.Truncated {
		t.Fatalf("find = %s, %d documents, truncated %t", res.Status, len(res.Result.Documents), res.Result.Truncated)
	}
	c.wantStatus(id, model.StatusActive)
	res, err = c.query(agent, id, "count", `{"filter":{"name":"coupons"}}`)
	c.want(err, nil)
	if res.Documents != 1 {
		t.Fatalf("count = %d, want 1", res.Documents)
	}
	// MongoDB enforces the rights: another collection, $lookup into it, and
	// writing with $out all fail, and the reason is told.
	for _, q := range []struct{ op, args string }{
		{"find", `{"collection":"customers"}`},
		{"aggregate", `{"pipeline":[{"$lookup":{"from":"customers","pipeline":[],"as":"x"}}]}`},
		{"aggregate", `{"pipeline":[{"$out":"copy"}]}`},
	} {
		res, err = c.query(agent, id, q.op, q.args)
		c.want(err, nil)
		if res.Status != model.QueryFailed || !strings.Contains(res.Error, "not allowed") || res.Result != nil {
			t.Fatalf("%s %s = %+v, want refused", q.op, q.args, res.Query)
		}
	}
	res, err = c.query(agent, id, "find", `{"filter":{"$nope":1}}`)
	c.want(err, nil)
	if res.Status != model.QueryFailed || !strings.Contains(res.Error, "$nope") {
		t.Fatalf("bad filter = %+v", res.Query)
	}
	_, err = c.query(agent, id, "deleteMany", `{"filter":{}}`)
	c.want(err, errReadOnly)
	c.noQueryUsers()

	list, err := c.ListQueries(ctx, c.lead, id)
	c.want(err, nil)
	if len(list) != 6 || list[5].Operation != "find" {
		t.Fatalf("saved queries = %d", len(list))
	}

	c.clock = c.clock.Add(10 * time.Minute)
	_, err = c.query(agent, id, "find", `{}`)
	c.want(err, errAccessNotOpen)
	c.want(c.removeExpired(ctx, bson.D{}), nil)
	c.wantStatus(id, model.StatusExpired)
}

func TestAgentWritesNeedAPerson(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	agent := c.agentOf(c.dev, "helper")
	c.agentPolicy(model.AgentQuery, model.AccessWrite)
	id := c.open(agent, model.AccessWrite)
	coupons := c.data.Collection("coupons")
	count := func(filter bson.D) int64 {
		n, err := coupons.CountDocuments(ctx, filter)
		c.want(err, nil)
		return n
	}

	_, err := c.query(agent, id, "deleteMany", `{}`)
	c.want(err, errBadQuery) // no filter
	res, err := c.query(agent, id, "updateMany", `{"filter":{"name":"coupons"},"update":{"$set":{"used":true}}}`)
	c.want(err, nil)
	if res.Status != model.QueryPending || res.Matched != 1 || count(bson.D{{Key: "used", Value: true}}) != 0 {
		t.Fatalf("write = %+v, want it to wait", res.Query)
	}
	queryID := res.ID.Hex()
	view, err := c.GetRequest(ctx, c.lead, id)
	c.want(err, nil)
	if !view.CanDecide {
		t.Fatal("the approver cannot decide")
	}
	c.want(c.ApproveQuery(ctx, c.dev, id, queryID, CodeInput{}), errNotApprover) // the owner
	c.want(c.ApproveQuery(ctx, agent, id, queryID, CodeInput{}), errWriteNeedsPerson)
	c.want(c.ApproveQuery(ctx, c.lead, id, queryID, CodeInput{}), nil)
	c.want(c.ApproveQuery(ctx, c.lead, id, queryID, CodeInput{}), errQueryChanged) // once
	if count(bson.D{{Key: "used", Value: true}}) != 1 {
		t.Fatal("the approved write did not run")
	}

	res, err = c.query(agent, id, "deleteMany", `{"filter":{}}`)
	c.want(err, nil)
	c.want(c.RejectQuery(ctx, c.lead, id, res.ID.Hex()), nil)
	res, err = c.query(agent, id, "insertMany", `{"documents":[{"name":"new"}]}`)
	c.want(err, nil)
	c.want(c.EndAccess(ctx, agent, id), nil)
	c.want(c.ApproveQuery(ctx, c.lead, id, res.ID.Hex(), CodeInput{}), errAccessNotOpen)
	if count(bson.D{}) != 1 {
		t.Fatalf("coupons = %d, want 1: nothing rejected or late may run", count(bson.D{}))
	}
	c.want(c.removeExpired(ctx, bson.D{}), nil)
	c.wantStatus(id, model.StatusRevoked)
	c.noQueryUsers()
}

func TestAgentWriteIsPinnedAndLimited(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	agent := c.agentOf(c.dev, "helper")
	c.agentPolicy(model.AgentQuery, model.AccessWrite)
	c.policy.MaxWriteDocuments = 2
	c.want(c.SavePolicy(ctx, c.admin, c.policyID, c.policy), nil)
	id := c.open(agent, model.AccessWrite)
	coupons := c.data.Collection("coupons")
	add := func(n int) {
		for range n {
			_, err := coupons.InsertOne(ctx, bson.D{{Key: "name", Value: "old"}})
			c.want(err, nil)
		}
	}
	count := func() int64 {
		n, err := coupons.CountDocuments(ctx, bson.D{{Key: "name", Value: "old"}})
		c.want(err, nil)
		return n
	}
	add(3)

	// More than the limit: refused at once, nobody is asked.
	for _, q := range []struct{ op, args string }{
		{"deleteMany", `{"filter":{"name":"old"}}`},
		{"updateMany", `{"filter":{"name":"old"},"update":{"$set":{"used":true}}}`},
		{"insertMany", `{"documents":[{},{},{}]}`},
	} {
		res, err := c.query(agent, id, q.op, q.args)
		c.want(err, nil)
		if res.Status != model.QueryFailed || !strings.Contains(res.Error, "at most 2") {
			t.Fatalf("%s = %+v, want refused", q.op, res.Query)
		}
	}

	// Only the documents that matched when the agent asked are changed.
	_, err := coupons.DeleteMany(ctx, bson.D{{Key: "name", Value: "old"}})
	c.want(err, nil)
	add(2)
	res, err := c.query(agent, id, "deleteMany", `{"filter":{"name":"old"}}`)
	c.want(err, nil)
	if res.Matched != 2 {
		t.Fatalf("matched = %d, want 2", res.Matched)
	}
	add(5)
	c.want(c.ApproveQuery(ctx, c.lead, id, res.ID.Hex(), CodeInput{}), nil)
	if n := count(); n != 5 {
		t.Fatalf("left = %d, want 5", n)
	}

	// A lower limit also stops a write that already waits.
	_, err = coupons.DeleteMany(ctx, bson.D{{Key: "name", Value: "old"}})
	c.want(err, nil)
	add(2)
	res, err = c.query(agent, id, "deleteMany", `{"filter":{"name":"old"}}`)
	c.want(err, nil)
	c.policy.MaxWriteDocuments = 1
	c.want(c.SavePolicy(ctx, c.admin, c.policyID, c.policy), nil)
	c.want(c.ApproveQuery(ctx, c.lead, id, res.ID.Hex(), CodeInput{}), errWriteLimit)
	if n := count(); n != 2 {
		t.Fatalf("left = %d, want 2", n)
	}
}

func TestAgentCannotApproveWrites(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	agent := c.agentOf(c.dev, "helper")
	c.agentPolicy(model.AgentQuery, model.AccessWrite)
	c.policy.Steps = []model.PolicyStep{{Approvers: c.policy.Steps[0].Approvers, AllowAgents: true}}
	c.want(c.SavePolicy(ctx, c.admin, c.policyID, c.policy), nil)
	id := c.open(agent, model.AccessWrite)
	res, err := c.query(agent, id, "insertMany", `{"documents":[{"name":"new"}]}`)
	c.want(err, nil)

	c.lead.LoggedInAt = c.clock
	key, err := c.CreateAgent(ctx, c.lead, CreateAgentInput{Name: "approver", Approves: true})
	c.want(err, nil)
	approver, err := c.UserByAgentKey(ctx, key.Token)
	c.want(err, nil)
	c.want(c.ApproveQuery(ctx, approver, id, res.ID.Hex(), CodeInput{}), errWriteNeedsPerson)
	c.want(c.RejectQuery(ctx, approver, id, res.ID.Hex()), nil) // refusing is fine
}

func TestAgentReadLimit(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	agent := c.agentOf(c.dev, "helper")
	c.agentPolicy(model.AgentQuery, model.AccessWrite)
	c.policy.MaxReadDocuments = 5
	c.want(c.SavePolicy(ctx, c.admin, c.policyID, c.policy), nil)
	for range 9 {
		_, err := c.data.Collection("coupons").InsertOne(ctx, bson.D{{Key: "name", Value: "more"}})
		c.want(err, nil)
	}
	id := c.open(agent, model.AccessWrite)

	// Every query costs at least one, also a failed one, a count and a write.
	for _, q := range []struct{ op, args string }{
		{"find", `{"filter":{"$nope":1}}`},
		{"count", `{}`},
		{"insertMany", `{"documents":[{}]}`},
	} {
		_, err := c.query(agent, id, q.op, q.args)
		c.want(err, nil)
	}
	res, err := c.query(agent, id, "find", `{}`)
	c.want(err, nil)
	if len(res.Result.Documents) != 2 || !res.Result.Truncated {
		t.Fatalf("find = %d documents, truncated %t, want the 2 that are left", len(res.Result.Documents), res.Result.Truncated)
	}
	for _, op := range []string{"find", "count", "deleteMany"} {
		_, err = c.query(agent, id, op, `{"filter":{}}`)
		c.want(err, errReadLimit)
	}

	req, err := c.GetRequest(ctx, c.lead, id)
	c.want(err, nil)
	if r := req.Reading; r == nil || r.Documents != 5 || r.MaxDocuments != 5 || r.Bytes == 0 || r.AgentDocuments24h != 5 {
		t.Fatalf("reading = %+v", r)
	}
}

func TestAgentReadLimitAtTheSameTimeAndInBytes(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	agent := c.agentOf(c.dev, "helper")
	c.agentPolicy(model.AgentQuery, model.AccessRead)
	c.policy.MaxReadDocuments, c.policy.MaxReadMB = 150, 1
	c.want(c.SavePolicy(ctx, c.admin, c.policyID, c.policy), nil)
	for range 100 {
		_, err := c.data.Collection("coupons").InsertOne(ctx, bson.D{{Key: "name", Value: "more"}})
		c.want(err, nil)
	}
	id := c.open(agent, model.AccessRead)
	_, err := c.query(agent, id, "count", `{}`) // opens the access
	c.want(err, nil)

	var got atomic.Int64
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			res, err := c.RunQuery(ctx, agent, RunQueryInput{RequestID: id, QueryArgs: QueryArgs{
				Operation: "find", Database: c.data.Name(), Collection: "coupons"}})
			if err == nil && res.Result != nil {
				got.Add(int64(len(res.Result.Documents)))
			}
		})
	}
	wg.Wait()
	if n := got.Load(); n == 0 || n > 149 {
		t.Fatalf("5 finds at once returned %d documents, the limit leaves 149", n)
	}

	// One big document counts as one, so bytes have their own limit.
	_, err = c.data.Collection("coupons").DeleteMany(ctx, bson.D{})
	c.want(err, nil)
	for range 3 {
		_, err := c.data.Collection("coupons").InsertOne(ctx, bson.D{{Key: "name", Value: strings.Repeat("x", 100<<10)}})
		c.want(err, nil)
	}
	id = c.open(agent, model.AccessRead)
	const packed = `{"pipeline":[{"$group":{"_id":null,"all":{"$push":"$$ROOT"}}}]}`
	bytes := 0
	for range 20 {
		res, err := c.query(agent, id, "aggregate", packed)
		if errors.Is(err, errReadLimit) || (err == nil && res.Result != nil && res.Result.Truncated) {
			break
		}
		c.want(err, nil)
		bytes += len(res.Result.Documents[0])
	}
	if bytes == 0 || bytes > 1<<20 {
		t.Fatalf("read %d bytes, the limit is 1 MB", bytes)
	}
}

func TestAgentPrivateFields(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	agent := c.agentOf(c.dev, "helper")
	for _, d := range []bson.D{
		{{Key: "_id", Value: 1}, {Key: "name", Value: "b"}, {Key: "email", Value: "secret1@x"}, {Key: "profile", Value: bson.D{{Key: "city", Value: "Izmir"}, {Key: "phone", Value: "secret2"}}},
			{Key: "cards", Value: bson.A{bson.D{{Key: "no", Value: "secret3"}}}}},
		{{Key: "_id", Value: 2}, {Key: "name", Value: "a"}, {Key: "email", Value: "secret4@x"}},
	} {
		_, err := c.data.Collection("people").InsertOne(ctx, d)
		c.want(err, nil)
	}
	c.want(c.data.CreateView(ctx, "contacts", "people", bson.A{bson.D{{Key: "$project", Value: bson.D{{Key: "mail", Value: "$email"}}}}}), nil)
	c.agentPolicy(model.AgentQuery, model.AccessWrite)
	c.policy.Resources = []string{c.data.Name() + ".*"}
	c.want(c.SavePolicy(ctx, c.admin, c.policyID, c.policy), nil)

	// An insert that waits when the fields become private never runs.
	id := c.open(agent, model.AccessWrite)
	waiting, err := c.query(agent, id, "insertMany", `{"collection":"people","documents":[{"name":"c"}]}`)
	c.want(err, nil)

	private := SavePrivateFieldsInput{PrivateFields: []model.PrivateFields{
		{Collection: c.data.Name() + ".people", Fields: []string{"email", "profile.phone", "cards.no", "profile.phone.old"}}}}
	c.want(c.SavePrivateFields(ctx, c.dev, c.policy.ClusterID, private), errForbidden)
	c.want(c.SavePrivateFields(ctx, c.agentOf(c.admin, "boss"), c.policy.ClusterID, private), errForbidden)
	for _, bad := range []model.PrivateFields{
		{Collection: c.data.Name() + ".*", Fields: []string{"a"}},
		{Collection: c.data.Name() + ".people", Fields: []string{"cards.0.no"}},
		{Collection: c.data.Name() + ".people", Fields: []string{"$email"}},
	} {
		c.want(c.SavePrivateFields(ctx, c.admin, c.policy.ClusterID, SavePrivateFieldsInput{PrivateFields: []model.PrivateFields{bad}}), errPrivateName)
	}
	c.want(c.SavePrivateFields(ctx, c.admin, c.policy.ClusterID, private), nil)
	clusters, err := c.ListClusters(ctx, c.admin)
	c.want(err, nil)
	if got := clusters[0].PrivateFields; len(got) != 1 || strings.Join(got[0].Fields, " ") != "cards.no email profile.phone" {
		t.Fatalf("private fields = %+v", got)
	}

	// Every way to read, filter or copy a field gives nothing of it.
	read := func(operation, args string) QueryResult {
		t.Helper()
		res, err := c.query(agent, id, operation, args)
		c.want(err, nil)
		out, err := json.Marshal(res)
		c.want(err, nil)
		if res.Result != nil && strings.Contains(string(out), "secret") && !strings.Contains(res.Text, "secret") {
			t.Fatalf("%s %s leaked: %s", operation, args, out)
		}
		return res
	}
	if res := read("find", `{"collection":"people","sort":{"name":1},"projection":{"name":1,"email":1,"x":"$email","profile":1}}`); res.Result == nil ||
		len(res.Result.Documents) != 2 || !strings.Contains(string(res.Result.Documents[1]), "Izmir") {
		t.Fatalf("find = %+v", res)
	}
	read("find", `{"collection":"people"}`)
	read("aggregate", `{"collection":"people","pipeline":[{"$group":{"_id":null,"all":{"$push":"$$ROOT"},"mail":{"$push":"$email"}}}]}`)
	read("aggregate", `{"collection":"people","pipeline":[{"$facet":{"a":[{"$set":{"p":"$profile.phone","c":"$cards.no"}}]}}]}`)
	for _, filter := range []string{
		`{"email":"secret1@x"}`,
		`{"email":{"$regex":"^s"}}`,
		`{"email":{"$exists":true}}`,
		`{"profile.phone":"secret2"}`,
		`{"cards.no":"secret3"}`,
		`{"cards":{"$elemMatch":{"no":"secret3"}}}`,
		`{"$or":[{"email":"secret1@x"},{"name":"nobody"}]}`,
		`{"$expr":{"$eq":["$email","secret1@x"]}}`,
		`{"$expr":{"$eq":[{"$getField":"email"},"secret1@x"]}}`,
		`{"$jsonSchema":{"required":["email"]}}`,
	} {
		for _, op := range []string{"find", "count"} {
			res := read(op, `{"collection":"people","filter":`+filter+`}`)
			if res.Status == model.QueryDone && res.Documents != 0 {
				t.Fatalf("%s %s matched %d", op, filter, res.Documents)
			}
		}
	}
	if res := read("count", `{"collection":"people","filter":{"name":"a"}}`); res.Result == nil || res.Result.Count != 1 {
		t.Fatalf("count = %+v", res)
	}
	// Refused: ways around the pipeline.
	for _, q := range [][2]string{
		{"find", `{"collection":"people","sort":{"email":1}}`},
		{"find", `{"collection":"people","sort":{"profile":1}}`},
		{"find", `{"collection":"people","filter":{"$text":{"$search":"secret1"}}}`},
		{"aggregate", `{"collection":"people","pipeline":[{"$unionWith":"people"}]}`},
		{"aggregate", `{"pipeline":[{"$lookup":{"from":"people","pipeline":[],"as":"p"}}],"collection":"people"}`},
		{"find", `{"collection":"contacts"}`},
		{"aggregate", `{"collection":"contacts","pipeline":[]}`},
		{"count", `{"collection":"contacts"}`},
	} {
		if res := read(q[0], q[1]); res.Status != model.QueryFailed {
			t.Fatalf("%s %s = %s, want failed", q[0], q[1], res.Status)
		}
	}
	for _, q := range [][2]string{
		{"insertMany", `{"collection":"people","documents":[{}]}`},
		{"updateMany", `{"collection":"people","filter":{},"update":{"$rename":{"email":"note"}}}`},
		{"deleteMany", `{"collection":"people","filter":{"email":"secret1@x"}}`},
	} {
		_, err := c.query(agent, id, q[0], q[1])
		c.want(err, errPrivateWrite)
	}
	c.want(c.ApproveQuery(ctx, c.lead, id, waiting.ID.Hex(), CodeInput{}), nil)
	// The view is refused also with a policy that names only the view.
	c.policy.Resources = []string{c.data.Name() + ".contacts"}
	c.want(c.SavePolicy(ctx, c.admin, c.policyID, c.policy), nil)
	other := c.agentOf(c.dev, "second")
	res, err := c.query(other, c.open(other, model.AccessRead), "find", `{"collection":"contacts"}`)
	c.want(err, nil)
	if res.Status != model.QueryFailed || !strings.Contains(res.Error, "view") {
		t.Fatalf("view = %s %q", res.Status, res.Error)
	}
	n, err := c.data.Collection("people").CountDocuments(ctx, bson.D{})
	c.want(err, nil)
	if n != 2 {
		t.Fatalf("people = %d, the insert ran", n)
	}
	c.noQueryUsers()
}

func TestAgentPrivateFieldsEndTemporaryUsers(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	agent := c.agentOf(c.dev, "helper")
	c.agentPolicy(model.AgentCredential, model.AccessRead)
	id := c.open(agent, model.AccessRead)
	cred, err := c.TakeAccess(ctx, agent, id)
	c.want(err, nil)

	// A private field anywhere in the database: a view could show it.
	c.want(c.SavePrivateFields(ctx, c.admin, c.policy.ClusterID, SavePrivateFieldsInput{PrivateFields: []model.PrivateFields{
		{Collection: c.data.Name() + ".other", Fields: []string{"email"}}}}), nil)
	c.revoke(ctx)
	c.wantGone(cred)
	c.wantStatus(id, model.StatusRevoked)
	_, err = c.ask(agent, model.AccessRead, 10)
	c.want(err, errPrivateUser)
	c.want(c.SavePolicy(ctx, c.admin, c.policyID, c.policy), errPrivateUser)
}
