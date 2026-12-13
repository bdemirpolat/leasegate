package service

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// UserView is a user as admins see them.
type UserView struct {
	Me
	IsOwner          bool `json:"is_owner"`
	HasAuthenticator bool `json:"has_authenticator"`
	// Off and Invited are set only for password accounts.
	Off     bool `json:"off"`
	Invited bool `json:"invited"` // no password yet
}

// SetAdminInput is the body of PUT /api/users/{id}/admin.
type SetAdminInput struct {
	IsAdmin *bool `json:"is_admin" validate:"required"`
}

// ListUsers returns everyone we know, for admins.
func (s *Service) ListUsers(ctx context.Context, actor model.User) ([]UserView, error) {
	if !actor.IsAdmin {
		return nil, errForbidden
	}
	users, err := find[model.User](ctx, s.db.Collection(model.UserCollection), bson.D{}, options.Find().SetSort(bson.D{{Key: "email", Value: 1}}))
	if err != nil {
		return nil, err
	}
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	has, err := s.usersWithApp(ctx)
	if err != nil {
		return nil, err
	}
	accounts, err := find[model.Password](ctx, s.db.Collection(model.PasswordCollection), bson.D{})
	if err != nil {
		return nil, err
	}
	account := map[bson.ObjectID]model.Password{}
	for _, a := range accounts {
		account[a.UserID] = a
	}
	views := make([]UserView, len(users))
	for i, u := range users {
		a, ok := account[u.ID]
		views[i] = UserView{Me: MeOf(u), IsOwner: u.ID == owner, HasAuthenticator: has[u.ID], Off: a.Off, Invited: ok && a.Hash == nil}
	}
	return views, nil
}

// SetAdmin makes a user an admin or a normal user. Nobody can change
// themselves, so there is always at least one admin.
func (s *Service) SetAdmin(ctx context.Context, actor model.User, id string, in SetAdminInput) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	if id == actor.ID.Hex() {
		return errOwnAccount
	}
	user, err := s.userByHex(ctx, id)
	if err != nil {
		return err
	}
	if err := s.checkNotOwner(ctx, user.ID); err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		_, err := s.db.Collection(model.UserCollection).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: user.ID}}, bson.D{{Key: "$set", Value: bson.D{{Key: "is_admin", Value: *in.IsAdmin}}}})
		if err != nil {
			return fmt.Errorf("change admin flag: %w", err)
		}
		event := byUser(actor, model.ActionAdminChanged)
		event.Target, event.Details = id, fmt.Sprintf("%s, admin: %t", userName(user), *in.IsAdmin)
		return s.audit(ctx, event)
	})
}

func (s *Service) user(ctx context.Context, id bson.ObjectID) (model.User, error) {
	return findOne[model.User](ctx, s.db.Collection(model.UserCollection), id)
}

func (s *Service) userByHex(ctx context.Context, hex string) (model.User, error) {
	id, err := objectID(hex)
	if err != nil {
		return model.User{}, err
	}
	return s.user(ctx, id)
}

func personOf(u model.User) model.Person {
	p := model.Person{ID: u.ID, IDPID: u.IDPID, Email: u.Email, Name: u.Name}
	if u.Agent != nil {
		p.AgentID, p.Agent = u.Agent.ID, u.Agent.Name
	}
	return p
}
