//go:build integration

package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/testidp"
)

// TestAgentOverHTTP is the whole way of an agent: a key from the web API, the
// tools over MCP, and a person who approves in the web app.
func TestAgentOverHTTP(t *testing.T) {
	app, svc, cfg := newTestServer(t)
	idp := testidp.New(t)
	token, err := svc.PrepareSetup(t.Context())
	if err != nil {
		t.Fatalf("PrepareSetup() error = %v", err)
	}
	admin, lead := newBrowser(t, app), newBrowser(t, app)
	admin.want(http.MethodPost, "/api/setup/verify", `{"token":"`+token+`"}`, 204, "")
	admin.want(http.MethodPut, "/api/setup/idp", addIDPBody("acme", idp), 204, "")
	signIn := func(b *browser, name string) (id string) {
		idp.NextLogin(map[string]any{"sub": name, "email": name + "@example.com", "email_verified": true, "name": name})
		if got := b.login("acme"); got != "/" {
			t.Fatalf("login of %s ended at %q", name, got)
		}
		return field(t, b, http.MethodGet, "/api/me", "", "id")
	}
	adminID, leadID := signIn(admin, "admin"), signIn(lead, "lead")
	admin.want(http.MethodPut, "/api/groups/local/devs", `{"members":["`+adminID+`"]}`, 204, "")
	admin.want(http.MethodPut, "/api/groups/local/leads", `{"members":["`+leadID+`"]}`, 204, "")

	data := cfg.DatabaseName + "_data"
	client, err := mongo.Connect(options.Client().ApplyURI(cfg.DatabaseURI))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = client.Database(data).Drop(context.Background()) // t.Context() is done in cleanup
		_ = client.Disconnect(context.Background())
	})
	if _, err := client.Database(data).Collection("coupons").InsertOne(t.Context(), bson.D{{Key: "code", Value: "SPRING"}}); err != nil {
		t.Fatal(err)
	}
	admin.want(http.MethodPost, "/api/clusters", `{"id":"prod","name":"Prod","uri":"`+os.Getenv("LEASEGATE_TEST_URI")+
		`","allowed_idps":["acme"],"managers":[],"keep_password":true,"allow_no_tls":true}`, 200, `"saved":true`)
	admin.want(http.MethodPost, "/api/policies", `{"cluster_id":"prod","name":"agents","requesters":["local/devs"],"resources":["`+data+
		`.coupons"],"access":"read","max_minutes":10,"steps":[{"approvers":["local/leads"],"require_code":false}],"agents":"query"}`, 204, "")

	// The admin's own agent gets only what agents get.
	var key struct{ Token string }
	status, _, body := admin.do(http.MethodPost, "/api/me/agents", `{"name":"helper"}`)
	if err := json.Unmarshal([]byte(body), &key); err != nil || status != 200 || key.Token == "" {
		t.Fatalf("new agent key = %d %s", status, body)
	}

	// The key opens nothing but MCP, and MCP takes nothing but a key.
	for _, c := range []struct{ method, path, auth string }{
		{http.MethodGet, "/api/me", "Bearer " + key.Token},
		{http.MethodGet, "/api/audit", "Bearer " + key.Token},
		{http.MethodPost, "/mcp", ""},
		{http.MethodPost, "/mcp", "Bearer wrong"},
	} {
		if status, _ := send(t, app, c.method, c.path, c.auth, `{}`); status != 401 {
			t.Fatalf("%s %s with %q = %d, want 401", c.method, c.path, c.auth, status)
		}
	}
	if status, _ := send(t, app, http.MethodPost, "/mcp", "Bearer "+key.Token, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); status != 202 {
		t.Fatalf("notification = %d, want 202", status)
	}
	rpc := func(method, params string) string {
		status, body := send(t, app, http.MethodPost, "/mcp", "Bearer "+key.Token,
			`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`)
		if status != 200 {
			t.Fatalf("%s = %d %s", method, status, body)
		}
		return body
	}
	// tool returns the text of a tool result.
	tool := func(name, args string, isError bool) string {
		var res struct {
			Result struct {
				Content []struct{ Text string }
				IsError bool `json:"isError"`
			}
		}
		body := rpc("tools/call", `{"name":"`+name+`","arguments":`+args+`}`)
		if err := json.Unmarshal([]byte(body), &res); err != nil || len(res.Result.Content) != 1 || res.Result.IsError != isError {
			t.Fatalf("%s(%s) = %s, want isError %t", name, args, body, isError)
		}
		return res.Result.Content[0].Text
	}
	if got := rpc("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}`); !strings.Contains(got, `"protocolVersion":"2025-06-18"`) {
		t.Fatalf("initialize = %s", got)
	}
	if got := rpc("tools/list", `{}`); strings.Count(got, `"inputSchema"`) != len(toolsFor(model.User{Agent: &model.Agent{}})) || strings.Contains(got, "approve_request") {
		t.Fatalf("tools/list = %s", got)
	}
	var access []struct{ ID string }
	if err := json.Unmarshal([]byte(tool("list_access", `{}`, false)), &access); err != nil || len(access) != 1 {
		t.Fatalf("list_access = %v, %v", access, err)
	}
	tool("request_access", `{"policy_id":"`+access[0].ID+`"}`, true) // missing arguments
	var req struct{ ID, Status string }
	if err := json.Unmarshal([]byte(tool("request_access", `{"policy_id":"`+access[0].ID+`","resources":["`+data+
		`.coupons"],"access":"read","minutes":5,"reason":"why is SPRING refused"}`, false)), &req); err != nil {
		t.Fatal(err)
	}
	query := `{"request_id":"` + req.ID + `","operation":"find","database":"` + data + `","collection":"coupons","filter":{"code":"SPRING"}}`
	if got := tool("run_query", query, true); !strings.HasPrefix(got, "access_not_open:") {
		t.Fatalf("run_query before approval = %s", got)
	}
	lead.want(http.MethodPost, "/api/requests/"+req.ID+"/approve", `{}`, 204, "")
	if got := tool("run_query", query, false); !strings.Contains(got, `"code":"SPRING"`) {
		t.Fatalf("run_query = %s", got)
	}
	lead.want(http.MethodGet, "/api/requests/"+req.ID+"/queries", "", 200, `"operation":"find"`)
	admin.want(http.MethodGet, "/api/requests/"+req.ID, "", 200, `"agent":"helper"`)
	if got := tool("get_request", `{"request_id":"`+req.ID+`"}`, false); !strings.Contains(got, `"status":"active"`) {
		t.Fatalf("get_request = %s", got)
	}
	tool("end_access", `{"request_id":"`+req.ID+`"}`, false)
	tool("run_query", query, true)

	// The approver's own agent approves, where the step allows agents.
	admin.want(http.MethodPost, "/api/policies", `{"cluster_id":"prod","name":"agents approve","requesters":["local/devs"],"resources":["`+data+
		`.coupons"],"access":"read","max_minutes":10,"steps":[{"approvers":["local/leads"],"require_code":false,"allow_agents":true}],"agents":"query"}`, 204, "")
	var approverKey struct{ Token string }
	status, _, body = lead.do(http.MethodPost, "/api/me/agents", `{"name":"reviewer","approves":true}`)
	if err := json.Unmarshal([]byte(body), &approverKey); err != nil || status != 200 {
		t.Fatalf("approver key = %d %s", status, body)
	}
	var policies []struct{ ID, Name string }
	if err := json.Unmarshal([]byte(tool("list_access", `{}`, false)), &policies); err != nil {
		t.Fatal(err)
	}
	policy := policies[slices.IndexFunc(policies, func(p struct{ ID, Name string }) bool { return p.Name == "agents approve" })]
	if err := json.Unmarshal([]byte(tool("request_access", `{"policy_id":"`+policy.ID+`","resources":["`+data+
		`.coupons"],"access":"read","minutes":5,"reason":"again"}`, false)), &req); err != nil {
		t.Fatal(err)
	}
	key.Token = approverKey.Token // from here on, rpc is the approver's agent
	if got := rpc("tools/list", `{}`); !strings.Contains(got, "approve_request") {
		t.Fatalf("tools/list of an approving key = %s", got)
	}
	if got := tool("list_approvals", `{}`, false); !strings.Contains(got, req.ID) {
		t.Fatalf("list_approvals = %s", got)
	}
	tool("approve_request", `{"request_id":"`+req.ID+`"}`, false)
	admin.want(http.MethodGet, "/api/requests/"+req.ID, "", 200, `"agent":"reviewer"`)
}

// field reads one string field of a JSON answer.
func field(t *testing.T, b *browser, method, path, body, name string) string {
	t.Helper()
	status, _, got := b.do(method, path, body)
	var res map[string]any
	if err := json.Unmarshal([]byte(got), &res); err != nil || status != 200 {
		t.Fatalf("%s %s = %d %s", method, path, status, got)
	}
	value, _ := res[name].(string)
	return value
}

// send is a request of a program, without cookies.
func send(t *testing.T, app, method, path, auth, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, app+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }() // fully read below
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(data)
}
