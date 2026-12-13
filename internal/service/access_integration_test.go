//go:build integration

package service

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// company is a service with two IdPs, one managed cluster ("prod", allowed for
// acme only) and a policy: developers ask, leads approve, then DBAs approve.
type company struct {
	*Service
	t        *testing.T
	admin    model.User
	dev      model.User
	lead     model.User
	dba      model.User
	both     model.User // developer, lead and DBA at once
	partner  model.User // the developer's second account, in the other IdP
	policy   SavePolicyInput
	policyID string
	data     *mongo.Database // what the policy is about
	clock    time.Time
}

func newCompany(t *testing.T) *company {
	t.Helper()
	c := &company{Service: newTestService(t), t: t, clock: time.Now()}
	c.now = func() time.Time { return c.clock }
	ctx := t.Context()
	for _, id := range []string{"acme", "partner"} {
		_, err := c.db.Collection(model.IDPCollection).InsertOne(ctx, model.IDP{ID: id, Name: id, Enabled: true})
		c.want(err, nil)
	}
	c.admin = c.newUser("acme", "admin@x.com")
	c.admin.IsAdmin = true
	_, err := c.db.Collection(model.UserCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: c.admin.ID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "is_admin", Value: true}}}})
	c.want(err, nil)
	c.want(c.setOwner(ctx, c.admin.ID), nil)
	c.dev = c.newUser("acme", "dev@x.com", "developers")
	c.lead = c.newUser("acme", "lead@x.com", "leads")
	c.dba = c.newUser("acme", "dba@x.com", "dba")
	c.both = c.newUser("acme", "both@x.com", "developers", "leads", "dba")
	c.partner = c.newUser("partner", "dev@x.com", "developers", "leads", "dba")

	c.data = c.client.Database(c.db.Name() + "_shop")
	t.Cleanup(func() { _ = c.data.Drop(context.Background()) }) // t.Context() is done in cleanup
	// The managed cluster is shared: end every access, so no user stays on it.
	t.Cleanup(func() {
		c.clock = c.clock.Add(48 * time.Hour)
		_ = c.removeExpired(context.Background(), bson.D{}) // t.Context() is done in cleanup
	})
	for _, name := range []string{"coupons", "customers"} {
		_, err := c.data.Collection(name).InsertOne(ctx, bson.D{{Key: "name", Value: name}})
		c.want(err, nil)
	}
	res, err := c.AddCluster(ctx, c.admin, AddClusterInput{ID: "prod",
		// KeepPassword: the test URI is the root user that every test uses.
		SaveClusterInput: SaveClusterInput{Name: "Prod", URI: os.Getenv("LEASEGATE_TEST_URI"), AllowedIDPs: []string{"acme"}, KeepPassword: true}})
	if err != nil || !res.Saved {
		t.Fatalf("AddCluster() = %+v, %v", res, err)
	}
	c.policy = SavePolicyInput{ClusterID: "prod", Name: "read", Requesters: []string{"acme/developers"},
		Resources: []string{c.data.Name() + ".coupons"}, Access: model.AccessRead, MaxMinutes: 30,
		Steps: []model.PolicyStep{{Approvers: []string{"acme/leads"}}, {Approvers: []string{"acme/dba"}}}}
	c.policyID = c.newPolicy(c.policy)
	return c
}

func (c *company) newUser(idp, email string, groups ...string) model.User {
	c.t.Helper()
	u := model.User{ID: bson.NewObjectID(), IDPID: idp, Subject: email, Email: email, LoggedInAt: c.clock}
	_, err := c.db.Collection(model.UserCollection).InsertOne(c.t.Context(), u)
	c.want(err, nil)
	c.want(c.setGroups(c.t.Context(), u, groups), nil)
	return u
}

func (c *company) newPolicy(p SavePolicyInput) string {
	c.t.Helper()
	c.want(c.SavePolicy(c.t.Context(), c.admin, "", p), nil)
	list, err := c.ListPolicies(c.t.Context(), c.admin)
	c.want(err, nil)
	return list[slices.IndexFunc(list, func(l Policy) bool { return l.Name == p.Name })].ID
}

func (c *company) ask(u model.User, access string, minutes int) (string, error) {
	req, err := c.CreateRequest(c.t.Context(), u, CreateRequestInput{
		PolicyID: c.policyID, Resources: c.policy.Resources, Access: access, Minutes: minutes, Reason: "ticket 1"})
	return req.ID, err
}

