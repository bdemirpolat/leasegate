package service

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/target"
)

const (
	maxQueryText  = 16 << 10
	queryUserLife = time.Minute // longer than a query may run
	queryPage     = 100
)

// RunQueryInput are the arguments of the run_query tool.
type RunQueryInput struct {
	RequestID string `json:"request_id" validate:"required"`
	QueryArgs
}

// QueryArgs is one query on one collection.
type QueryArgs struct {
	Operation  string          `json:"operation" validate:"required,oneof=find aggregate count insertMany updateMany deleteMany"`
	Database   string          `json:"database" validate:"required,max=63"`
	Collection string          `json:"collection" validate:"required,max=200"`
	Filter     json.RawMessage `json:"filter,omitempty"`
	Projection json.RawMessage `json:"projection,omitempty"`
	Sort       json.RawMessage `json:"sort,omitempty"`
	Pipeline   json.RawMessage `json:"pipeline,omitempty"`
	Update     json.RawMessage `json:"update,omitempty"`
	Documents  json.RawMessage `json:"documents,omitempty"`
	Limit      int             `json:"limit,omitempty" validate:"min=0,max=100"`
}

// QueryResult is a saved query, with the documents of a read.
type QueryResult struct {
	model.Query
	Result *target.Result `json:"result,omitempty"`
}

func isWrite(operation string) bool {
	return operation == target.OpInsertMany || operation == target.OpUpdateMany || operation == target.OpDeleteMany
}

// RunQuery runs one read of an agent, or saves a write until a person approves
// it. The agent never sees a password.
func (s *Service) RunQuery(ctx context.Context, actor model.User, in RunQueryInput) (QueryResult, error) {
	v, req, err := s.request(ctx, actor, in.RequestID)
	if err != nil {
		return QueryResult{}, err
	}
	if !v.is(req.Requester) || req.Mode != model.AgentQuery {
		return QueryResult{}, errNotQueryAccess
	}
	write := isWrite(in.Operation)
	if write && req.Access != model.AccessWrite {
		return QueryResult{}, errReadOnly
	}
	query, text, err := parseQuery(in.QueryArgs)
	if err != nil {
		return QueryResult{}, err
	}
	covered, err := s.stillCovered(ctx, req)
	if err != nil {
		return QueryResult{}, err
	}
	if !covered {
		return QueryResult{}, errPolicyNotForYou
	}
	if req, err = s.openWindow(ctx, actor, req); err != nil {
		return QueryResult{}, err
	}
	saved := model.Query{ID: bson.NewObjectID(), RequestID: req.ID, Time: s.now(), Operation: in.Operation,
		Database: in.Database, Collection: in.Collection, Text: text, Status: model.QueryDone}
	if write {
		return s.proposeWrite(ctx, actor, req, query, saved)
	}
	res, err := s.runFor(ctx, req, query, false)
	if err := s.saveOutcome(ctx, actor, req, &saved, res, err, true); err != nil {
		return QueryResult{}, err
	}
	out := QueryResult{Query: saved}
	if saved.Status == model.QueryDone {
		out.Result = &res
	}
	return out, nil
}

