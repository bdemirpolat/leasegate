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
	err := s.inTx(ctx, func(ctx context.Context) error {
		if _, err := s.db.Collection(model.QueryCollection).InsertOne(ctx, saved); err != nil {
			return fmt.Errorf("save query: %w", err)
		}
		text := fmt.Sprintf("%s wants to run %s on %s.%s (%d documents). Approve or reject it.",
			requesterName(req), saved.Operation, saved.Database, saved.Collection, saved.Matched)
		if err := s.notifyGroups(ctx, req, approverGroups(req.Steps), text); err != nil {
			return err
		}
		return s.audit(ctx, queryEvent(actor, model.ActionQueryProposed, req, saved))
	})
	return QueryResult{Query: saved}, err
}

// ListQueries returns the queries of a request, newest first. Why one failed
// can hold data, so only who asked sees it.
func (s *Service) ListQueries(ctx context.Context, actor model.User, requestID string) ([]model.Query, error) {
	v, req, err := s.request(ctx, actor, requestID)
	if err != nil {
		return nil, err
	}
	list, err := find[model.Query](ctx, s.db.Collection(model.QueryCollection), bson.D{{Key: "request_id", Value: req.ID}},
		options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(queryPage))
	if !v.is(req.Requester) {
		for i := range list {
			list[i].Error = ""
		}
	}
	return list, err
}

// ApproveQuery runs one write of an agent, once.
func (s *Service) ApproveQuery(ctx context.Context, actor model.User, requestID, queryID string, in CodeInput) error {
	req, saved, err := s.decidable(ctx, actor, requestID, queryID)
	if err != nil {
		return err
	}
	if !s.open(req) {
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
	query, err := savedQuery(saved.Operation, saved.Database, saved.Collection, saved.Text)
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
	id, err := objectID(queryID)
	if err != nil {
		return req, model.Query{}, err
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
	stored := *q
	if req.Query != nil {
		stored.Error = "" // a reason can hold data: only the kept result has it
	}
	err := s.inTx(ctx, func(ctx context.Context) error {
		if isNew {
			if _, err := s.db.Collection(model.QueryCollection).InsertOne(ctx, stored); err != nil {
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

// exactQuery checks the query of a request and keeps it as it will run.
func exactQuery(in QueryArgs) (target.Query, *model.ExactQuery, error) {
	query, text, err := parseQuery(in)
	if err != nil {
		return query, nil, err
	}
	return query, &model.ExactQuery{Operation: in.Operation, Database: in.Database, Collection: in.Collection, Text: text}, nil
}

// savedQuery turns a saved query back into one that can run.
func savedQuery(operation, database, collection, text string) (target.Query, error) {
	var args QueryArgs
	if err := json.Unmarshal([]byte(text), &args); err != nil {
		return target.Query{}, fmt.Errorf("read saved query: %w", err)
	}
	args.Operation, args.Database, args.Collection = operation, database, collection
	query, _, err := parseQuery(args)
	return query, err
}

// runFor runs one query with the rights of the request: as a temporary user,
// or, without temporary users, with a stored user and our own limit to the
// collections.
func (s *Service) runFor(ctx context.Context, req model.Request, query target.Query, write bool) (res target.Result, err error) {
	cluster, err := findOne[model.Cluster](ctx, s.db.Collection(model.ClusterCollection), req.ClusterID)
	if err != nil {
		return target.Result{}, err
	}
	if !cluster.Limited() {
		return s.runAsTemporaryUser(ctx, req, query, write)
	}
	// A revoke before this moment wins, as with a temporary user.
	if err := s.changeRequest(ctx, req.ID, inUse, bson.D{{Key: "last_query", Value: bson.NewObjectID()}}); err != nil {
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
	grant := newGrant(req, s.now().Add(queryUserLife), "") // never ends the request
	// Saved first, so the job removes the user also after a crash. The change of
	// the request makes a revoke at the same moment win.
	err = s.inTx(ctx, func(ctx context.Context) error {
		if err := s.changeRequest(ctx, req.ID, inUse, bson.D{{Key: "last_query", Value: grant.ID}}); err != nil {
			return err
		}
		return s.insertGrant(ctx, grant)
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
