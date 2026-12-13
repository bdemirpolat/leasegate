package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

const (
	agentKeyLifetime = 30 * 24 * time.Hour
	maxAgents        = 10
	agentKeyPrefix   = "lg_agent_" // so secret scanners can find a leaked key
)

// CreateAgentInput is the body of POST /api/me/agents.
type CreateAgentInput struct {
	Name     string `json:"name" validate:"required,max=40"`
	Approves bool   `json:"approves"` // may approve for the actor
}

// NewAgent is a new agent key. The token is shown once.
type NewAgent struct {
	model.Agent
	Token string `json:"token"`
}

// ListAgents returns the actor's agents.
func (s *Service) ListAgents(ctx context.Context, actor model.User) ([]model.Agent, error) {
	return find[model.Agent](ctx, s.db.Collection(model.AgentKeyCollection), bson.D{{Key: "user_id", Value: actor.ID}}, byName)
}

// CreateAgent makes a key for an agent of the actor. It needs a fresh login,
// because the key lives longer than a session.
func (s *Service) CreateAgent(ctx context.Context, actor model.User, in CreateAgentInput) (NewAgent, error) {
	if actor.Agent != nil {
		return NewAgent{}, errForbidden
	}
	if err := s.checkFreshLogin(actor); err != nil {
		return NewAgent{}, err
	}
	count, err := s.db.Collection(model.AgentKeyCollection).CountDocuments(ctx, bson.D{{Key: "user_id", Value: actor.ID}})
	if err != nil {
		return NewAgent{}, fmt.Errorf("count agents: %w", err)
	}
	// shortcut: two creates at once can pass the limit by one, it is only there
	// against broken scripts.
	if count >= maxAgents {
		return NewAgent{}, errTooManyAgents
	}
	token := agentKeyPrefix + rand.Text()
	now := s.now()
	agent := model.Agent{ID: bson.NewObjectID(), UserID: actor.ID, IDPID: actor.IDPID, Name: strings.TrimSpace(in.Name),
		TokenHash: tokenHash(token), CreatedAt: now, ExpiresAt: now.Add(agentKeyLifetime), Approves: in.Approves}
	err = s.inTx(ctx, func(ctx context.Context) error {
		_, err := s.db.Collection(model.AgentKeyCollection).InsertOne(ctx, agent)
		if mongo.IsDuplicateKeyError(err) {
			return errAgentExists
		}
		if err != nil {
			return fmt.Errorf("save agent: %w", err)
		}
		return s.audit(ctx, agentEvent(actor, model.ActionAgentCreated, agent))
	})
	if err != nil {
		return NewAgent{}, err
	}
	return NewAgent{Agent: agent, Token: token}, nil
}

// DeleteAgent removes a key and ends all access of the agent.
func (s *Service) DeleteAgent(ctx context.Context, actor model.User, id string) error {
	oid, err := objectID(id)
	if err != nil || actor.Agent != nil {
		return errNotFound
	}
	err = s.inTx(ctx, func(ctx context.Context) error {
		var agent model.Agent
		err := s.db.Collection(model.AgentKeyCollection).FindOneAndDelete(ctx,
			bson.D{{Key: "_id", Value: oid}, {Key: "user_id", Value: actor.ID}}).Decode(&agent)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return errNotFound
		}
		if err != nil {
			return fmt.Errorf("delete agent: %w", err)
		}
		if err := s.endAccess(ctx, bson.D{{Key: "requester.agent_id", Value: agent.ID}}, "The agent key was removed."); err != nil {
			return err
		}
		return s.audit(ctx, agentEvent(actor, model.ActionAgentRemoved, agent))
	})
	s.wakeRevoker()
	return err
}

// UserByAgentKey returns the owner of a key, with Agent set.
func (s *Service) UserByAgentKey(ctx context.Context, token string) (model.User, error) {
	agent, err := s.liveAgent(ctx, bson.D{{Key: "token_hash", Value: tokenHash(token)}})
	if err != nil {
		return model.User{}, err
	}
	user, err := s.user(ctx, agent.UserID)
	if errors.Is(err, errNotFound) {
		return model.User{}, ErrNotAuthenticated
	}
	user.Agent, user.IsAdmin = &agent, false
	return user, err
}

// liveAgent reads an agent whose key has not expired.
func (s *Service) liveAgent(ctx context.Context, filter bson.D) (model.Agent, error) {
	var agent model.Agent
	err := s.db.Collection(model.AgentKeyCollection).FindOne(ctx,
		append(filter, bson.E{Key: "expires_at", Value: bson.D{{Key: "$gt", Value: s.now()}}})).Decode(&agent)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return model.Agent{}, ErrNotAuthenticated
	}
	if err != nil {
		return model.Agent{}, fmt.Errorf("read agent: %w", err)
	}
	return agent, nil
}

func agentEvent(actor model.User, action string, a model.Agent) model.AuditEvent {
	event := byUser(actor, action)
	event.Target, event.Details = a.ID.Hex(), a.Name
	if a.Approves {
		event.Details += ", may approve"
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