// proposeWrite counts what a write would change and asks the approvers.
func (s *Service) proposeWrite(ctx context.Context, actor model.User, req model.Request, query target.Query, saved model.Query) (QueryResult, error) {
	saved.Status = model.QueryPending
	if query.Operation == target.OpInsertMany {
		saved.Matched = int64(len(query.Documents))
	} else {
		count := target.Query{Operation: target.OpCount, Database: query.Database, Collection: query.Collection, Filter: query.Filter}
		res, err := s.runFor(ctx, req, count, false)
		var refused *target.QueryError
		if errors.As(err, &refused) {
			saved.Status = model.QueryFailed
			if err := s.saveOutcome(ctx, actor, req, &saved, res, err, true); err != nil {
				return QueryResult{}, err
			}
			return QueryResult{Query: saved}, nil
		}
		if err != nil {
			return QueryResult{}, err
		}
		saved.Matched = res.Count
	}
	approvers := []string{}
	for _, step := range req.Steps {
		approvers = append(approvers, step.Approvers...)
	}
	users, err := s.usersIn(ctx, approvers)
	if err != nil {
		return QueryResult{}, err
	}
	var ids []bson.ObjectID
	for _, u := range users {
		if u.Email != req.Requester.Email {
			ids = append(ids, u.ID)
		}
	}
	err = s.inTx(ctx, func(ctx context.Context) error {
		if _, err := s.db.Collection(model.QueryCollection).InsertOne(ctx, saved); err != nil {
			return fmt.Errorf("save query: %w", err)
		}
		text := fmt.Sprintf("%s wants to run %s on %s.%s (%d documents). Approve or reject it.",
			requesterName(req), saved.Operation, saved.Database, saved.Collection, saved.Matched)
		if err := s.notify(ctx, req.ID, text, ids...); err != nil {
			return err
		}
		return s.audit(ctx, queryEvent(actor, model.ActionQueryProposed, req, saved))
	})
	return QueryResult{Query: saved}, err
}

// ListQueries returns the queries of a request, newest first.
func (s *Service) ListQueries(ctx context.Context, actor model.User, requestID string) ([]model.Query, error) {
	_, req, err := s.request(ctx, actor, requestID)
	if err != nil {
		return nil, err
	}
	return find[model.Query](ctx, s.db.Collection(model.QueryCollection), bson.D{{Key: "request_id", Value: req.ID}},
		options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(queryPage))
}

// ApproveQuery runs one write of an agent, once.
func (s *Service) ApproveQuery(ctx context.Context, actor model.User, requestID, queryID string, in CodeInput) error {
	req, saved, err := s.decidable(ctx, actor, requestID, queryID)
	if err != nil {
		return err
	}
	if req.ExpiresAt == nil || !req.ExpiresAt.After(s.now()) || req.EndNote != "" {
		return errAccessNotOpen
	}
	covered, err := s.stillCovered(ctx, req)
	if err != nil {
		return err
	}
	if !covered {
		return errAccessNotOpen
	}
	if slices.ContainsFunc(req.Steps, func(p model.PolicyStep) bool { return p.RequireCode }) {
		if err := s.checkCode(ctx, actor, in.Code); err != nil {
			return err
		}
	}
	var args QueryArgs
	if err := json.Unmarshal([]byte(saved.Text), &args); err != nil {
		return fmt.Errorf("read saved query %s: %w", queryID, err)
	}
	args.Operation, args.Database, args.Collection = saved.Operation, saved.Database, saved.Collection
	query, _, err := parseQuery(args)
	if err != nil {
		return err
	}
	person := personOf(actor)
	saved.DecidedBy, saved.Status = &person, model.QueryRunning
	// Marked as started before it runs: two approvers, or a server that stops in
	// between, can never run it twice.
	err = s.inTx(ctx, func(ctx context.Context) error {
		if err := s.changeQuery(ctx, saved.ID, model.QueryPending, saved); err != nil {
			return err
		}
		if err := s.tellOwner(ctx, actor, req, "approved a write for"); err != nil {
			return err
		}
		return s.audit(ctx, queryEvent(actor, model.ActionQueryApproved, req, saved))
	})
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx) // it started: finish and record it
	res, runErr := s.runFor(ctx, req, query, true)
	return s.saveOutcome(ctx, actor, req, &saved, res, runErr, false)
}

// RejectQuery refuses one write of an agent.
func (s *Service) RejectQuery(ctx context.Context, actor model.User, requestID, queryID string) error {
	req, saved, err := s.decidable(ctx, actor, requestID, queryID)
	if err != nil {
		return err
	}
	person := personOf(actor)
	saved.DecidedBy, saved.Status = &person, model.QueryRejected
	return s.inTx(ctx, func(ctx context.Context) error {
		if err := s.changeQuery(ctx, saved.ID, model.QueryPending, saved); err != nil {
			return err
		}
		if err := s.tellOwner(ctx, actor, req, "rejected a write for"); err != nil {
			return err
		}
		return s.audit(ctx, queryEvent(actor, model.ActionQueryRejected, req, saved))
	})
}