func (c *company) mustAsk(u model.User) string {
	c.t.Helper()
	id, err := c.ask(u, model.AccessRead, 10)
	c.want(err, nil)
	return id
}

func (c *company) approve(u model.User, id, code string) error {
	return c.ApproveRequest(c.t.Context(), u, id, CodeInput{Code: code})
}

// take gets a request through both approvals and takes the access.
func (c *company) take(id string) Credentials {
	c.t.Helper()
	c.want(c.approve(c.lead, id, ""), nil)
	c.want(c.approve(c.dba, id, ""), nil)
	cred, err := c.TakeAccess(c.t.Context(), c.dev, id)
	c.want(err, nil)
	return cred
}

func (c *company) want(got, want error) {
	c.t.Helper()
	if !errors.Is(got, want) {
		c.t.Fatalf("error = %v, want %v", got, want)
	}
}

func (c *company) wantStatus(id, want string) {
	c.t.Helper()
	req, err := c.GetRequest(c.t.Context(), c.admin, id)
	if err != nil || req.Status != want {
		c.t.Fatalf("status = %q, %v; want %q", req.Status, err, want)
	}
}

// login opens the data with nothing but the connection string the user got.
func (c *company) login(cred Credentials) *mongo.Database {
	c.t.Helper()
	client, err := mongo.Connect(options.Client().ApplyURI(cred.URI).SetTimeout(5 * time.Second))
	c.want(err, nil)
	c.t.Cleanup(func() { _ = client.Disconnect(context.Background()) }) // t.Context() is done in cleanup
	return client.Database(c.data.Name())
}

func (c *company) read(db *mongo.Database, collection string) error {
	return db.Collection(collection).FindOne(c.t.Context(), bson.D{}).Err()
}

func (c *company) wantGone(cred Credentials) {
	c.t.Helper()
	if err := c.read(c.login(cred), "coupons"); err == nil || !strings.Contains(err.Error(), "AuthenticationFailed") {
		c.t.Fatalf("login of a removed user: %v, want AuthenticationFailed", err)
	}
}

func TestReadAccessAndExpiry(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	id := c.mustAsk(c.dev)
	cred := c.take(id)
	db := c.login(cred)
	c.want(c.read(db, "coupons"), nil)
	if c.read(db, "customers") == nil {
		t.Fatal("the temporary user can read another collection")
	}
	if _, err := db.Collection("coupons").InsertOne(ctx, bson.D{}); err == nil {
		t.Fatal("a read user can write")
	}
	_, err := c.TakeAccess(ctx, c.dev, id)
	c.want(err, errRequestChanged) // the password is shown once

	c.clock = c.clock.Add(9 * time.Minute)
	c.want(c.removeExpired(ctx, bson.D{}), nil)
	c.want(c.read(db, "coupons"), nil)
	c.clock = c.clock.Add(time.Minute)
	c.want(c.removeExpired(ctx, bson.D{}), nil)
	if c.read(db, "coupons") == nil {
		t.Fatal("the open connection can still read after the end")
	}
	c.wantGone(cred)
	c.wantStatus(id, model.StatusExpired)
}

func TestWriteAccessAndRevoke(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	_, err := c.ask(c.dev, model.AccessWrite, 10)
	c.want(err, errOutsidePolicy) // a read policy
	p := c.policy
	p.Name, p.Access = "write", model.AccessWrite
	c.policyID = c.newPolicy(p)
	_, err = c.ask(c.dev, model.AccessWrite, 31)
	c.want(err, errOutsidePolicy) // too long
	_, err = c.ask(c.lead, model.AccessWrite, 10)
	c.want(err, errPolicyNotForYou)

	id, err := c.ask(c.dev, model.AccessWrite, 30)
	c.want(err, nil)
	cred := c.take(id)
	db := c.login(cred)
	if _, err := db.Collection("coupons").InsertOne(ctx, bson.D{}); err != nil {
		t.Fatalf("write to the approved collection: %v", err)
	}
	if err := db.Collection("coupons").Drop(ctx); err == nil {
		t.Fatal("a write user can drop the collection")
	}
	c.want(c.RevokeAccess(ctx, c.lead, id), errRequestChanged) // an approver is not a manager
	c.want(c.RevokeAccess(ctx, c.admin, id), nil)
	c.wantGone(cred)
	c.wantStatus(id, model.StatusRevoked)
}

