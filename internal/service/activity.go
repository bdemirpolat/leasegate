package service

import (
	"context"
	"fmt"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

const (
	activityHours = 24
	// More would not fit on a screen.
	activityAccess    = 200
	activityDecisions = 30
)

// Activity is what happened in the last 24 hours.
type Activity struct {
	// Access says who had access to what: a temporary user existed, or queries
	// could run. Truncated: there is more than shown.
	Access    []ActivityAccess   `json:"access"`
	Truncated bool               `json:"truncated"`
	Hours     []ActivityHour     `json:"hours"` // oldest first
	Approved  int                `json:"approved"`
	Rejected  int                `json:"rejected"`
	Decisions []ActivityDecision `json:"decisions"` // newest first
}

// ActivityAccess is one person or agent and one resource of a database.
type ActivityAccess struct {
	Who         model.Person `json:"who"`
	ClusterName string       `json:"cluster_name"`
	Resource    string       `json:"resource"` // "db.collection" or "db.*"
	Write       bool         `json:"write"`
	Requests    int          `json:"requests"`
	Queries     int          `json:"queries"` // run by leasegate
	clusterID   string
}

// ActivityHour counts one hour.
type ActivityHour struct {
	Start    time.Time `json:"start"`
	Requests int       `json:"requests"` // asked
	Queries  int       `json:"queries"`  // run
}

// ActivityDecision is one approval or rejection.
type ActivityDecision struct {
	ID          string       `json:"id"`
	Time        time.Time    `json:"time"`
	By          string       `json:"by"` // names the agent, when one decided
	Rejected    bool         `json:"rejected"`
	RequestID   string       `json:"request_id"`
	Requester   model.Person `json:"requester"`
	ClusterName string       `json:"cluster_name"`
	Resources   []string     `json:"resources"`
	Access      string       `json:"access"`
}

// Activity returns the last 24 hours, to the same people as the history.
func (s *Service) Activity(ctx context.Context, actor model.User) (Activity, error) {
	v, _, inScope, err := s.historyFilter(ctx, actor, "")
	if err != nil {
		return Activity{}, err
	}
	start := s.now().Add(-activityHours * time.Hour)
	out := Activity{Hours: make([]ActivityHour, activityHours)}
	for i := range out.Hours {
		out.Hours[i].Start = start.Add(time.Duration(i) * time.Hour)
	}
	// since matches documents of the actor whose field is in the window.
	since := func(field string, more ...bson.E) bson.D {
		match := append(bson.D{{Key: field, Value: bson.D{{Key: "$gte", Value: start}}}}, inScope...)
		return append(match, more...)
	}
	if err := s.activityAccess(ctx, v, since("expires_at"), &out); err != nil {
		return Activity{}, err
	}
	ran := since("time", bson.E{Key: "status", Value: bson.D{{Key: "$in", Value: bson.A{model.QueryDone, model.QueryFailed, model.QueryRunning}}}})
	if err := s.activityQueries(ctx, ran, &out); err != nil {
		return Activity{}, err
	}
	err = s.perHour(ctx, model.QueryCollection, ran, "$time", start, func(h, n int) { out.Hours[h].Queries += n })
	if err != nil {
		return Activity{}, err
	}
	err = s.perHour(ctx, model.RequestCollection, since("created_at"), "$created_at", start, func(h, n int) { out.Hours[h].Requests += n })
	if err != nil {
		return Activity{}, err
	}
	return out, s.activityDecisions(ctx, v, since, &out)
}

// activityAccess fills out.Access. Every access has a grant, also one for
// queries only.
func (s *Service) activityAccess(ctx context.Context, v viewer, open bson.D, out *Activity) error {
	rows, err := aggregate[struct {
		ID struct {
			ClusterID string `bson:"cluster"`
			Resource  string `bson:"resource"`
		} `bson:"_id"`
		Who      model.Person `bson:"who"`
		Write    bool         `bson:"write"`
		Requests int          `bson:"requests"`
	}](ctx, s.db.Collection(model.GrantCollection), mongo.Pipeline{
		{{Key: "$match", Value: open}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$request_id"}}}},
		{{Key: "$lookup", Value: bson.D{{Key: "from", Value: model.RequestCollection},
			{Key: "localField", Value: "_id"}, {Key: "foreignField", Value: "_id"}, {Key: "as", Value: "r"}}}},
		{{Key: "$unwind", Value: "$r"}},
		{{Key: "$unwind", Value: "$r.resources"}},
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: bson.D{{Key: "user", Value: "$r.requester.id"}, {Key: "agent", Value: "$r.requester.agent_id"},
				{Key: "cluster", Value: "$r.cluster_id"}, {Key: "resource", Value: "$r.resources"}}},
			{Key: "who", Value: bson.D{{Key: "$first", Value: "$r.requester"}}},
			{Key: "write", Value: bson.D{{Key: "$max", Value: bson.D{{Key: "$eq", Value: bson.A{"$r.access", model.AccessWrite}}}}}},
			{Key: "requests", Value: bson.D{{Key: "$sum", Value: 1}}},
		}}},
		{{Key: "$sort", Value: bson.D{{Key: "requests", Value: -1}, {Key: "_id", Value: 1}}}},
		{{Key: "$limit", Value: activityAccess + 1}},
	})
	if err != nil {
		return err
	}
	out.Truncated = len(rows) > activityAccess
	out.Access = []ActivityAccess{}
	for _, r := range rows[:min(len(rows), activityAccess)] {
		out.Access = append(out.Access, ActivityAccess{Who: r.Who, ClusterName: v.clusters[r.ID.ClusterID].Name,
			Resource: r.ID.Resource, Write: r.Write, Requests: r.Requests, clusterID: r.ID.ClusterID})
	}
	return nil
}

