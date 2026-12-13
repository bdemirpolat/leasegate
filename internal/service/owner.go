package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// The owner is the one person who decides who sees the history (design 4.10).
// Other admins must not be able to remove them or to take their place.

// SaveOwnerInput is the body of PUT /api/settings/owner.
type SaveOwnerInput struct {
	UserID string `json:"user_id" validate:"required,max=24"`
}

// owner returns the ID of the owner, or the zero ID before there is one.
func (s *Service) owner(ctx context.Context) (bson.ObjectID, error) {
	doc, _, err := readSetting[model.Owner](ctx, s, model.OwnerID)
	return doc.UserID, err
}

// setOwner saves the owner. Call it inside inTx, with an audit event.
func (s *Service) setOwner(ctx context.Context, id bson.ObjectID) error {
	_, err := s.db.Collection(model.SettingsCollection).ReplaceOne(ctx, bson.D{{Key: "_id", Value: model.OwnerID}},
		model.Owner{ID: model.OwnerID, UserID: id}, options.Replace().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("save owner: %w", err)
	}
	return nil
}

// checkOwner refuses everybody but the owner, also their agents.
func (s *Service) checkOwner(ctx context.Context, actor model.User) error {
	owner, err := s.owner(ctx)
	if err != nil {
		return err
	}
	if actor.Agent != nil || actor.ID != owner {
		return errOwnerOnly
	}
	return nil
}

// checkNotOwner protects the owner from a change by somebody else.
func (s *Service) checkNotOwner(ctx context.Context, target bson.ObjectID) error {
	owner, err := s.owner(ctx)
	if err == nil && target == owner {
		err = errIsOwner
	}
	return err
}

// SaveOwner hands the role to another admin. The old owner stays an admin.
func (s *Service) SaveOwner(ctx context.Context, actor model.User, in SaveOwnerInput) error {
	if err := s.checkOwner(ctx, actor); err != nil {
		return err
	}
	user, err := s.userByHex(ctx, in.UserID)
	if err != nil {
		return err
	}
	if !user.IsAdmin {
		return errOwnerNotAdmin
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		if err := s.setOwner(ctx, user.ID); err != nil {
			return err
		}
		event := byUser(actor, model.ActionOwnerChanged)
		event.Target, event.Details = user.ID.Hex(), userName(user)
		return s.audit(ctx, event)
	})
}

// ResetOwner is a server command for when the owner is gone. The new owner
// must already be an admin.
func (s *Service) ResetOwner(ctx context.Context, email string) error {
	admins, err := find[model.User](ctx, s.db.Collection(model.UserCollection), bson.D{{Key: "is_admin", Value: true}})
	if err != nil {
		return err
	}
	var found []model.User
	for _, u := range admins {
		if strings.EqualFold(u.Email, email) || strings.EqualFold(u.Email+" "+u.IDPID, email) {
			found = append(found, u)
		}
	}
	switch len(found) {
	case 0:
		return errNoSuchAdmin
	case 1:
	default:
		return errors.New(`admins of two identity providers have this email: add the provider ID, like "EMAIL ID"`)
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		if err := s.setOwner(ctx, found[0].ID); err != nil {
			return err
		}
		return s.audit(ctx, model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionOwnerChanged,
			Target: found[0].ID.Hex(), Details: userName(found[0])})
	})
}

// adoptOwner makes the person who finished the setup of an older version the
// owner. It runs on every start and does nothing when there is an owner.
func (s *Service) adoptOwner(ctx context.Context) error {
	owner, err := s.owner(ctx)
	if err != nil || !owner.IsZero() {
		return err
	}
	var event model.AuditEvent
	err = s.db.Collection(model.AuditEventCollection).FindOne(ctx, bson.D{{Key: "action", Value: model.ActionSetupCompleted}},
		options.FindOne().SetSort(bson.D{{Key: "time", Value: 1}})).Decode(&event)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil // setup is not finished
	}
	if err != nil {
		return fmt.Errorf("find who finished the setup: %w", err)
	}
	user, err := s.userByHex(ctx, event.Actor)
	if errors.Is(err, errNotFound) {
		s.log.WarnContext(ctx, "no owner: the person who finished the setup is gone, run the set-owner command")
		return nil
	}
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		if err := s.setOwner(ctx, user.ID); err != nil {
			return err
		}
		return s.audit(ctx, model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionOwnerChanged,
			Target: user.ID.Hex(), Details: userName(user)})
	})
}