func TestApprovalRules(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	id := c.mustAsk(c.dev)
	c.want(c.approve(c.dba, id, ""), errNotApprover) // not their turn yet
	c.want(c.approve(c.dev, id, ""), errNotApprover)
	c.want(c.approve(c.partner, id, ""), errNotFound)  // another IdP does not even see it
	c.want(c.approve(c.admin, id, ""), errNotApprover) // being admin is no approval right
	_, err := c.TakeAccess(ctx, c.dev, id)
	c.want(err, errRequestChanged) // not approved
	c.want(c.approve(c.both, id, ""), nil)
	c.want(c.approve(c.both, id, ""), errApprovedBefore) // one person, one step
	_, err = c.TakeAccess(ctx, c.dev, id)
	c.want(err, errRequestChanged) // half approved
	c.want(c.RejectRequest(ctx, c.dba, id, RejectInput{Reason: "no"}), nil)
	c.want(c.approve(c.dba, id, ""), errRequestChanged)
	c.wantStatus(id, model.StatusRejected)
	c.want(c.approve(c.both, c.mustAsk(c.both), ""), errOwnRequest)

	// The same email in another allowed IdP is the same person.
	_, err = c.UpdateCluster(ctx, c.admin, "prod", SaveClusterInput{Name: "Prod", AllowedIDPs: []string{"acme", "partner"}})
	c.want(err, nil)
	p := c.policy
	p.Name, p.Steps = "partner approves", []model.PolicyStep{{Approvers: []string{"partner/leads"}}}
	c.policyID = c.newPolicy(p)
	c.want(c.approve(c.partner, c.mustAsk(c.dev), ""), errOwnRequest)

	// Only the requester takes the access, and only within 24 hours.
	id = c.mustAsk(c.both)
	c.want(c.approve(c.partner, id, ""), nil)
	_, err = c.TakeAccess(ctx, c.partner, id)
	c.want(err, errForbidden)
	c.clock = c.clock.Add(25 * time.Hour)
	_, err = c.TakeAccess(ctx, c.both, id)
	c.want(err, errTakenTooLate)
}

// TestApproveAtTheSameMoment: two leads press "Approve" together. Only one
// approval may count, or one step would be skipped.
func TestApproveAtTheSameMoment(t *testing.T) {
	c := newCompany(t)
	id := c.mustAsk(c.dev)
	errs := make(chan error, 2)
	for _, u := range []model.User{c.lead, c.newUser("acme", "lead2@x.com", "leads")} {
		go func() { errs <- c.approve(u, id, "") }()
	}
	if a, b := <-errs, <-errs; (a == nil) == (b == nil) {
		t.Fatalf("errors = %v and %v, want exactly one approval", a, b)
	}
	req, err := c.GetRequest(t.Context(), c.admin, id)
	if err != nil || len(req.Approvals) != 1 || req.Status != model.StatusPending {
		t.Fatalf("request = %+v, %v; want one approval", req, err)
	}
}

func TestRequireCode(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	p := c.policy
	p.Name, p.Steps = "code", []model.PolicyStep{{Approvers: []string{"acme/leads"}, RequireCode: true}}
	c.policyID = c.newPolicy(p)
	id := c.mustAsk(c.dev)
	c.want(c.approve(c.lead, id, "123456"), errNoAuthenticator)

	old := c.lead
	old.LoggedInAt = c.clock.Add(-11 * time.Minute)
	_, err := c.StartAuthenticator(ctx, old, CodeInput{})
	c.want(err, errLoginAgain)
	app, err := c.StartAuthenticator(ctx, c.lead, CodeInput{})
	c.want(err, nil)
	key, err := base32NoPad.DecodeString(app.Secret)
	c.want(err, nil)
	code := func(offset int64) string { return codeAt(key, c.clock.Unix()/codePeriod+offset) }
	c.want(c.approve(c.lead, id, code(0)), errNoAuthenticator) // not confirmed yet
	c.want(c.ConfirmAuthenticator(ctx, c.lead, CodeInput{Code: code(5)}), errCodeWrong)
	c.want(c.ConfirmAuthenticator(ctx, c.lead, CodeInput{Code: code(0)}), nil)

	c.want(c.approve(c.lead, id, ""), errCodeRequired)
	_, err = c.StartAuthenticator(ctx, c.lead, CodeInput{})
	c.want(err, errCodeRequired)                         // a new phone needs a code from the old one
	c.want(c.approve(c.lead, id, code(0)), errCodeWrong) // already used to connect
	for range 3 {
		c.want(c.approve(c.lead, id, code(7)), errCodeWrong)
	}
	c.want(c.approve(c.lead, id, code(7)), errCodeLocked) // the 5th wrong one
	c.clock = c.clock.Add(time.Minute)
	c.want(c.approve(c.lead, id, code(0)), errCodeLocked) // a right code does not help now
	c.wantStatus(id, model.StatusPending)
	c.clock = c.clock.Add(codeLockTime)
	c.want(c.approve(c.lead, id, code(0)), nil)
	req, err := c.GetRequest(ctx, c.admin, id)
	if err != nil || req.Status != model.StatusApproved || !req.Approvals[0].CodeChecked {
		t.Fatalf("request = %+v, %v; want approved with a code", req, err)
	}

	c.want(c.ResetAuthenticator(ctx, c.dev, c.lead.ID.Hex()), errForbidden)
	c.want(c.ResetAuthenticator(ctx, c.admin, c.lead.ID.Hex()), nil)
	list, err := c.ListNotifications(ctx, c.lead)
	if err != nil || len(list) < 1 || !strings.Contains(list[0].Text, "removed your authenticator") || !list[0].RequestID.IsZero() {
		t.Fatalf("notifications after a reset = %+v, %v", list, err)
	}
	c.want(c.approve(c.lead, c.mustAsk(c.dev), code(1)), errNoAuthenticator)
}

