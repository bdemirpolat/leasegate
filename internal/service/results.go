package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
	"github.com/bdemirpolat/leasegate/internal/target"
)

const (
	// runQueriesEvery is how often the approved queries of people are run.
	runQueriesEvery    = 2 * time.Second
	defaultResultsKept = 30 * time.Minute
)

// ResultSettings say how long the result of a query is kept.
type ResultSettings struct {
	Minutes int `json:"minutes"`
}

// SaveResultSettingsInput is the body of PUT /api/settings/results.
type SaveResultSettingsInput struct {
	Minutes int `json:"minutes" validate:"oneof=5 15 30 60 240 1440"`
}

// GetResultSettings returns how long results are kept.
func (s *Service) GetResultSettings(ctx context.Context, actor model.User) (ResultSettings, error) {
	if !actor.IsAdmin {
		return ResultSettings{}, errForbidden
	}
	kept, err := s.resultsKept(ctx)
	return ResultSettings{Minutes: int(kept / time.Minute)}, err
}

// SaveResultSettings changes how long the results of later queries are kept.
func (s *Service) SaveResultSettings(ctx context.Context, actor model.User, in SaveResultSettingsInput) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	event := byUser(actor, model.ActionResultsChanged)
	event.Details = "query results are kept for " + strconv.Itoa(in.Minutes) + " minutes"
	return s.saveSetting(ctx, model.ResultsID, model.ResultsKept{ID: model.ResultsID, Minutes: in.Minutes}, event)
}

func (s *Service) resultsKept(ctx context.Context) (time.Duration, error) {
	doc, found, err := readSetting[model.ResultsKept](ctx, s, model.ResultsID)
	if err != nil || !found {
		return defaultResultsKept, err
	}
	return time.Duration(doc.Minutes) * time.Minute, nil
}

// RequestResult is what the query of a request returned, or why it failed.
type RequestResult struct {
	Result    *target.Result `json:"result,omitempty"`
	Error     string         `json:"error,omitempty"`
	ExpiresAt time.Time      `json:"expires_at"`
}

// GetResult returns the result of a query request, only to who asked: not to
// approvers and not to admins.
func (s *Service) GetResult(ctx context.Context, actor model.User, id string) (RequestResult, error) {
	v, req, err := s.request(ctx, actor, id)
	if err != nil {
		return RequestResult{}, err
	}
	if !v.is(req.Requester) {
		return RequestResult{}, errForbidden
	}
	// The TTL index removes it a little later, so the time is checked here.
	doc, err := findOne[model.QueryResult](ctx, s.db.Collection(model.ResultCollection), req.ID)
	if errors.Is(err, errNotFound) || err == nil && !doc.ExpiresAt.After(s.now()) {
		return RequestResult{}, errResultGone
	}
	if err != nil {
		return RequestResult{}, err
	}
	plain, err := s.box.Open(doc.Data, secret.QueryResult, req.ID.Hex())
	if err != nil {
		return RequestResult{}, fmt.Errorf("open the result of request %s: %w", id, err)
	}
	var res RequestResult
	if err := json.Unmarshal(plain, &res); err != nil {
		return RequestResult{}, fmt.Errorf("read the result of request %s: %w", id, err)
	}
	return res, nil
}

// saveResult keeps a result for who asked, encrypted and for a short time, and
// tells them.
func (s *Service) saveResult(ctx context.Context, req model.Request, res RequestResult) error {
	kept, err := s.resultsKept(ctx)
	if err != nil {
		return err
	}
	res.ExpiresAt = s.now().Add(kept)
	plain, err := json.Marshal(res)
	if err != nil {
		return fmt.Errorf("encode the result: %w", err)
	}
	doc := model.QueryResult{RequestID: req.ID, Data: s.box.Seal(plain, secret.QueryResult, req.ID.Hex()), ExpiresAt: res.ExpiresAt}
	what := "Your query ran. The result"
	if res.Error != "" {
		what = "Your query failed. The reason"
	}
	text := fmt.Sprintf("%s is kept for %d minutes.", what, int(kept/time.Minute))
	return s.inTx(ctx, func(ctx context.Context) error {
		if _, err := s.db.Collection(model.ResultCollection).InsertOne(ctx, doc); err != nil {
			return fmt.Errorf("save result: %w", err)
		}
		_, err := s.db.Collection(model.RequestCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: req.ID}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "result_until", Value: res.ExpiresAt}}}})
		if err != nil {
			return fmt.Errorf("change request %s: %w", req.ID.Hex(), err)
		}
		return s.notify(ctx, req.ID, text, req.Requester.ID)
	})
}

// runApproved runs the queries of people whose last approval is done. It is a
// job: the approver never waits for, or sees, what comes back.
func (s *Service) runApproved(ctx context.Context) error {
	reqs, err := find[model.Request](ctx, s.db.Collection(model.RequestCollection),
		bson.D{{Key: "status", Value: model.StatusApproved}, {Key: "query", Value: bson.D{{Key: "$exists", Value: true}}}})
	if err != nil {
		return err
	}
	var errs []error
	for _, req := range reqs {
		// errRequestChanged: another server took it, or it was cancelled.
		if err := s.runRequest(ctx, req); err != nil && !errors.Is(err, errRequestChanged) {
			errs = append(errs, fmt.Errorf("request %s: %w", req.ID.Hex(), err))
		}
	}
	return errors.Join(errs...)
}

// runRequest runs the approved query of a request, once, as its requester.
func (s *Service) runRequest(ctx context.Context, req model.Request) error {
	covered, err := s.stillCovered(ctx, req)
	if err != nil {
		return err
	}
	// Too old: no server ran for a day, and nobody expects it to run now.
	if !covered || req.ApprovedAt == nil || s.now().Sub(*req.ApprovedAt) > takeWithin {
		return s.inTx(ctx, func(ctx context.Context) error {
			return s.endAccess(ctx, bson.D{{Key: "_id", Value: req.ID}}, "The query did not run: the requester may not run it now.")
		})
	}
	actor, err := s.user(ctx, req.Requester.ID)
	if err != nil {
		return err
	}
	exact := req.Query
	query, err := savedQuery(exact.Operation, exact.Database, exact.Collection, exact.Text)
	if err != nil {
		return err
	}
	// Active before it runs: two servers, or one that stops in between, can
	// never run it twice.
	if req, err = s.openWindow(ctx, actor, req); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx) // it started: finish and record it
	saved := model.Query{ID: bson.NewObjectID(), RequestID: req.ID, ClusterID: req.ClusterID, Time: s.now(), Operation: exact.Operation,
		Database: exact.Database, Collection: exact.Collection, Text: exact.Text, Status: model.QueryDone}
	res, runErr := s.runFor(ctx, req, query, isWrite(exact.Operation))
	outcome := s.saveOutcome(ctx, actor, req, &saved, res, runErr, true)
	out := RequestResult{Error: saved.Error}
	if saved.Status == model.QueryDone {
		out.Result = &res
	}
	outcome = errors.Join(outcome, s.saveResult(ctx, req, out))
	endErr := s.inTx(ctx, func(ctx context.Context) error { return s.expireGrants(ctx, req.ID, model.StatusDone) })
	if endErr == nil {
		if err := s.removeExpired(ctx, bson.D{{Key: "request_id", Value: req.ID}}); err != nil && !errors.Is(err, errNotRemoved) {
			endErr = err
		}
	}
	if endErr != nil { // the job ends it at its time
		s.log.ErrorContext(ctx, "end of a query request failed, the job tries again", "request", req.ID.Hex(), "error", endErr)
	}
	return outcome
}