// activityQueries adds the queries that ran to the access they used.
func (s *Service) activityQueries(ctx context.Context, ran bson.D, out *Activity) error {
	rows, err := aggregate[struct {
		ID struct {
			RequestID  bson.ObjectID `bson:"request"`
			Database   string        `bson:"database"`
			Collection string        `bson:"collection"`
		} `bson:"_id"`
		N int `bson:"n"`
	}](ctx, s.db.Collection(model.QueryCollection), mongo.Pipeline{
		{{Key: "$match", Value: ran}},
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: bson.D{{Key: "request", Value: "$request_id"}, {Key: "database", Value: "$database"}, {Key: "collection", Value: "$collection"}}},
			{Key: "n", Value: bson.D{{Key: "$sum", Value: 1}}},
		}}},
	})
	if err != nil {
		return err
	}
	ids := make([]bson.ObjectID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID.RequestID
	}
	requests, err := s.requestsByID(ctx, ids)
	if err != nil {
		return err
	}
	for _, r := range rows {
		req := requests[r.ID.RequestID]
		i := slices.IndexFunc(out.Access, func(a ActivityAccess) bool {
			return a.Who.ID == req.Requester.ID && a.Who.AgentID == req.Requester.AgentID && a.clusterID == req.ClusterID &&
				model.Covers([]string{a.Resource}, r.ID.Database+"."+r.ID.Collection)
		})
		if i >= 0 {
			out.Access[i].Queries += r.N
		}
	}
	return nil
}

// perHour counts the matched documents in each hour after start.
func (s *Service) perHour(ctx context.Context, collection string, match bson.D, field string, start time.Time, add func(hour, n int)) error {
	rows, err := aggregate[struct {
		Hour int64 `bson:"_id"`
		N    int   `bson:"n"`
	}](ctx, s.db.Collection(collection), mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: bson.D{{Key: "$toLong", Value: bson.D{{Key: "$floor", Value: bson.D{{Key: "$divide", Value: bson.A{
				bson.D{{Key: "$subtract", Value: bson.A{field, start}}}, time.Hour.Milliseconds()}}}}}}}},
			{Key: "n", Value: bson.D{{Key: "$sum", Value: 1}}},
		}}},
	})
	for _, r := range rows {
		add(int(max(0, min(r.Hour, activityHours-1))), r.N)
	}
	return err
}

// activityDecisions fills who approved and rejected what, from the audit log:
// only it says who rejected.
func (s *Service) activityDecisions(ctx context.Context, v viewer, since func(string, ...bson.E) bson.D, out *Activity) error {
	events := s.db.Collection(model.AuditEventCollection)
	decided := since("time", bson.E{Key: "action", Value: bson.D{{Key: "$in", Value: bson.A{
		model.ActionRequestApproved, model.ActionRequestRejected, model.ActionQueryApproved, model.ActionQueryRejected}}}})
	rejected := func(action string) bool {
		return action == model.ActionRequestRejected || action == model.ActionQueryRejected
	}
	counts, err := aggregate[struct {
		Action string `bson:"_id"`
		N      int    `bson:"n"`
	}](ctx, events, mongo.Pipeline{
		{{Key: "$match", Value: decided}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$action"}, {Key: "n", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	})
	if err != nil {
		return err
	}
	for _, c := range counts {
		if rejected(c.Action) {
			out.Rejected += c.N
		} else {
			out.Approved += c.N
		}
	}
	newest, err := find[model.AuditEvent](ctx, events, decided,
		options.Find().SetSort(bson.D{{Key: "time", Value: -1}}).SetLimit(activityDecisions))
	if err != nil {
		return err
	}
	ids := make([]bson.ObjectID, len(newest))
	for i, e := range newest {
		ids[i], _ = bson.ObjectIDFromHex(e.Target) // a request id, written by us
	}
	requests, err := s.requestsByID(ctx, ids)
	if err != nil {
		return err
	}
	out.Decisions = []ActivityDecision{}
	for i, e := range newest {
		r := requests[ids[i]]
		out.Decisions = append(out.Decisions, ActivityDecision{ID: e.ID.Hex(), Time: e.Time, By: e.ActorName,
			Rejected: rejected(e.Action), RequestID: e.Target, Requester: r.Requester,
			ClusterName: v.clusters[r.ClusterID].Name, Resources: r.Resources, Access: r.Access})
	}
	return nil
}

func aggregate[T any](ctx context.Context, c *mongo.Collection, pipeline mongo.Pipeline) ([]T, error) {
	cur, err := c.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, fmt.Errorf("add up %s: %w", c.Name(), err)
	}
	var docs []T
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("add up %s: %w", c.Name(), err)
	}
	return docs, nil
}