// A whole flow in debug mode writes no password, key, code or connection string.
func TestDebugLogHoldsNoSecrets(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	var logs bytes.Buffer
	c.log = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	p := c.policy
	p.Name, p.Steps = "code", []model.PolicyStep{{Approvers: []string{"acme/leads"}, RequireCode: true}}
	c.policyID = c.newPolicy(p)
	app, err := c.StartAuthenticator(ctx, c.lead, CodeInput{})
	c.want(err, nil)
	key, err := base32NoPad.DecodeString(app.Secret)
	c.want(err, nil)
	first, second := codeAt(key, c.clock.Unix()/codePeriod), codeAt(key, c.clock.Unix()/codePeriod+1)
	c.want(c.ConfirmAuthenticator(ctx, c.lead, CodeInput{Code: first}), nil)
	id := c.mustAsk(c.dev)
	c.want(c.approve(c.lead, id, second), nil)
	cred, err := c.TakeAccess(ctx, c.dev, id)
	c.want(err, nil)
	c.want(c.RevokeAccess(ctx, c.dev, id), nil)

	uri, err := url.Parse(os.Getenv("LEASEGATE_TEST_URI"))
	c.want(err, nil)
	adminPassword, _ := uri.User.Password()
	for name, value := range map[string]string{
		"password": cred.Password, "connection string": cred.URI, "authenticator key": app.Secret,
		"first code": `"` + first + `"`, "second code": `"` + second + `"`,
		"admin login": uri.User.Username() + ":" + adminPassword + "@",
	} {
		if strings.Contains(logs.String(), value) {
			t.Errorf("the debug log holds the %s", name)
		}
	}
	for _, want := range []string{`"action":"grant_created"`, `"msg":"outgoing call","to":"cluster"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the debug log has no %s", want)
		}
	}
}

// Managers see which approvers cannot approve a code step yet.
func TestApproversWithoutApp(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	p := c.policy
	p.Steps = []model.PolicyStep{{Approvers: []string{"acme/leads"}, RequireCode: true}, {Approvers: []string{"acme/dba"}}}
	c.want(c.SavePolicy(ctx, c.admin, c.policyID, p), nil)
	_, err := c.db.Collection(model.AuthenticatorCollection).InsertOne(ctx,
		model.Authenticator{UserID: c.lead.ID, Secret: []byte("sealed")})
	c.want(err, nil)

	list, err := c.ListPolicies(ctx, c.admin)
	c.want(err, nil)
	if got := list[0].WithoutApp; !slices.Equal(got, []string{"both@x.com"}) {
		t.Fatalf("WithoutApp = %q", got)
	}
	mine, err := c.ListAccess(ctx, c.dev) // not for requesters
	c.want(err, nil)
	if mine[0].WithoutApp != nil {
		t.Fatalf("ListAccess() shows %q", mine[0].WithoutApp)
	}
}

// TestLostRights ends active access in every way a person can lose the right.
func TestLostRights(t *testing.T) {
	tests := []struct {
		name string
		lose func(ctx context.Context, c *company) error
	}{
		{"left the group", func(ctx context.Context, c *company) error { return c.setGroups(ctx, c.dev, nil) }},
		{"policy deleted", func(ctx context.Context, c *company) error { return c.DeletePolicy(ctx, c.admin, c.policyID) }},
		{"policy has less time", func(ctx context.Context, c *company) error {
			p := c.policy
			p.MaxMinutes = 5
			return c.SavePolicy(ctx, c.admin, c.policyID, p)
		}},
		{"IdP not allowed", func(ctx context.Context, c *company) error {
			_, err := c.UpdateCluster(ctx, c.admin, "prod", SaveClusterInput{Name: "Prod", AllowedIDPs: []string{"partner"}})
			return err
		}},
		{"IdP turned off", func(ctx context.Context, c *company) error {
			c.admin.IDPID = "partner"                  // an admin cannot turn off their own IdP
			c.want(c.setOwner(ctx, c.partner.ID), nil) // nor the owner's
			return c.SetIDPEnabled(ctx, c.admin, "acme", SetIDPEnabledInput{Enabled: new(false)})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newCompany(t)
			ctx := t.Context()
			approved := c.mustAsk(c.dev)
			c.want(c.approve(c.lead, approved, ""), nil)
			c.want(c.approve(c.dba, approved, ""), nil)
			active := c.mustAsk(c.dev)
			cred := c.take(active)
			c.want(c.endLostRights(ctx), nil)
			c.wantStatus(active, model.StatusActive) // nothing lost yet

			c.want(tt.lose(ctx, c), nil)
			c.want(c.endLostRights(ctx), nil)
			c.want(c.removeExpired(ctx, bson.D{}), nil)
			c.wantGone(cred)
			c.wantStatus(active, model.StatusRevoked)
			if _, err := c.TakeAccess(ctx, c.dev, approved); err == nil {
				t.Fatal("an approved request gives access after the right was lost")
			}
		})
	}
}

// TestCleanupOnStart: the access ended while the server was down.
func TestCleanupOnStart(t *testing.T) {
	c := newCompany(t)
	id := c.mustAsk(c.dev)
	cred := c.take(id)
	c.clock = c.clock.Add(time.Hour)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { c.RunJobs(ctx); close(done) }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		req, err := c.GetRequest(t.Context(), c.admin, id)
		c.want(err, nil)
		if req.Status == model.StatusExpired {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("status is still %s", req.Status)
		}
	}
	stop()
	<-done
	c.wantGone(cred)
}

func TestClusterManagers(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	uri := os.Getenv("LEASEGATE_TEST_URI")
	if list, err := c.ListClusters(ctx, c.admin); err != nil || len(list) != 1 || list[0].Managers == nil {
		t.Fatalf("ListClusters(admin) = %+v, %v; no managers must be [], not null", list, err)
	}
	prod := SaveClusterInput{Name: "Prod", AllowedIDPs: []string{"acme"}, Managers: []string{"acme/dba"}}
	_, err := c.UpdateCluster(ctx, c.admin, "prod", prod)
	c.want(err, nil)
	_, err = c.AddCluster(ctx, c.admin, AddClusterInput{ID: "other",
		SaveClusterInput: SaveClusterInput{Name: "Other", URI: uri, AllowedIDPs: []string{"acme"}, KeepPassword: true}})
	c.want(err, nil)

	// A manager of prod writes its policies, and nothing else.
	p := c.policy
	p.Name = "by manager"
	c.want(c.SavePolicy(ctx, c.dba, "", p), nil)
	p.ClusterID = "other"
	c.want(c.SavePolicy(ctx, c.dba, "", p), errForbidden)
	_, err = c.UpdateCluster(ctx, c.dba, "prod", prod)
	c.want(err, errForbidden)
	c.want(c.SavePolicy(ctx, c.dev, c.policyID, c.policy), errForbidden)
	if list, err := c.ListClusters(ctx, c.dba); err != nil || len(list) != 1 || list[0].ID != "prod" {
		t.Fatalf("ListClusters(manager) = %+v, %v; want only prod", list, err)
	}
	if list, err := c.ListAccess(ctx, c.partner); err != nil || len(list) != 0 {
		t.Fatalf("ListAccess(other IdP) = %+v, %v; want nothing", list, err)
	}
	_, err = c.ListAudit(ctx, c.dev, "")
	c.want(err, errForbidden)
	events, err := c.ListAudit(ctx, c.dba, "")
	if err != nil || len(events) == 0 || slices.ContainsFunc(events, func(e model.AuditEvent) bool { return e.ClusterID != "prod" }) {
		t.Fatalf("ListAudit(manager) = %+v, %v; want only events of prod", events, err)
	}
	p = c.policy
	p.Steps = []model.PolicyStep{{Approvers: []string{"partner/leads"}}}
	c.want(c.SavePolicy(ctx, c.admin, "", p), errUnknownGroup) // that IdP is not allowed there
}

// TestChangeServers: while a temporary user exists, the cluster must keep its
// servers, or nobody could remove that user.
func TestChangeServers(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	uri := os.Getenv("LEASEGATE_TEST_URI")
	db := c.login(c.take(c.mustAsk(c.dev)))
	in := SaveClusterInput{Name: "Prod", AllowedIDPs: []string{"acme"}, KeepPassword: true, URI: strings.Replace(uri, "root:root@", "root:nope@", 1)}
	res, err := c.UpdateCluster(ctx, c.admin, "prod", in)
	if err != nil || res.Saved || res.Steps[0].Error == "" || strings.Contains(res.Steps[0].Error, "nope") {
		t.Fatalf("UpdateCluster(wrong password) = %+v, %v; want a failed step without the password", res, err)
	}
	in.URI = strings.Replace(uri, "localhost", "127.0.0.1", 1)
	_, err = c.UpdateCluster(ctx, c.admin, "prod", in)
	c.want(err, errClusterInUse)
	in.URI = uri
	_, err = c.UpdateCluster(ctx, c.admin, "prod", in)
	c.want(err, nil)
	c.want(c.read(db, "coupons"), nil)
}

func TestLocalGroupAndNotification(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	in := SaveGroupInput{Members: []string{c.admin.ID.Hex(), c.partner.ID.Hex()}}
	c.want(c.SaveLocalGroup(ctx, c.lead, "champions", in), errForbidden)
	c.want(c.SaveLocalGroup(ctx, c.admin, "a/b", in), errGroupName)
	c.want(c.SaveLocalGroup(ctx, c.admin, "champions", in), nil)
	p := c.policy
	p.Name, p.Steps = "local", []model.PolicyStep{{Approvers: []string{"local/champions"}}}
	c.policyID = c.newPolicy(p)
	id := c.mustAsk(c.dev)
	if list, err := c.ListNotifications(ctx, c.admin); err != nil || len(list) != 1 || list[0].RequestID.Hex() != id {
		t.Fatalf("notifications of the approver = %+v, %v", list, err)
	}
	c.want(c.approve(c.partner, id, ""), errNotFound) // in the group, but their IdP is not allowed
	c.want(c.approve(c.admin, id, ""), nil)
	if list, err := c.ListRequests(ctx, c.dev, ViewMine); err != nil || len(list) != 1 || !list[0].CanTake {
		t.Fatalf("ListRequests(mine) = %+v, %v", list, err)
	}
}

// A user that cannot be removed is written to the audit log once, not at every
// retry, and is removed when the cluster is back.
func TestRevokeFailureIsAudited(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	id := c.mustAsk(c.dev)
	cred := c.take(id)
	clusters := c.db.Collection(model.ClusterCollection)
	cluster, err := findOne[model.Cluster](ctx, clusters, "prod")
	c.want(err, nil)
	_, err = clusters.DeleteOne(ctx, bson.D{{Key: "_id", Value: "prod"}})
	c.want(err, nil)
	var logs bytes.Buffer
	c.log = slog.New(slog.NewJSONHandler(&logs, nil))
	// A warning at first; an error once the user is a minute past its time.
	for _, step := range []struct {
		wait  time.Duration
		level string
	}{{10 * time.Minute, "WARN"}, {2 * time.Minute, "ERROR"}} {
		c.clock = c.clock.Add(step.wait)
		logs.Reset()
		if c.removeExpired(ctx, bson.D{}) == nil {
			t.Fatal("removeExpired() worked without the cluster")
		}
		if want := `"level":"` + step.level + `","msg":"temporary user not removed`; !strings.Contains(logs.String(), want) {
			t.Fatalf("log = %s, want %s", logs.String(), want)
		}
	}
	failed := func() int64 {
		n, err := c.db.Collection(model.AuditEventCollection).CountDocuments(ctx, bson.D{{Key: "action", Value: model.ActionRevokeFailed}})
		c.want(err, nil)
		return n
	}
	if n := failed(); n != 1 {
		t.Fatalf("%d revoke_failed events, want 1", n)
	}
	_, err = clusters.InsertOne(ctx, cluster)
	c.want(err, nil)
	c.want(c.removeExpired(ctx, bson.D{}), nil)
	c.wantStatus(id, model.StatusExpired)
	c.wantGone(cred)
}

