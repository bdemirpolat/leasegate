package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/target"
)

// requestPage is how many requests a list returns.
// shortcut: no paging, add a "before" parameter when a list gets longer.
const requestPage = 200

// Lists of requests, the ?view= parameter of GET /api/requests.
const (
	ViewMine    = "mine"
	ViewApprove = "approve" // waiting for the actor
	ViewAll     = "all"     // of all clusters the actor manages
)

// CreateRequestInput is the body of POST /api/requests.
type CreateRequestInput struct {
	PolicyID  string   `json:"policy_id" validate:"required"`
	Resources []string `json:"resources" validate:"required_without=Query,max=50,unique"`
	Access    string   `json:"access" validate:"required_without=Query,omitempty,oneof=read write"`
	Minutes   int      `json:"minutes" validate:"required_without=Query,omitempty,min=1,max=1440"`
	Reason    string   `json:"reason" validate:"required,max=500"`
	// Query is for a policy that gives one approved query at a time. Then
	// resources, access and minutes come from it.
	Query          *QueryArgs `json:"query,omitempty"`
	IdempotencyKey string     `json:"-"` // from the Idempotency-Key header
}

// RejectInput is the body of POST /api/requests/{id}/reject.
type RejectInput struct {
	Reason string `json:"reason" validate:"required,max=500"`
}

// Request is a request as one user sees it. The can_ fields say what this
// user can do now; the service checks it again when they do it.
type Request struct {
	ID             string             `json:"id"`
	Requester      model.Person       `json:"requester"`
	ClusterName    string             `json:"cluster_name"`
	PolicyName     string             `json:"policy_name"`
	Resources      []string           `json:"resources"`
	Access         string             `json:"access"`
	Mode           string             `json:"mode,omitempty"` // of an agent request, or "query"
	Query          *model.ExactQuery  `json:"query,omitempty"`
	Minutes        int                `json:"minutes"`
	Reason         string             `json:"reason"`
	Status         string             `json:"status"`
	Steps          []model.PolicyStep `json:"steps"`
	Approvals      []model.Approval   `json:"approvals"`
	CreatedAt      time.Time          `json:"created_at"`
	ExpiresAt      *time.Time         `json:"expires_at,omitempty"`
	EndNote        string             `json:"end_note,omitempty"`
	CanApprove     bool               `json:"can_approve"`
	CanCancel      bool               `json:"can_cancel"`
	CanTake        bool               `json:"can_take"`
	CanNewPassword bool               `json:"can_new_password"`
	CanRevoke      bool               `json:"can_revoke"`
	CanDecide      bool               `json:"can_decide_queries"`
	// ResultUntil and ResultDeleted tell who asked, and nobody else, whether
	// the result of their query is still there.
	ResultUntil   *time.Time `json:"result_until,omitempty"`
	ResultDeleted bool       `json:"result_deleted,omitempty"`
	// Reading is set for one request of an agent in query mode.
	Reading *ReadUsage `json:"reading,omitempty"`
}

func (v viewer) view(r model.Request) Request {
	own := r.Requester.ID == v.ID // also the owner of the agent, who may stop it
	takes := v.is(r.Requester) && r.Mode != model.AgentQuery
	out := Request{
		ID: r.ID.Hex(), Requester: r.Requester, ClusterName: v.clusters[r.ClusterID].Name, PolicyName: r.PolicyName,
		Resources: r.Resources, Access: r.Access, Mode: r.Mode, Query: r.Query, Minutes: r.Minutes, Reason: r.Reason, Status: r.Status,
		Steps: r.Steps, Approvals: r.Approvals, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, EndNote: r.EndNote,
		CanApprove:     v.mayApprove(r) == nil,
		CanCancel:      own && (r.Status == model.StatusPending || r.Status == model.StatusApproved),
		CanTake:        takes && r.Status == model.StatusApproved,
		CanNewPassword: takes && r.Status == model.StatusActive && r.EndNote == "",
		CanRevoke:      r.Status == model.StatusActive && (own || v.manages(r.ClusterID)),
		CanDecide:      r.Mode == model.AgentQuery && r.Status == model.StatusActive && v.mayDecide(r),
	}
	if r.Query != nil && !v.readsQueries(r) {
		hidden := *r.Query
		hidden.Text = ""
		out.Query = &hidden
	}
	if v.is(r.Requester) {
		out.ResultUntil = r.ResultUntil
	}
	return out
}