// decidable reads a waiting write that the actor may decide about.
func (s *Service) decidable(ctx context.Context, actor model.User, requestID, queryID string) (model.Request, model.Query, error) {
	v, req, err := s.request(ctx, actor, requestID)
	if err != nil {
		return req, model.Query{}, err
	}
	if !v.mayDecide(req) {
		return req, model.Query{}, errNotApprover
	}
	id, err := bson.ObjectIDFromHex(queryID)
	if err != nil {
		return req, model.Query{}, errNotFound
	}
	query, err := findOne[model.Query](ctx, s.db.Collection(model.QueryCollection), id)
	switch {
	case err != nil:
		return req, query, err
	case query.RequestID != req.ID:
		return req, query, errNotFound
	case query.Status != model.QueryPending:
		return req, query, errQueryChanged
	case req.Status != model.StatusActive:
		return req, query, errAccessNotOpen
	}
	return req, query, nil
}

func (s *Service) changeQuery(ctx context.Context, id bson.ObjectID, from string, doc model.Query) error {
	res, err := s.db.Collection(model.QueryCollection).ReplaceOne(ctx, bson.D{{Key: "_id", Value: id}, {Key: "status", Value: from}}, doc)
	if err != nil {
		return fmt.Errorf("change query %s: %w", id.Hex(), err)
	}
	if res.MatchedCount == 0 {
		return errQueryChanged
	}
	return nil
}

// saveOutcome records how a query ended. A reason from the database goes to who
// asked; any other failure is returned after it is recorded.
func (s *Service) saveOutcome(ctx context.Context, actor model.User, req model.Request, q *model.Query, res target.Result, runErr error, isNew bool) error {
	ctx = context.WithoutCancel(ctx) // the query ran: record it
	from := q.Status
	q.Status, q.Documents = model.QueryDone, res.Count
	var refused *target.QueryError
	if runErr != nil {
		q.Status, q.Error = model.QueryFailed, "leasegate could not run the query."
		if errors.As(runErr, &refused) {
			q.Error = refused.Reason
		}
	}
	err := s.inTx(ctx, func(ctx context.Context) error {
		if isNew {
			if _, err := s.db.Collection(model.QueryCollection).InsertOne(ctx, *q); err != nil {
				return fmt.Errorf("save query: %w", err)
			}
		} else if err := s.changeQuery(ctx, q.ID, from, *q); err != nil {
			return err
		}
		return s.audit(ctx, queryEvent(actor, model.ActionQueryRun, req, *q))
	})
	if refused != nil {
		return err
	}
	return errors.Join(runErr, err)
}

// openWindow starts the time of a query access at its first query. The grant
// has no user: it only makes the job end the access.
func (s *Service) openWindow(ctx context.Context, actor model.User, req model.Request) (model.Request, error) {
	if req.Status == model.StatusApproved {
		if req.ApprovedAt == nil || s.now().Sub(*req.ApprovedAt) > takeWithin {
			return req, errTakenTooLate
		}
		grant := model.Grant{ID: bson.NewObjectID(), RequestID: req.ID, ClusterID: req.ClusterID,
			ExpiresAt: s.now().Add(time.Duration(req.Minutes) * time.Minute), EndStatus: model.StatusExpired}
		grant.Username, grant.NoUser = "jit_"+grant.ID.Hex(), true
		err := s.inTx(ctx, func(ctx context.Context) error {
			if err := s.changeRequest(ctx, req.ID, bson.D{{Key: "status", Value: model.StatusApproved}},
				bson.D{{Key: "status", Value: model.StatusActive}, {Key: "expires_at", Value: grant.ExpiresAt}, {Key: "grant_id", Value: grant.ID}}); err != nil {
				return err
			}
			if _, err := s.db.Collection(model.GrantCollection).InsertOne(ctx, grant); err != nil {
				return fmt.Errorf("save grant: %w", err)
			}
			event := requestEvent(byUser(actor, model.ActionGrantCreated), req)
			event.Details = "queries until " + grant.ExpiresAt.UTC().Format(time.RFC3339)
			return s.audit(ctx, event)
		})
		if err != nil {
			return req, err
		}
		req.Status, req.ExpiresAt = model.StatusActive, &grant.ExpiresAt
	}
	if req.Status != model.StatusActive || req.EndNote != "" || req.ExpiresAt == nil || !req.ExpiresAt.After(s.now()) {
		return req, errAccessNotOpen
	}
	return req, nil
}

