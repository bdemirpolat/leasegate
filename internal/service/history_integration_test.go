//go:build integration

package service

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
)

func TestHistory(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	p := c.policy
	p.Name, p.Queries, p.Steps = "one query", true, []model.PolicyStep{{Approvers: []string{"acme/leads"}}}
	c.policyID = c.newPolicy(p)
	req, err := c.CreateRequest(ctx, c.dev, CreateRequestInput{PolicyID: c.policyID, Reason: "ticket 7",
		Query: &QueryArgs{Operation: "find", Database: c.data.Name(), Collection: "coupons", Filter: json.RawMessage(`{"name":{"$ne":"asked"}}`)}})
	c.want(err, nil)
	c.want(c.approve(c.lead, req.ID, ""), nil)
	c.want(c.runApproved(ctx), nil)

	// Queries of an older version get their cluster at the next start.
	queries := c.db.Collection(model.QueryCollection)
	_, err = queries.UpdateMany(ctx, bson.D{}, bson.D{{Key: "$unset", Value: bson.D{{Key: "cluster_id", Value: ""}}}})
	c.want(err, nil)
	c.want(c.addQueryClusters(ctx), nil)
	if n, err := queries.CountDocuments(ctx, bson.D{{Key: "cluster_id", Value: "prod"}}); err != nil || n != 1 {
		t.Fatalf("queries with a cluster = %d, %v", n, err)
	}

	// The last 24 hours.
	activity, err := c.Activity(ctx, c.admin)
	c.want(err, nil)
	last := activity.Hours[activityHours-1]
	if len(activity.Access) != 1 || activity.Access[0].Who.Email != "dev@x.com" || activity.Access[0].Queries != 1 ||
		activity.Access[0].ClusterName != "Prod" || activity.Access[0].Resource != c.data.Name()+".coupons" || activity.Access[0].Write ||
		activity.Approved != 1 || activity.Rejected != 0 || activity.Decisions[0].By != "lead@x.com (acme)" ||
		activity.Decisions[0].Requester.Email != "dev@x.com" || last.Queries != 1 || last.Requests != 1 {
		t.Fatalf("activity = %+v", activity)
	}
	_, err = c.Activity(ctx, c.dev)
	c.want(err, errForbidden)
	c.clock = c.clock.Add(25 * time.Hour) // a day later it is gone
	activity, err = c.Activity(ctx, c.admin)
	c.want(err, nil)
	if len(activity.Access) != 0 || activity.Approved != 0 || activity.Hours[activityHours-1].Queries != 0 {
		t.Fatalf("activity a day later = %+v", activity)
	}
	c.clock = c.clock.Add(-25 * time.Hour)

	// The server writes dates in the admin's time zone.
	c.want(c.SaveTimeZone(ctx, c.dev, SaveTimeZoneInput{TimeZone: "Europe/Istanbul"}), errForbidden)
	for _, bad := range []string{"Local", "Mars/Base"} {
		c.want(c.SaveTimeZone(ctx, c.admin, SaveTimeZoneInput{TimeZone: bad}), errTimeZone)
	}
	if zone := c.Zone().String(); zone != "UTC" {
		t.Fatalf("default time zone = %s", zone)
	}
	c.want(c.SaveTimeZone(ctx, c.admin, SaveTimeZoneInput{TimeZone: "Europe/Istanbul"}), nil)
	if settings, err := c.GetSystemSettings(ctx, c.admin); err != nil || settings.TimeZone != "Europe/Istanbul" {
		t.Fatalf("time zone = %q, %v", settings.TimeZone, err)
	}
	expires := grantDetails(model.Grant{Username: "u", ExpiresAt: time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)}, c.Zone())
	if expires != "u until 2026-01-01T12:00:00+03:00" {
		t.Fatalf("date in a text = %q", expires)
	}

	// Only the owner, until they choose others.
	outsider := c.newUser("partner", "auditor@x.com", "auditors")
	person := c.newUser("acme", "person@x.com")
	for _, u := range []model.User{c.dev, outsider, person} {
		_, err := c.HistoryQueries(ctx, u, "")
		c.want(err, errForbidden)
		_, err = c.HistoryRequests(ctx, u, "")
		c.want(err, errForbidden)
	}
	_, err = c.GetRequest(ctx, outsider, req.ID)
	c.want(err, errNotFound)

	chosen := SaveHistoryViewersInput{Groups: []string{"partner/auditors"}, Users: []string{person.ID.Hex()}}
	c.want(c.SaveHistoryViewers(ctx, person, chosen), errOwnerOnly)
	c.want(c.SaveHistoryViewers(ctx, c.admin, SaveHistoryViewersInput{Groups: []string{"acme/nobody"}}), errUnknownGroup)
	c.want(c.SaveHistoryViewers(ctx, c.admin, SaveHistoryViewersInput{Users: []string{"000000000000000000000000"}}), errNotFound)
	c.want(c.SaveHistoryViewers(ctx, c.admin, chosen), nil)

	for _, u := range []model.User{c.admin, outsider, person} {
		queries, err := c.HistoryQueries(ctx, u, "")
		c.want(err, nil)
		if len(queries) != 1 || queries[0].Requester.Email != "dev@x.com" || queries[0].Approvals[0].By.Email != "lead@x.com" ||
			!strings.Contains(queries[0].Text, "asked") || queries[0].Documents != 1 {
			t.Fatalf("history of %s = %+v", u.Email, queries)
		}
		// "coupons" is the value in the document the query returned.
		if out, err := json.Marshal(queries[0]); err != nil || strings.Contains(string(out), `"name":"coupons"`) {
			t.Fatalf("history holds the result: %s, %v", out, err)
		}
		next, err := c.HistoryQueries(ctx, u, queries[0].ID.Hex())
		c.want(err, nil)
		requests, err := c.HistoryRequests(ctx, u, "")
		c.want(err, nil)
		if len(next) != 0 || len(requests) != 1 || requests[0].CanApprove || requests[0].CanRevoke || requests[0].ResultUntil != nil {
			t.Fatalf("history of %s: next %+v, requests %+v", u.Email, next, requests)
		}
		_, err = c.GetRequest(ctx, u, req.ID)
		c.want(err, nil)
		_, err = c.GetResult(ctx, u, req.ID)
		c.want(err, errForbidden)
		if me, err := c.Profile(ctx, u); err != nil || !me.CanSeeHistory {
			t.Fatalf("Profile(%s) = %+v, %v", u.Email, me, err)
		}
	}
	// A chosen viewer gets nothing else.
	_, err = c.ListAudit(ctx, person, "")
	c.want(err, errForbidden)

	c.want(c.SaveHistoryViewers(ctx, c.admin, SaveHistoryViewersInput{}), nil)
	_, err = c.HistoryQueries(ctx, outsider, "")
	c.want(err, errForbidden)

	// A manager sees the history of their own databases only.
	hr := c.newUser("acme", "hr@x.com", "hr")
	_, err = c.UpdateCluster(ctx, c.admin, "prod", SaveClusterInput{Name: "Prod", AllowedIDPs: []string{"acme"}, Managers: []string{"acme/dba"}})
	c.want(err, nil)
	_, err = c.AddCluster(ctx, c.admin, AddClusterInput{ID: "other", SaveClusterInput: SaveClusterInput{
		Name: "Other", URI: os.Getenv("LEASEGATE_TEST_URI"), AllowedIDPs: []string{"acme"}, Managers: []string{"acme/hr"}, KeepPassword: true}})
	c.want(err, nil)
	for u, want := range map[*model.User]int{&c.dba: 1, &hr: 0} {
		queries, err := c.HistoryQueries(ctx, *u, "")
		c.want(err, nil)
		requests, err := c.HistoryRequests(ctx, *u, "")
		c.want(err, nil)
		if len(queries) != want || len(requests) != want {
			t.Fatalf("manager %s: %d queries, %d requests, want %d", u.Email, len(queries), len(requests), want)
		}
	}
}