func TestCreateRequestIdempotency(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	in := CreateRequestInput{
		PolicyID:       c.policyID,
		Resources:      []string{c.data.Name() + ".coupons"},
		Access:         model.AccessRead,
		Minutes:        15,
		Reason:         "ticket 42",
		IdempotencyKey: "key-1",
	}

	first, err := c.CreateRequest(ctx, c.dev, in)
	c.want(err, nil)
	again, err := c.CreateRequest(ctx, c.dev, in)
	c.want(err, nil)
	if again.ID != first.ID {
		t.Fatalf("duplicate CreateRequest ID = %s, want %s", again.ID, first.ID)
	}

	other := in
	other.Reason = "ticket 99"
	_, err = c.CreateRequest(ctx, c.dev, other)
	c.want(err, errIdempotencyConflict)

	// Another user may reuse the same key for their own request.
	otherUser, err := c.CreateRequest(ctx, c.both, in)
	c.want(err, nil)
	if otherUser.ID == first.ID {
		t.Fatal("other user got the same request ID")
	}

	// Concurrent identical calls create one request.
	in.IdempotencyKey = "concurrent-key"
	const workers = 5
	start := make(chan struct{})
	type result struct {
		id  string
		err error
	}
	results := make(chan result, workers)
	for range workers {
		go func() {
			<-start
			req, err := c.CreateRequest(ctx, c.dev, in)
			results <- result{id: req.ID, err: err}
		}()
	}
	close(start)
	var gotID string
	for range workers {
		r := <-results
		c.want(r.err, nil)
		if gotID == "" {
			gotID = r.id
		} else if r.id != gotID {
			t.Fatalf("concurrent CreateRequest ID = %s, want %s", r.id, gotID)
		}
	}
	n, err := c.db.Collection(model.RequestCollection).CountDocuments(ctx,
		bson.D{{Key: "requester.id", Value: c.dev.ID}, {Key: "idempotency_key", Value: "concurrent-key"}})
	c.want(err, nil)
	if n != 1 {
		t.Fatalf("requests with concurrent-key = %d, want 1", n)
	}
}