// exactQuery checks the query of a request and keeps it as it will run.
func exactQuery(in QueryArgs) (target.Query, *model.ExactQuery, error) {
	query, text, err := parseQuery(in)
	if err != nil {
		return query, nil, err
	}
	return query, &model.ExactQuery{Operation: in.Operation, Database: in.Database, Collection: in.Collection, Text: text}, nil
}

// RunRequest runs the approved query of a person, once. The result goes only
// to them and is not saved.
func (s *Service) RunRequest(ctx context.Context, actor model.User, id string) (QueryResult, error) {
	v, req, err := s.request(ctx, actor, id)
	if err != nil {
		return QueryResult{}, err
	}
	if !v.is(req.Requester) || req.Query == nil {
		return QueryResult{}, errForbidden
	}
	if req.Status != model.StatusApproved {
		return QueryResult{}, errRequestChanged
	}
	covered, err := s.stillCovered(ctx, req)
	if err != nil {
		return QueryResult{}, err
	}
	if !covered {
		return QueryResult{}, errPolicyNotForYou
	}
	var args QueryArgs
	if err := json.Unmarshal([]byte(req.Query.Text), &args); err != nil {
		return QueryResult{}, fmt.Errorf("read the query of request %s: %w", id, err)
	}
	args.Operation, args.Database, args.Collection = req.Query.Operation, req.Query.Database, req.Query.Collection
	query, _, err := parseQuery(args)
	if err != nil {
		return QueryResult{}, err
	}
	// Active before it runs: a second click, or a server that stops in between,
	// can never run it twice.
	if req, err = s.openWindow(ctx, actor, req); err != nil {
		return QueryResult{}, err
	}
	ctx = context.WithoutCancel(ctx) // it started: finish and record it
	saved := model.Query{ID: bson.NewObjectID(), RequestID: req.ID, Time: s.now(), Operation: args.Operation,
		Database: args.Database, Collection: args.Collection, Text: req.Query.Text, Status: model.QueryDone}
	res, runErr := s.runFor(ctx, req, query, isWrite(args.Operation))
	saveErr := s.saveOutcome(ctx, actor, req, &saved, res, runErr, true)
	endErr := s.inTx(ctx, func(ctx context.Context) error { return s.expireGrants(ctx, req.ID, model.StatusDone) })
	if endErr == nil {
		if err := s.removeExpired(ctx, bson.D{{Key: "request_id", Value: req.ID}}); err != nil && !errors.Is(err, errNotRemoved) {
			endErr = err
		}
	}
	if endErr != nil { // the job ends it at its time
		s.log.ErrorContext(ctx, "end of a query request failed, the job tries again", "request", id, "error", endErr)
	}
	if saveErr != nil {
		return QueryResult{}, saveErr
	}
	out := QueryResult{Query: saved}
	if saved.Status == model.QueryDone {
		out.Result = &res
	}
	return out, nil
}

// runFor runs one query with the rights of the request: as a temporary user,
// or on Atlas with a stored user and our own limit to the collections.
func (s *Service) runFor(ctx context.Context, req model.Request, query target.Query, write bool) (res target.Result, err error) {
	cluster, err := findOne[model.Cluster](ctx, s.db.Collection(model.ClusterCollection), req.ClusterID)
	if err != nil {
		return target.Result{}, err
	}
	if cluster.Kind != model.ClusterAtlas {
		return s.runAsTemporaryUser(ctx, req, query, write)
	}
	// A revoke before this moment wins, as with a temporary user.
	active := bson.D{{Key: "status", Value: model.StatusActive}, {Key: "end_note", Value: bson.D{{Key: "$in", Value: bson.A{nil, ""}}}}}
	if err := s.changeRequest(ctx, req.ID, active, bson.D{{Key: "last_query", Value: bson.NewObjectID()}}); err != nil {
		return target.Result{}, err
	}
	err = s.withCluster(ctx, req.ClusterID, func(c *target.Cluster) error {
		res, err = c.RunLimited(ctx, write, req.Resources, query)
		return err
	})
	return res, err
}