// ListRequests returns one of the lists, newest first.
func (s *Service) ListRequests(ctx context.Context, actor model.User, view string) ([]Request, error) {
	v, err := s.viewer(ctx, actor)
	if err != nil {
		return nil, err
	}
	var clusters []string
	for id := range v.clusters {
		if view == ViewAll && v.manages(id) || view == ViewApprove && v.allowed(id) {
			clusters = append(clusters, id)
		}
	}
	inClusters := bson.E{Key: "cluster_id", Value: bson.D{{Key: "$in", Value: append([]string{}, clusters...)}}}
	var filter bson.D
	switch view {
	case ViewMine:
		filter = bson.D{{Key: "requester.id", Value: v.ID}}
	case ViewApprove:
		filter = bson.D{{Key: "status", Value: model.StatusPending}, {Key: "waiting_for", Value: bson.D{{Key: "$in", Value: v.groups}}}, inClusters}
	case ViewAll:
		filter = bson.D{inClusters}
	default:
		return nil, errNotFound
	}
	docs, err := find[model.Request](ctx, s.db.Collection(model.RequestCollection), filter,
		options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(requestPage))
	if err != nil {
		return nil, err
	}
	list := []Request{}
	for _, d := range docs {
		if view != ViewApprove || v.mayApprove(d) == nil { // not own requests, not approved before
			list = append(list, v.view(d))
		}
	}
	return list, nil
}

// GetRequest returns one request.
func (s *Service) GetRequest(ctx context.Context, actor model.User, id string) (Request, error) {
	v, req, err := s.request(ctx, actor, id)
	if err != nil {
		return Request{}, err
	}
	out := v.view(req)
	if out.ResultUntil != nil && !out.ResultUntil.After(s.now()) {
		out.ResultUntil, out.ResultDeleted = nil, true
	}
	out.Reading, err = s.readUsage(ctx, req)
	return out, err
}

// CreateRequest asks for access and tells the approvers of the first step.
func (s *Service) CreateRequest(ctx context.Context, actor model.User, in CreateRequestInput) (Request, error) {
	v, err := s.viewer(ctx, actor)
	if err != nil {
		return Request{}, err
	}
	policyID, err := bson.ObjectIDFromHex(in.PolicyID)
	if err != nil {
		return Request{}, errPolicyNotForYou
	}
	policy, err := findOne[model.Policy](ctx, s.db.Collection(model.PolicyCollection), policyID)
	if err != nil {
		return Request{}, err
	}
	if policy.Queries != (in.Query != nil) {
		return Request{}, errQueryPolicy
	}
	var exact *model.ExactQuery
	var query target.Query
	if in.Query != nil {
		if query, exact, err = exactQuery(*in.Query); err != nil {
			return Request{}, err
		}
		in.Resources, in.Minutes = []string{exact.Database + "." + exact.Collection}, 1
		in.Access = model.AccessRead
		if isWrite(exact.Operation) {
			in.Access = model.AccessWrite
		}
		if !validResource(in.Resources[0]) || strings.Contains(exact.Database, ".") || exact.Collection == "*" {
			return Request{}, errBadResource
		}
	}
	if err := v.covers(policy, in.Resources, in.Access, in.Minutes); err != nil {
		return Request{}, err
	}
	// Refused now, so nobody approves a query that can never run.
	if exact != nil && v.clusters[policy.ClusterID].Limited() {
		if err := target.Check(in.Resources, query); err != nil {
			return Request{}, &Error{Status: http.StatusBadRequest, Code: "query_not_allowed", Message: err.Error()}
		}
	}
	if in.IdempotencyKey != "" {
		existing, ok, err := s.findIdempotentRequest(ctx, actor.ID, in.IdempotencyKey)
		if err != nil {
			return Request{}, err
		}
		if ok {
			if !sameRequestInput(existing, policy.ID, in, exact) {
				return Request{}, errIdempotencyConflict
			}
			return v.view(existing), nil
		}
	}
	req := model.Request{
		ID: bson.NewObjectID(), Requester: personOf(actor), ClusterID: policy.ClusterID, PolicyID: policy.ID, PolicyName: policy.Name,
		Resources: in.Resources, Access: in.Access, Mode: policy.Mode(), Query: exact, Minutes: in.Minutes, Reason: in.Reason, Status: model.StatusPending,
		Steps: policy.Steps, Approvals: []model.Approval{}, WaitingFor: policy.Steps[0].Approvers, CreatedAt: s.now(),
		IdempotencyKey: in.IdempotencyKey,
	}
	err = s.inTx(ctx, func(ctx context.Context) error {
		if _, err := s.db.Collection(model.RequestCollection).InsertOne(ctx, req); err != nil {
			return fmt.Errorf("save request: %w", err)
		}
		if err := s.notifyApprovers(ctx, req); err != nil {
			return err
		}
		event := requestEvent(byUser(actor, model.ActionRequestCreated), req)
		event.Details = fmt.Sprintf("%s on %s for %d min: %s", req.Access, strings.Join(req.Resources, ", "), req.Minutes, req.Reason)
		if exact != nil {
			event.Details = fmt.Sprintf("one %s on %s: %s", exact.Operation, req.Resources[0], req.Reason)
		}
		return s.audit(ctx, event)
	})
	if err != nil {
		if in.IdempotencyKey != "" && mongo.IsDuplicateKeyError(err) {
			existing, ok, findErr := s.findIdempotentRequest(ctx, actor.ID, in.IdempotencyKey)
			if findErr != nil {
				return Request{}, findErr
			}
			if ok && sameRequestInput(existing, policy.ID, in, exact) {
				return v.view(existing), nil
			}
			return Request{}, errIdempotencyConflict
		}
		return Request{}, err
	}
	return v.view(req), nil
}

