package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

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
	if s.now().Sub(actor.LoggedInAt) > freshLogin {
		return NewAgent{}, errLoginAgain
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
	hash := sha256.Sum256([]byte(token))
	now := s.now()
	agent := model.Agent{ID: bson.NewObjectID(), UserID: actor.ID, IDPID: actor.IDPID, Name: strings.TrimSpace(in.Name),
		TokenHash: hash[:], CreatedAt: now, ExpiresAt: now.Add(agentKeyLifetime), Approves: in.Approves}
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
	oid, err := bson.ObjectIDFromHex(id)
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
	hash := sha256.Sum256([]byte(token))
	agent, err := s.liveAgent(ctx, bson.D{{Key: "token_hash", Value: hash[:]}})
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
