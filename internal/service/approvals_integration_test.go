//go:build integration

package service

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// An agent approves only with both switches on: the policy step and its key.
func TestAgentApproval(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	svc := c.Service

	agentOf := func(owner model.User, name string, approves bool) model.User {
		t.Helper()
		owner.LoggedInAt = svc.now()
		key, err := svc.CreateAgent(ctx, owner, CreateAgentInput{Name: name, Approves: approves})
		if err != nil {
			t.Fatalf("CreateAgent() error = %v", err)
		}
		agent, err := svc.UserByAgentKey(ctx, key.Token)
		if err != nil {
			t.Fatalf("UserByAgentKey() error = %v", err)
		}
		return agent
	}
	leads := []string{"acme/leads"}
	withSteps := func(name string, steps ...model.PolicyStep) SavePolicyInput {
		p := c.policy
		p.Name, p.Steps = name, steps
		return p
	}
	ask := func(policyID string) string {
		t.Helper()
		req, err := svc.CreateRequest(ctx, c.dev, CreateRequestInput{PolicyID: policyID,
			Resources: c.policy.Resources, Access: model.AccessRead, Minutes: 10, Reason: "look"})
		if err != nil {
			t.Fatalf("CreateRequest() error = %v", err)
		}
		return req.ID
	}

	both := withSteps("both", model.PolicyStep{Approvers: leads, RequireCode: true, AllowAgents: true})
	if err := svc.SavePolicy(ctx, c.admin, "", both); !errors.Is(err, errAgentStepCode) {
		t.Fatalf("code and agents in one step: error = %v", err)
	}
	open := c.newPolicy(withSteps("open", model.PolicyStep{Approvers: leads, AllowAgents: true}))
	closed := c.newPolicy(withSteps("closed", model.PolicyStep{Approvers: leads}))

	approver, asker := agentOf(c.lead, "approver", true), agentOf(c.lead, "asker", false)

	inClosed, inOpen := ask(closed), ask(open)
	for name, tt := range map[string]struct {
		agent model.User
		id    string
	}{"the step does not allow agents": {approver, inClosed}, "the key may not approve": {asker, inOpen}} {
		if err := c.approve(tt.agent, tt.id, ""); err == nil {
			t.Fatalf("%s: the agent approved", name)
		}
	}
	list, err := svc.ListApprovals(ctx, approver)
	if err != nil || len(list.Requests) != 1 || list.Requests[0].ID != inOpen {
		t.Fatalf("ListApprovals() = %+v, %v; want only the open request", list, err)
	}
	if err := c.approve(approver, inOpen, ""); err != nil {
		t.Fatalf("agent approval error = %v", err)
	}
	got, err := svc.GetRequest(ctx, approver, inOpen)
	if err != nil || got.Status != model.StatusApproved || got.Approvals[0].By.Agent != "approver" || got.Approvals[0].CodeChecked {
		t.Fatalf("GetRequest() = %+v, %v", got, err)
	}
	notes, err := svc.ListNotifications(ctx, c.lead)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range notes {
		found = found || n.Text == "Your agent approver approved a request of "+c.dev.Email+"."
	}
	if !found {
		t.Fatalf("the owner was not told: %+v", notes)
	}

	// The owner's own request: their agent may not approve it.
	own, err := svc.CreateRequest(ctx, c.both, CreateRequestInput{PolicyID: open,
		Resources: c.policy.Resources, Access: model.AccessRead, Minutes: 10, Reason: "mine"})
	if err != nil {
		t.Fatalf("CreateRequest() error = %v", err)
	}
	if err := c.approve(agentOf(c.both, "mine", true), own.ID, ""); err == nil {
		t.Fatal("an agent approved its owner's request")
	}
}

// An agent never approves write access, also not for one query, which would
// then run with no person.
func TestAgentNeverApprovesWrite(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	p := c.policy
	p.Name, p.Access = "write", model.AccessWrite
	p.Steps = []model.PolicyStep{{Approvers: []string{"acme/leads"}, AllowAgents: true}}
	c.policyID = c.newPolicy(p)
	c.lead.LoggedInAt = c.now()
	key, err := c.CreateAgent(ctx, c.lead, CreateAgentInput{Name: "bot", Approves: true})
	c.want(err, nil)
	agent, err := c.UserByAgentKey(ctx, key.Token)
	c.want(err, nil)

	write, err := c.ask(c.dev, model.AccessWrite, 5)
	c.want(err, nil)
	c.want(c.approve(agent, write, ""), errNotApprover)

	p.Name, p.Queries = "one write", true
	one, err := c.CreateRequest(ctx, c.dev, CreateRequestInput{PolicyID: c.newPolicy(p), Reason: "fix",
		Query: &QueryArgs{Operation: "deleteMany", Database: c.data.Name(), Collection: "coupons", Filter: json.RawMessage(`{}`)}})
	c.want(err, nil)
	c.want(c.approve(agent, one.ID, ""), errNotApprover)

	c.want(c.approve(c.lead, write, ""), nil) // a person still can
}

// A manager can keep collections from agents, and require a person.
func TestAgentGuards(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	p := c.policy
	p.Name, p.Steps = "agents", []model.PolicyStep{{Approvers: []string{"acme/leads"}, AllowAgents: true}}
	c.policyID = c.newPolicy(p)
	c.lead.LoggedInAt = c.now()
	key, err := c.CreateAgent(ctx, c.lead, CreateAgentInput{Name: "bot", Approves: true})
	c.want(err, nil)
	agent, err := c.UserByAgentKey(ctx, key.Token)
	c.want(err, nil)

	c.want(c.SaveAgentGuards(ctx, c.dev, "prod", SaveAgentGuardsInput{}), errForbidden)
	c.want(c.SaveAgentGuards(ctx, agent, "prod", SaveAgentGuardsInput{}), errForbidden)
	c.want(c.SaveAgentGuards(ctx, c.admin, "prod", SaveAgentGuardsInput{Sensitive: []string{"coupons"}}), errSensitiveName)

	id := c.mustAsk(c.dev)
	db := c.data.Name()
	for _, guard := range []SaveAgentGuardsInput{
		{Sensitive: []string{db + ".coupons"}},
		{Sensitive: []string{db + ".*"}},
		{RequirePerson: true},
	} {
		c.want(c.SaveAgentGuards(ctx, c.admin, "prod", guard), nil)
		c.want(c.approve(agent, id, ""), errNotApprover)
	}
	// Another collection is not sensitive.
	c.want(c.SaveAgentGuards(ctx, c.admin, "prod", SaveAgentGuardsInput{Sensitive: []string{db + ".other"}}), nil)
	c.want(c.approve(agent, id, ""), nil)

	// With two steps, an agent may complete what a person started.
	p.Name, p.Steps = "two", []model.PolicyStep{p.Steps[0], {Approvers: []string{"acme/dba"}}}
	p.Steps[0], p.Steps[1] = p.Steps[1], p.Steps[0]
	c.policyID = c.newPolicy(p)
	id = c.mustAsk(c.dev)
	c.want(c.SaveAgentGuards(ctx, c.admin, "prod", SaveAgentGuardsInput{RequirePerson: true}), nil)
	c.want(c.approve(c.dba, id, ""), nil)
	c.want(c.approve(agent, id, ""), nil)
}
