package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/identity"
	"github.com/bdemirpolat/leasegate/internal/model"
)

const sessionLifetime = 12 * time.Hour

// FinishLoginInput carries the IdP redirect and the values kept from StartLogin.
type FinishLoginInput struct {
	IDPID      string
	Code       string
	Verifier   string
	Nonce      string
	SetupLogin bool // the browser proved it holds the setup token
}

// NewSession is a created login session. Token goes into the session cookie.
type NewSession struct {
	Token     string
	ExpiresAt time.Time
}

// Me is the logged-in user, as the web app sees it.
type Me struct {
	ID      string `json:"id"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	IsAdmin bool   `json:"is_admin"`
	IDPID   string `json:"idp_id"`
}

// MeOf returns the web app's view of a user.
func MeOf(u model.User) Me {
	return Me{ID: u.ID.Hex(), Email: u.Email, Name: u.Name, IsAdmin: u.IsAdmin, IDPID: u.IDPID}
}

// StartLogin begins a login with one IdP. While setup is not finished, only
// the browser that holds the setup token may log in, so nobody else can
// become admin.
func (s *Service) StartLogin(ctx context.Context, idpID string, setupLogin bool) (identity.Login, error) {
	setup, err := s.setup(ctx)
	if err != nil {
		return identity.Login{}, err
	}
	if setup.CompletedAt == nil && !setupLogin {
		return identity.Login{}, errSetupInProgress
	}
	p, err := s.provider(ctx, idpID)
	if err != nil {
		return identity.Login{}, err
	}
	return p.Start(), nil
}

// FinishLogin checks the IdP's answer, saves the user and creates a session.
// The first login during setup makes the user an admin and finishes setup.
func (s *Service) FinishLogin(ctx context.Context, in FinishLoginInput) (NewSession, error) {
	p, err := s.provider(ctx, in.IDPID)
	if err != nil {
		return NewSession{}, err
	}
	start := time.Now()
	idpUser, err := p.Finish(ctx, in.Code, in.Verifier, in.Nonce)
	s.logCall(ctx, "idp token", start, err, "idp", in.IDPID)
	if errors.Is(err, identity.ErrNotAllowed) {
		s.log.WarnContext(ctx, "login not allowed", "error", err)
		return NewSession{}, errLoginNotAllowed
	}
	if err != nil {
		return NewSession{}, fmt.Errorf("finish login: %w", err)
	}

	now := s.now()
	var session NewSession
	err = s.inTx(ctx, func(ctx context.Context) error {
		setup, err := s.setup(ctx)
		if err != nil {
			return err
		}
		makeAdmin := setup.CompletedAt == nil
		if makeAdmin && !in.SetupLogin {
			return errSetupInProgress
		}

		// This write also conflicts with disabling the IdP at the same moment,
		// so no session can be left behind after its sessions were ended.
		res, err := s.db.Collection(model.IDPCollection).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: in.IDPID}, {Key: "enabled", Value: true}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "last_login_at", Value: now}}}})
		if err != nil {
			return fmt.Errorf("check IdP: %w", err)
		}
		if res.MatchedCount == 0 {
			return errIDPNotAvailable
		}

		set := bson.D{{Key: "email", Value: idpUser.Email}, {Key: "name", Value: idpUser.Name}, {Key: "last_login_at", Value: now}}
		onInsert := bson.D{{Key: "idp_id", Value: in.IDPID}, {Key: "subject", Value: idpUser.Subject}, {Key: "created_at", Value: now}}
		if makeAdmin {
			set = append(set, bson.E{Key: "is_admin", Value: true})
		} else {
			onInsert = append(onInsert, bson.E{Key: "is_admin", Value: false})
		}
		var user model.User
		err = s.db.Collection(model.UserCollection).FindOneAndUpdate(ctx,
			bson.D{{Key: "idp_id", Value: in.IDPID}, {Key: "subject", Value: idpUser.Subject}},
			bson.D{{Key: "$set", Value: set}, {Key: "$setOnInsert", Value: onInsert}},
			options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&user)
		if err != nil {
			return fmt.Errorf("save user: %w", err)
		}
		if p.SendsGroups() {
			if err := s.setGroups(ctx, user, idpUser.Groups); err != nil {
				return err
			}
		}

		if makeAdmin {
			if err := s.finishSetup(ctx, user.ID); err != nil {
				return err
			}
			if err := s.audit(ctx, byUser(user, model.ActionSetupCompleted)); err != nil {
				return err
			}
		}

		session, err = s.startSession(ctx, user)
		return err
	})
	if err != nil {
		return NewSession{}, err
	}
	return session, nil
}

// startSession creates a login session with its audit event. Call it inside inTx.
func (s *Service) startSession(ctx context.Context, user model.User) (NewSession, error) {
	token, hash := newToken()
	now := s.now()
	expires := now.Add(sessionLifetime)
	session := model.Session{ID: hash, UserID: user.ID, IDPID: user.IDPID, CreatedAt: now, ExpiresAt: expires}
	if _, err := s.db.Collection(model.SessionCollection).InsertOne(ctx, session); err != nil {
		return NewSession{}, fmt.Errorf("save session: %w", err)
	}
	event := byUser(user, model.ActionLogin)
	event.Target = user.IDPID
	return NewSession{Token: token, ExpiresAt: expires}, s.audit(ctx, event)
}

// endLogins ends the sessions and agent keys that match, and returns how many
// sessions ended. Call it inside inTx.
func (s *Service) endLogins(ctx context.Context, filter bson.D) (sessions int64, err error) {
	res, err := s.db.Collection(model.SessionCollection).DeleteMany(ctx, filter)
	if err != nil {
		return 0, fmt.Errorf("end sessions: %w", err)
	}
	if _, err := s.db.Collection(model.AgentKeyCollection).DeleteMany(ctx, filter); err != nil {
		return 0, fmt.Errorf("end agent keys: %w", err)
	}
	return res.DeletedCount, nil
}

// UserBySession returns the user of a session cookie value.
func (s *Service) UserBySession(ctx context.Context, token string) (model.User, error) {
	var session model.Session
	err := s.db.Collection(model.SessionCollection).FindOne(ctx, bson.D{
		{Key: "_id", Value: tokenHash(token)},
		{Key: "expires_at", Value: bson.D{{Key: "$gt", Value: s.now()}}}, // the TTL index deletes late
	}).Decode(&session)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return model.User{}, ErrNotAuthenticated
	}
	if err != nil {
		return model.User{}, fmt.Errorf("read session: %w", err)
	}
	user, err := s.user(ctx, session.UserID)
	if errors.Is(err, errNotFound) {
		return model.User{}, ErrNotAuthenticated
	}
	user.LoggedInAt = session.CreatedAt
	return user, err
}

// Logout ends a session. An unknown session is not an error.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.inTx(ctx, func(ctx context.Context) error {
		var session model.Session
		err := s.db.Collection(model.SessionCollection).FindOneAndDelete(ctx, bson.D{{Key: "_id", Value: tokenHash(token)}}).Decode(&session)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("delete session: %w", err)
		}
		user, err := s.user(ctx, session.UserID)
		if err != nil {
			return err
		}
		return s.audit(ctx, byUser(user, model.ActionLogout))
	})
}