func (s *Service) findIdempotentRequest(ctx context.Context, actorID bson.ObjectID, key string) (model.Request, bool, error) {
	var existing model.Request
	err := s.db.Collection(model.RequestCollection).FindOne(ctx,
		bson.D{{Key: "requester.id", Value: actorID}, {Key: "idempotency_key", Value: key}}).Decode(&existing)
	if err == nil {
		return existing, true, nil
	}
	if errors.Is(err, mongo.ErrNoDocuments) {
		return model.Request{}, false, nil
	}
	return model.Request{}, false, fmt.Errorf("read idempotent request: %w", err)
}

func sameRequestInput(existing model.Request, policyID bson.ObjectID, in CreateRequestInput, exact *model.ExactQuery) bool {
	if (existing.Query == nil) != (exact == nil) || exact != nil && *existing.Query != *exact {
		return false
	}
	if existing.PolicyID != policyID || existing.Access != in.Access || existing.Minutes != in.Minutes || existing.Reason != in.Reason {
		return false
	}
	a := slices.Sorted(slices.Values(slices.Clone(existing.Resources)))
	b := slices.Sorted(slices.Values(slices.Clone(in.Resources)))
	return slices.Equal(a, b)
}

// ApproveRequest approves the current step.
func (s *Service) ApproveRequest(ctx context.Context, actor model.User, id string, in CodeInput) error {
	v, req, err := s.request(ctx, actor, id)
	if err != nil {
		return err
	}
	if err := v.mayApprove(req); err != nil {
		return err
	}
	done := len(req.Approvals)
	code := req.Steps[done].RequireCode
	if code {
		if err := s.checkCode(ctx, actor, in.Code); err != nil {
			return err
		}
	}
	req.Approvals = append(req.Approvals, model.Approval{By: personOf(actor), Time: s.now(), CodeChecked: code})
	set := bson.D{{Key: "approvals", Value: req.Approvals}}
	if len(req.Approvals) < len(req.Steps) {
		req.WaitingFor = req.Steps[len(req.Approvals)].Approvers
		set = append(set, bson.E{Key: "waiting_for", Value: req.WaitingFor})
	} else {
		req.Status = model.StatusApproved
		set = append(set, bson.E{Key: "status", Value: req.Status}, bson.E{Key: "approved_at", Value: s.now()}, bson.E{Key: "waiting_for", Value: bson.A{}})
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		// The number of approvals is part of the filter, so two people cannot
		// approve the same step at the same moment.
		if err := s.changeRequest(ctx, req.ID, atStep(done), set); err != nil {
			return err
		}
		if req.Status == model.StatusApproved {
			next := "Take your access within 24 hours."
			if req.Query != nil {
				next = "leasegate runs your query now."
			}
			err = s.notify(ctx, req.ID, "Your request is approved. "+next, req.Requester.ID)
		} else {
			err = s.notifyApprovers(ctx, req)
		}
		if err != nil {
			return err
		}
		if err := s.tellOwner(ctx, actor, req, "approved"); err != nil {
			return err
		}
		event := requestEvent(byUser(actor, model.ActionRequestApproved), req)
		event.Details = fmt.Sprintf("step %d of %d, code checked: %t", done+1, len(req.Steps), code)
		return s.audit(ctx, event)
	})
}