// runAsTemporaryUser creates a user with the rights of the request, runs the
// query as that user and removes it. A read gets a read-only user.
func (s *Service) runAsTemporaryUser(ctx context.Context, req model.Request, query target.Query, write bool) (res target.Result, err error) {
	grant := model.Grant{ID: bson.NewObjectID(), RequestID: req.ID, ClusterID: req.ClusterID, ExpiresAt: s.now().Add(queryUserLife)}
	grant.Username = "jit_" + grant.ID.Hex()
	// Saved first, so the job removes the user also after a crash. The change of
	// the request makes a revoke at the same moment win.
	err = s.inTx(ctx, func(ctx context.Context) error {
		active := bson.D{{Key: "status", Value: model.StatusActive}, {Key: "end_note", Value: bson.D{{Key: "$in", Value: bson.A{nil, ""}}}}}
		if err := s.changeRequest(ctx, req.ID, active, bson.D{{Key: "last_query", Value: grant.ID}}); err != nil {
			return err
		}
		if _, err := s.db.Collection(model.GrantCollection).InsertOne(ctx, grant); err != nil {
			return fmt.Errorf("save grant: %w", err)
		}
		return nil
	})
	if err != nil {
		return target.Result{}, err
	}
	defer func() {
		ctx := context.WithoutCancel(ctx)
		_, expireErr := s.db.Collection(model.GrantCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: grant.ID}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "expires_at", Value: s.now()}}}})
		if expireErr == nil {
			expireErr = s.removeExpired(ctx, bson.D{{Key: "_id", Value: grant.ID}})
		}
		if expireErr != nil && !errors.Is(expireErr, errNotRemoved) {
			s.log.ErrorContext(ctx, "remove query user failed, the job tries again", "user", grant.Username, "error", expireErr)
		}
	}()
	password := rand.Text()
	err = s.withCluster(ctx, req.ClusterID, func(cluster *target.Cluster) error {
		if err := cluster.CreateUser(ctx, target.Grant{Username: grant.Username, Password: password, Resources: req.Resources, Write: write}); err != nil {
			return err
		}
		res, err = cluster.Run(ctx, grant.Username, password, query)
		return err
	})
	return res, err
}

// parseQuery turns the JSON arguments into a query and into the text that is
// saved. MongoDB extended JSON is allowed, for example {"$oid": "..."}.
func parseQuery(in QueryArgs) (target.Query, string, error) {
	q := target.Query{Operation: in.Operation, Database: in.Database, Collection: in.Collection, Limit: in.Limit}
	var text struct {
		Filter     json.RawMessage `json:"filter,omitempty"`
		Projection json.RawMessage `json:"projection,omitempty"`
		Sort       json.RawMessage `json:"sort,omitempty"`
		Pipeline   json.RawMessage `json:"pipeline,omitempty"`
		Update     json.RawMessage `json:"update,omitempty"`
		Documents  json.RawMessage `json:"documents,omitempty"`
		Limit      int             `json:"limit,omitempty"`
	}
	text.Filter, text.Projection, text.Sort, text.Pipeline = in.Filter, in.Projection, in.Sort, in.Pipeline
	text.Update, text.Documents, text.Limit = in.Update, in.Documents, in.Limit
	saved, err := json.Marshal(text)
	if err != nil || len(saved) > maxQueryText {
		return q, "", errBadQuery
	}
	var values struct {
		Filter     bson.D `bson:"filter"`
		Projection bson.D `bson:"projection"`
		Sort       bson.D `bson:"sort"`
		Pipeline   bson.A `bson:"pipeline"`
		Update     any    `bson:"update"`
		Documents  []any  `bson:"documents"`
	}
	if err := bson.UnmarshalExtJSON(saved, false, &values); err != nil {
		return q, "", errBadQuery
	}
	q.Filter, q.Projection, q.Sort, q.Pipeline = values.Filter, values.Projection, values.Sort, values.Pipeline
	q.Update, q.Documents = values.Update, values.Documents
	missing := false
	switch in.Operation {
	case target.OpAggregate:
		missing = q.Pipeline == nil
	case target.OpInsertMany:
		missing = len(q.Documents) == 0
	case target.OpUpdateMany:
		missing = q.Filter == nil || q.Update == nil
	case target.OpDeleteMany:
		missing = q.Filter == nil // {} must be written out to delete everything
	}
	if missing {
		return q, "", errBadQuery
	}
	return q, string(saved), nil
}