func TestUniquePolicyNamePerCluster(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()

	dup := c.policy
	c.want(c.SavePolicy(ctx, c.admin, "", dup), errPolicyExists)

	// Adding a second policy on the same cluster works, renaming to an existing name fails.
	second := c.policy
	second.Name = "second"
	c.want(c.SavePolicy(ctx, c.admin, "", second), nil)
	policies, err := c.ListPolicies(ctx, c.admin)
	c.want(err, nil)
	var secondID string
	for _, p := range policies {
		if p.Name == "second" {
			secondID = p.ID
		}
	}
	second.Name = c.policy.Name
	c.want(c.SavePolicy(ctx, c.admin, secondID, second), errPolicyExists)
	second.Name = "second"
	c.want(c.SavePolicy(ctx, c.admin, secondID, second), nil)

	// Same policy name on another cluster is allowed.
	res, err := c.AddCluster(ctx, c.admin, AddClusterInput{
		ID: "other",
		SaveClusterInput: SaveClusterInput{
			Name: "Other", URI: os.Getenv("LEASEGATE_TEST_URI"), AllowedIDPs: []string{"acme"}, KeepPassword: true,
		},
	})
	if err != nil || !res.Saved {
		t.Fatalf("AddCluster() = %+v, %v", res, err)
	}
	otherClusterPolicy := c.policy
	otherClusterPolicy.ClusterID = "other"
	c.want(c.SavePolicy(ctx, c.admin, "", otherClusterPolicy), nil)
}