// RejectRequest ends a request. It needs no code, because it gives nobody access.
func (s *Service) RejectRequest(ctx context.Context, actor model.User, id string, in RejectInput) error {
	v, req, err := s.request(ctx, actor, id)
	if err != nil {
		return err
	}
	if err := v.mayApprove(req); err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		if err := s.changeRequest(ctx, req.ID, atStep(len(req.Approvals)), ended(model.StatusRejected, in.Reason)); err != nil {
			return err
		}
		if err := s.notify(ctx, req.ID, "Your request was rejected: "+in.Reason, req.Requester.ID); err != nil {
			return err
		}
		if err := s.tellOwner(ctx, actor, req, "rejected"); err != nil {
			return err
		}
		event := requestEvent(byUser(actor, model.ActionRequestRejected), req)
		event.Details = in.Reason
		return s.audit(ctx, event)
	})
}

// CancelRequest lets the requester take back a request that is not in use yet.
func (s *Service) CancelRequest(ctx context.Context, actor model.User, id string) error {
	v, req, err := s.request(ctx, actor, id)
	if err != nil {
		return err
	}
	if req.Requester.ID != v.ID {
		return errForbidden
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		filter := bson.D{{Key: "status", Value: bson.D{{Key: "$in", Value: bson.A{model.StatusPending, model.StatusApproved}}}}}
		if err := s.changeRequest(ctx, req.ID, filter, ended(model.StatusCancelled, "")); err != nil {
			return err
		}
		return s.audit(ctx, requestEvent(byUser(actor, model.ActionRequestCancelled), req))
	})
}

// request reads a request that the actor may see.
func (s *Service) request(ctx context.Context, actor model.User, hex string) (viewer, model.Request, error) {
	id, err := objectID(hex)
	if err != nil {
		return viewer{}, model.Request{}, err
	}
	v, err := s.viewer(ctx, actor)
	if err != nil {
		return viewer{}, model.Request{}, err
	}
	req, err := findOne[model.Request](ctx, s.db.Collection(model.RequestCollection), id)
	if err == nil && !v.sees(req) {
		err = errNotFound
	}
	return v, req, err
}

// changeRequest changes a request only if it still matches the filter.
func (s *Service) changeRequest(ctx context.Context, id bson.ObjectID, filter, set bson.D) error {
	res, err := s.db.Collection(model.RequestCollection).UpdateOne(ctx,
		slices.Concat(bson.D{{Key: "_id", Value: id}}, filter), bson.D{{Key: "$set", Value: set}})
	if err != nil {
		return fmt.Errorf("change request %s: %w", id.Hex(), err)
	}
	if res.MatchedCount == 0 {
		return errRequestChanged
	}
	return nil
}

// atStep matches a request that waits after this many approvals.
func atStep(approvals int) bson.D {
	return bson.D{{Key: "status", Value: model.StatusPending}, {Key: "approvals", Value: bson.D{{Key: "$size", Value: approvals}}}}
}

// ended is the change that closes a request.
func ended(status, note string) bson.D {
	return bson.D{{Key: "status", Value: status}, {Key: "end_note", Value: note}, {Key: "waiting_for", Value: bson.A{}}}
}

func requestEvent(event model.AuditEvent, r model.Request) model.AuditEvent {
	event.Target, event.ClusterID = r.ID.Hex(), r.ClusterID
	return event
}