func queryEvent(actor model.User, action string, req model.Request, q model.Query) model.AuditEvent {
	event := requestEvent(byUser(actor, action), req)
	// Not the query text: audit details are short and hold no data.
	event.Details = fmt.Sprintf("%s on %s.%s, %s", q.Operation, q.Database, q.Collection, q.Status)
	switch q.Status {
	case model.QueryPending:
		event.Details += fmt.Sprintf(", %d documents", q.Matched)
	case model.QueryDone:
		event.Details += fmt.Sprintf(", %d documents", q.Documents)
	}
	return event
}

// EndAccess is for an agent that is finished: it cancels a request that is not
// in use and revokes one that is.
func (s *Service) EndAccess(ctx context.Context, actor model.User, id string) error {
	_, req, err := s.request(ctx, actor, id)
	if err != nil {
		return err
	}
	if req.Status == model.StatusActive {
		return s.RevokeAccess(ctx, actor, id)
	}
	return s.CancelRequest(ctx, actor, id)
}

// AgentRequest is a request with the queries of the agent, for get_request.
type AgentRequest struct {
	Request
	Queries []model.Query `json:"queries,omitempty"`
}

// AgentRequest returns a request and its queries in one call.
func (s *Service) AgentRequest(ctx context.Context, actor model.User, id string) (AgentRequest, error) {
	req, err := s.GetRequest(ctx, actor, id)
	if err != nil {
		return AgentRequest{}, err
	}
	queries, err := s.ListQueries(ctx, actor, id)
	return AgentRequest{Request: req, Queries: queries}, err
}

// PendingWrite is a write that waits for a decision.
type PendingWrite struct {
	Request Request     `json:"request"`
	Query   model.Query `json:"query"`
}

// Approvals is what waits for one approver.
type Approvals struct {
	Requests []Request      `json:"requests"`
	Writes   []PendingWrite `json:"writes"`
}

// ListApprovals returns what the actor can decide now, for the agent tool.
func (s *Service) ListApprovals(ctx context.Context, actor model.User) (Approvals, error) {
	requests, err := s.ListRequests(ctx, actor, ViewApprove)
	if err != nil {
		return Approvals{}, err
	}
	v, err := s.viewer(ctx, actor)
	if err != nil {
		return Approvals{}, err
	}
	// shortcut: reads the newest waiting writes of everybody, then keeps the
	// actor's; filter in the query if a company has thousands waiting.
	queries, err := find[model.Query](ctx, s.db.Collection(model.QueryCollection), bson.D{{Key: "status", Value: model.QueryPending}},
		options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(queryPage))
	if err != nil {
		return Approvals{}, err
	}
	out := Approvals{Requests: requests, Writes: []PendingWrite{}}
	for _, q := range queries {
		req, err := findOne[model.Request](ctx, s.db.Collection(model.RequestCollection), q.RequestID)
		if err != nil {
			return Approvals{}, err
		}
		if req.Status == model.StatusActive && v.mayDecide(req) {
			out.Writes = append(out.Writes, PendingWrite{Request: v.view(req), Query: q})
		}
	}
	return out, nil
}