func TestTakeAccessAtTheSameMomentAndNewPassword(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	id, err := c.ask(c.dev, model.AccessRead, 30)
	c.want(err, nil)
	c.want(c.approve(c.lead, id, ""), nil)
	c.want(c.approve(c.dba, id, ""), nil)

	// Two TakeAccess calls at the same moment produce exactly one grant.
	start := make(chan struct{})
	type takeRes struct {
		cred Credentials
		err  error
	}
	ch := make(chan takeRes, 2)
	for range 2 {
		go func() {
			<-start
			cred, err := c.TakeAccess(ctx, c.dev, id)
			ch <- takeRes{cred, err}
		}()
	}
	close(start)
	r1, r2 := <-ch, <-ch
	if (r1.err == nil) == (r2.err == nil) {
		t.Fatalf("concurrent TakeAccess errors = %v and %v, want exactly one success", r1.err, r2.err)
	}
	first := r1.cred
	if r1.err != nil {
		first = r2.cred
		c.want(r1.err, errRequestChanged)
	} else {
		c.want(r2.err, errRequestChanged)
	}

	reqID, err := bson.ObjectIDFromHex(id)
	c.want(err, nil)
	openGrants := func() []model.Grant {
		grants, err := find[model.Grant](ctx, c.db.Collection(model.GrantCollection),
			bson.D{{Key: "request_id", Value: reqID}, {Key: "removed_at", Value: nil}})
		c.want(err, nil)
		return grants
	}
	if grants := openGrants(); len(grants) != 1 {
		t.Fatalf("open grants after TakeAccess = %d, want 1", len(grants))
	}

	// Non-requester cannot replace password.
	_, err = c.NewPassword(ctx, c.lead, id)
	c.want(err, errForbidden)

	// NewPassword removes old temporary user and keeps the same expiry.
	c.clock = c.clock.Add(10 * time.Minute)
	second, err := c.NewPassword(ctx, c.dev, id)
	c.want(err, nil)
	if !second.ExpiresAt.Equal(first.ExpiresAt.Truncate(time.Millisecond)) {
		t.Fatalf("NewPassword ExpiresAt = %v, want %v", second.ExpiresAt, first.ExpiresAt.Truncate(time.Millisecond))
	}
	if second.Username == first.Username {
		t.Fatal("NewPassword returned the same username")
	}
	c.wantGone(first)
	c.want(c.read(c.login(second), "coupons"), nil)

	// Concurrent NewPassword calls leave at most one open grant and one active user.
	startRotate := make(chan struct{})
	rotCh := make(chan takeRes, 2)
	for range 2 {
		go func() {
			<-startRotate
			cred, err := c.NewPassword(ctx, c.dev, id)
			rotCh <- takeRes{cred, err}
		}()
	}
	close(startRotate)
	rr1, rr2 := <-rotCh, <-rotCh
	c.want(c.removeExpired(ctx, bson.D{}), nil)
	grants := openGrants()
	if len(grants) != 1 {
		t.Fatalf("open grants after concurrent NewPassword = %d, want 1", len(grants))
	}
	c.wantGone(second)
	var winner Credentials
	for _, r := range []takeRes{rr1, rr2} {
		if r.err == nil && r.cred.Username == grants[0].Username {
			winner = r.cred
		} else if r.err == nil {
			c.wantGone(r.cred)
		} else if !errors.Is(r.err, errRequestChanged) {
			t.Fatalf("unexpected concurrent NewPassword error: %v", r.err)
		}
	}
	if winner.Username == "" {
		t.Fatal("no concurrent NewPassword call produced the surviving grant")
	}
	c.want(c.read(c.login(winner), "coupons"), nil)

	// After revoke, NewPassword is refused.
	c.want(c.RevokeAccess(ctx, c.admin, id), nil)
	c.wantGone(winner)
	_, err = c.NewPassword(ctx, c.dev, id)
	c.want(err, errRequestChanged)
}

// A new password that fails must not leave a request that stays active forever.
func TestFailedNewPasswordStillEnds(t *testing.T) {
	for _, want := range []string{model.StatusExpired, model.StatusRevoked} {
		t.Run(want, func(t *testing.T) { failedNewPassword(t, want) })
	}
}

func failedNewPassword(t *testing.T, want string) {
	c := newCompany(t)
	ctx := t.Context()
	id := c.mustAsk(c.dev)
	c.take(id)
	// The database refuses a role on this name, so the new user fails.
	bad := bson.A{"a\x00b.c"}
	for _, collection := range []string{model.PolicyCollection, model.RequestCollection} {
		_, err := c.db.Collection(collection).UpdateMany(ctx, bson.D{}, bson.D{{Key: "$set", Value: bson.D{{Key: "resources", Value: bad}}}})
		c.want(err, nil)
	}
	_, err := c.NewPassword(ctx, c.dev, id)
	c.want(err, errTakeFailed)
	if want == model.StatusRevoked {
		c.want(c.RevokeAccess(ctx, c.admin, id), nil)
	}
	c.clock = c.clock.Add(10 * time.Minute)
	c.want(c.removeExpired(ctx, bson.D{}), nil)
	c.wantStatus(id, want)
}
