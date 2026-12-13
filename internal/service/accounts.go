package service

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// Password accounts, for companies without SSO (design 5.1).

const (
	passwordIterations = 600_000 // OWASP for PBKDF2-HMAC-SHA256
	inviteLifetime     = 72 * time.Hour
	enrollLifetime     = 15 * time.Minute // after the first login of the first admin
	// hashAtOnce limits how many passwords are checked at the same time,
	// because each check costs CPU.
	hashAtOnce = 4
)

// commonPasswords are frequent passwords that are long enough to pass the
// length rule.
// shortcut: a short list; check a large breach list if users pick weak ones.
var commonPasswords = map[string]bool{
	"123456789012": true, "1234567890123": true, "123456123456": true, "111111111111": true,
	"000000000000": true, "123123123123": true, "012345678901": true, "1q2w3e4r5t6y": true,
	"passwordpassword": true, "password1234": true, "password12345": true, "password123456": true,
	"passw0rd1234": true, "qwertyuiop12": true, "qwertyuiop123": true, "qwerty123456": true,
	"qwertyqwerty": true, "asdfghjkl123": true, "1qaz2wsx3edc": true, "iloveyou1234": true,
	"welcome12345": true, "welcome123456": true, "letmein123456": true, "administrator": true,
	"administrator1": true, "admin1234567": true, "adminadminadmin": true, "changeme1234": true,
	"changeme12345": true, "football1234": true, "sunshine1234": true, "princess1234": true,
}

// PasswordLoginInput is the body of POST /api/auth/password. The code is empty
// only on the first login of the first admin.
type PasswordLoginInput struct {
	Email    string `json:"email" validate:"required,email,max=300"`
	Password string `json:"password" validate:"required,max=128"`
	Code     string `json:"code" validate:"omitempty,len=6,number"`
}

// PasswordLoginResult is a session, or a token to set a new password and
// connect an authenticator app first.
type PasswordLoginResult struct {
	Session NewSession `json:"-"`
	Enroll  string     `json:"enroll"`
}

// InviteInput is the body of POST /api/auth/invite.
type InviteInput struct {
	Token string `json:"token" validate:"required,max=100"`
}

// Enrollment is what an invited person needs to connect their app.
type Enrollment struct {
	Email string `json:"email"`
	NewAuthenticator
}

// AcceptInviteInput is the body of POST /api/auth/invite/accept.
type AcceptInviteInput struct {
	Token    string `json:"token" validate:"required,max=100"`
	Password string `json:"password" validate:"required,min=12,max=128"`
	Code     string `json:"code" validate:"required,len=6,number"`
}

// ChangePasswordInput is the body of PUT /api/me/password.
type ChangePasswordInput struct {
	OldPassword string `json:"old_password" validate:"required,max=128"`
	NewPassword string `json:"new_password" validate:"required,min=12,max=128"`
}

// InviteUserInput is the body of POST /api/users.
type InviteUserInput struct {
	Email string `json:"email" validate:"required,email,max=300"`
	Name  string `json:"name" validate:"required,max=100"`
}

// Invite is a one-time link, shown once. The token is after the "#", so no
// server log holds it.
type Invite struct {
	Link      string    `json:"link"`
	ExpiresAt time.Time `json:"expires_at"`
}

// SetUserEnabledInput is the body of PUT /api/users/{id}/enabled.
type SetUserEnabledInput struct {
	Enabled *bool `json:"enabled" validate:"required"`
}

// PreparePasswordLogin runs on every start. It turns the built-in provider on
// or off as LEASEGATE_PASSWORD_LOGIN says, and makes the first admin from
// LEASEGATE_ADMIN_EMAIL while setup is not finished.
func (s *Service) PreparePasswordLogin(ctx context.Context, on bool, adminEmail, adminPassword string) error {
	doc, err := findOne[model.IDP](ctx, s.db.Collection(model.IDPCollection), model.LocalIDP)
	exists := err == nil
	if err != nil && !errors.Is(err, errNotFound) {
		return err
	}
	setup, err := s.setup(ctx)
	if err != nil {
		return err
	}
	if !on {
		if !exists || !doc.Enabled {
			return nil
		}
		if setup.CompletedAt != nil {
			if err := s.needSSOAdmin(ctx); err != nil {
				return err
			}
		}
		return s.inTx(ctx, func(ctx context.Context) error {
			return s.disableIDP(ctx, model.AuditEvent{Actor: model.ActorSystem}, model.LocalIDP)
		})
	}
	if !exists || !doc.Enabled {
		err := s.inTx(ctx, func(ctx context.Context) error {
			_, err := s.db.Collection(model.IDPCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: model.LocalIDP}},
				bson.D{{Key: "$set", Value: bson.D{{Key: "name", Value: "Email and password"},
					{Key: "kind", Value: model.KindPassword}, {Key: "enabled", Value: true}, {Key: "updated_at", Value: s.now()}}}},
				options.UpdateOne().SetUpsert(true))
			if err != nil {
				return fmt.Errorf("turn password login on: %w", err)
			}
			return s.audit(ctx, model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionIDPEnabled, Target: model.LocalIDP})
		})
		if err != nil {
			return err
		}
	}
	if adminEmail == "" {
		return nil
	}
	if setup.CompletedAt != nil {
		s.log.WarnContext(ctx, "setup is finished: remove LEASEGATE_ADMIN_EMAIL and LEASEGATE_ADMIN_PASSWORD, they are ignored")
		return nil
	}
	salt, hash, err := s.hashPassword(ctx, adminPassword)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		user, err := s.insertAccount(ctx, adminEmail, "Admin", true,
			model.Password{Hash: hash, Salt: salt, Iterations: passwordIterations})
		if err != nil {
			return err
		}
		if err := s.finishSetup(ctx, user.ID); err != nil {
			return err
		}
		return s.audit(ctx, byUser(user, model.ActionSetupCompleted))
	})
}

// needSSOAdmin makes sure that turning password login off locks nobody out.
func (s *Service) needSSOAdmin(ctx context.Context) error {
	idps, err := s.findIDPs(ctx, bson.D{{Key: "enabled", Value: true}, {Key: "_id", Value: bson.D{{Key: "$ne", Value: model.LocalIDP}}}})
	if err != nil {
		return err
	}
	ids := make(bson.A, len(idps))
	for i, p := range idps {
		ids[i] = p.ID
	}
	n, err := s.db.Collection(model.UserCollection).CountDocuments(ctx,
		bson.D{{Key: "is_admin", Value: true}, {Key: "idp_id", Value: bson.D{{Key: "$in", Value: ids}}}})
	if err != nil {
		return fmt.Errorf("count SSO admins: %w", err)
	}
	if n == 0 {
		return errors.New("LEASEGATE_PASSWORD_LOGIN is off, but no admin can log in with SSO: " +
			"turn it on, add an identity provider and make one of its users admin")
	}
	return nil
}

// LoginWithPassword checks email, password and code. The answer is the same
// for an unknown user, a wrong password and a wrong code.
func (s *Service) LoginWithPassword(ctx context.Context, in PasswordLoginInput) (PasswordLoginResult, error) {
	var none PasswordLoginResult
	if err := s.passwordLoginOn(ctx); err != nil {
		return none, err
	}
	var user model.User
	var account model.Password
	err := s.db.Collection(model.UserCollection).FindOne(ctx,
		bson.D{{Key: "idp_id", Value: model.LocalIDP}, {Key: "subject", Value: strings.ToLower(in.Email)}}).Decode(&user)
	switch {
	case err == nil:
		if account, err = findOne[model.Password](ctx, s.db.Collection(model.PasswordCollection), user.ID); err != nil {
			return none, err
		}
	case !errors.Is(err, mongo.ErrNoDocuments):
		return none, fmt.Errorf("read password user: %w", err)
	}
	ok, err := s.checkPassword(ctx, account, in.Password)
	if err != nil {
		return none, err
	}
	if !ok || account.Off {
		return none, errBadLogin
	}
	app, err := s.authenticator(ctx, user.ID)
	if err != nil {
		return none, err
	}
	if app.Secret == nil {
		token, hash := newToken()
		_, err := s.db.Collection(model.PasswordCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: user.ID}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "invite_hash", Value: hash}, {Key: "invite_expires", Value: s.now().Add(enrollLifetime)}}}})
		if err != nil {
			return none, fmt.Errorf("save enroll token: %w", err)
		}
		return PasswordLoginResult{Enroll: token}, nil
	}
	if err := s.checkCode(ctx, user, in.Code); err != nil {
		var refused *Error
		if errors.As(err, &refused) {
			return none, errBadLogin
		}
		return none, err
	}
	var session NewSession
	err = s.inTx(ctx, func(ctx context.Context) error {
		// This write conflicts with an admin turning the account off or making a
		// new link at the same moment, so no session is left behind.
		res, err := s.db.Collection(model.PasswordCollection).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: user.ID}, {Key: "hash", Value: account.Hash}, {Key: "off", Value: false}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "used_at", Value: s.now()}}}})
		if err != nil {
			return fmt.Errorf("check password account: %w", err)
		}
		if res.MatchedCount == 0 {
			return errBadLogin
		}
		session, err = s.startPasswordSession(ctx, user)
		return err
	})
	return PasswordLoginResult{Session: session}, err
}

// OpenInvite starts the authenticator app of an invited person.
func (s *Service) OpenInvite(ctx context.Context, in InviteInput) (Enrollment, error) {
	_, user, err := s.invited(ctx, in.Token)
	if err != nil {
		return Enrollment{}, err
	}
	app, err := s.newAppKey(ctx, user)
	return Enrollment{Email: user.Email, NewAuthenticator: app}, err
}

// AcceptInvite sets the password, connects the app and logs in.
func (s *Service) AcceptInvite(ctx context.Context, in AcceptInviteInput) (NewSession, error) {
	account, user, err := s.invited(ctx, in.Token)
	if err != nil {
		return NewSession{}, err
	}
	// The first password of the first admin is in an env variable, so it must go.
	same, err := s.checkPassword(ctx, account, in.Password)
	if err != nil {
		return NewSession{}, err
	}
	if same || weakPassword(in.Password, user.Email) {
		return NewSession{}, errWeakPassword
	}
	app, err := s.authenticator(ctx, user.ID)
	if err != nil {
		return NewSession{}, err
	}
	if app.PendingSecret == nil {
		return NewSession{}, errInviteInvalid
	}
	step, ok, err := s.matchCode(user.ID, app.PendingSecret, in.Code, 0)
	if err != nil {
		return NewSession{}, err
	}
	if !ok {
		return NewSession{}, errCodeWrong
	}
	salt, hash, err := s.hashPassword(ctx, in.Password)
	if err != nil {
		return NewSession{}, err
	}
	var session NewSession
	err = s.inTx(ctx, func(ctx context.Context) error {
		res, err := s.db.Collection(model.PasswordCollection).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: user.ID}, {Key: "invite_hash", Value: account.InviteHash}, {Key: "off", Value: false}},
			bson.D{
				{Key: "$set", Value: passwordSet(salt, hash)},
				{Key: "$unset", Value: bson.D{{Key: "invite_hash", Value: ""}, {Key: "invite_expires", Value: ""}}},
			})
		if err != nil {
			return fmt.Errorf("set password: %w", err)
		}
		if res.MatchedCount == 0 {
			return errInviteInvalid
		}
		_, err = s.db.Collection(model.AuthenticatorCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: user.ID}},
			connectApp(app.PendingSecret, step))
		if err != nil {
			return fmt.Errorf("connect authenticator: %w", err)
		}
		if err := s.audit(ctx, byUser(user, model.ActionPasswordSet)); err != nil {
			return err
		}
		session, err = s.startPasswordSession(ctx, user)
		return err
	})
	return session, err
}

// ChangePassword needs the old password and ends all other sessions.
func (s *Service) ChangePassword(ctx context.Context, actor model.User, session string, in ChangePasswordInput) error {
	if actor.IDPID != model.LocalIDP || actor.Agent != nil {
		return errForbidden
	}
	account, err := findOne[model.Password](ctx, s.db.Collection(model.PasswordCollection), actor.ID)
	if err != nil {
		return err
	}
	ok, err := s.checkPassword(ctx, account, in.OldPassword)
	if err != nil {
		return err
	}
	if !ok {
		return errWrongPassword
	}
	if in.NewPassword == in.OldPassword || weakPassword(in.NewPassword, actor.Email) {
		return errWeakPassword
	}
	salt, hash, err := s.hashPassword(ctx, in.NewPassword)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		res, err := s.db.Collection(model.PasswordCollection).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: actor.ID}, {Key: "hash", Value: account.Hash}},
			bson.D{{Key: "$set", Value: passwordSet(salt, hash)}})
		if err != nil {
			return fmt.Errorf("change password: %w", err)
		}
		if res.MatchedCount == 0 {
			return errWrongPassword // changed at the same moment
		}
		_, err = s.db.Collection(model.SessionCollection).DeleteMany(ctx,
			bson.D{{Key: "user_id", Value: actor.ID}, {Key: "_id", Value: bson.D{{Key: "$ne", Value: tokenHash(session)}}}})
		if err != nil {
			return fmt.Errorf("end other sessions: %w", err)
		}
		return s.audit(ctx, byUser(actor, model.ActionUserPasswordChanged))
	})
}

// InviteUser adds a person and returns the link they set their password with.
func (s *Service) InviteUser(ctx context.Context, actor model.User, in InviteUserInput) (Invite, error) {
	if !actor.IsAdmin {
		return Invite{}, errForbidden
	}
	if err := s.passwordLoginOn(ctx); err != nil {
		return Invite{}, err
	}
	account, invite := s.newInvite()
	err := s.inTx(ctx, func(ctx context.Context) error {
		user, err := s.insertAccount(ctx, in.Email, in.Name, false, account)
		if err != nil {
			return err
		}
		event := byUser(actor, model.ActionUserInvited)
		event.Target, event.Details = user.ID.Hex(), userName(user)
		return s.audit(ctx, event)
	})
	return invite, err
}

// ResetLogin makes a new link for a person who lost their password or phone.
// It ends their sessions and agent keys.
func (s *Service) ResetLogin(ctx context.Context, actor model.User, id string) (Invite, error) {
	user, err := s.otherAccount(ctx, actor, id)
	if err != nil {
		return Invite{}, err
	}
	// A new link gives the account to whoever opens it: only the owner may make
	// one for somebody who sees the history.
	target, err := s.viewer(ctx, user)
	if err != nil {
		return Invite{}, err
	}
	if target.history {
		if err := s.checkOwner(ctx, actor); err != nil {
			return Invite{}, err
		}
	}
	return s.resetLogin(ctx, user, byUser(actor, model.ActionLoginReset))
}

// ResetAdminLogin is a server command for an admin who lost their password or
// phone, when no other admin can help (design 11.6).
func (s *Service) ResetAdminLogin(ctx context.Context, email string) (Invite, error) {
	if err := s.passwordLoginOn(ctx); err != nil {
		return Invite{}, err
	}
	var user model.User
	err := s.db.Collection(model.UserCollection).FindOne(ctx, bson.D{{Key: "idp_id", Value: model.LocalIDP},
		{Key: "subject", Value: strings.ToLower(email)}, {Key: "is_admin", Value: true}}).Decode(&user)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Invite{}, errNoSuchAdmin
	}
	if err != nil {
		return Invite{}, fmt.Errorf("read admin: %w", err)
	}
	return s.resetLogin(ctx, user, model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionLoginReset})
}

// resetLogin replaces the password and app of an account with a new link.
func (s *Service) resetLogin(ctx context.Context, user model.User, event model.AuditEvent) (Invite, error) {
	account, invite := s.newInvite()
	err := s.inTx(ctx, func(ctx context.Context) error {
		_, err := s.db.Collection(model.PasswordCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: user.ID}},
			bson.D{
				{Key: "$set", Value: bson.D{{Key: "invite_hash", Value: account.InviteHash}, {Key: "invite_expires", Value: account.InviteExpires}}},
				{Key: "$unset", Value: bson.D{{Key: "hash", Value: ""}, {Key: "salt", Value: ""}, {Key: "iterations", Value: ""}}},
			})
		if err != nil {
			return fmt.Errorf("reset password: %w", err)
		}
		if _, err := s.db.Collection(model.AuthenticatorCollection).DeleteOne(ctx, bson.D{{Key: "_id", Value: user.ID}}); err != nil {
			return fmt.Errorf("reset authenticator: %w", err)
		}
		if _, err := s.endLogins(ctx, bson.D{{Key: "user_id", Value: user.ID}}); err != nil {
			return err
		}
		event.Target, event.Details = user.ID.Hex(), userName(user)
		return s.audit(ctx, event)
	})
	return invite, err
}

// SetUserEnabled turns a password account on or off. Off ends the sessions,
// agent keys and temporary users of the person at once.
func (s *Service) SetUserEnabled(ctx context.Context, actor model.User, id string, in SetUserEnabledInput) error {
	user, err := s.otherAccount(ctx, actor, id)
	if err != nil {
		return err
	}
	if err := s.checkNotOwner(ctx, user.ID); err != nil {
		return err
	}
	err = s.inTx(ctx, func(ctx context.Context) error {
		_, err := s.db.Collection(model.PasswordCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: user.ID}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "off", Value: !*in.Enabled}}}})
		if err != nil {
			return fmt.Errorf("change account: %w", err)
		}
		action := model.ActionUserEnabled
		if !*in.Enabled {
			action = model.ActionUserDisabled
			if _, err := s.endLogins(ctx, bson.D{{Key: "user_id", Value: user.ID}}); err != nil {
				return err
			}
			if err := s.endAccess(ctx, bson.D{{Key: "requester.id", Value: user.ID}}, "The account was turned off."); err != nil {
				return err
			}
		}
		event := byUser(actor, action)
		event.Target, event.Details = id, userName(user)
		return s.audit(ctx, event)
	})
	if err != nil {
		return err
	}
	s.wakeRevoker()
	return nil
}

// otherAccount is a password account that an admin may change.
func (s *Service) otherAccount(ctx context.Context, actor model.User, id string) (model.User, error) {
	if !actor.IsAdmin {
		return model.User{}, errForbidden
	}
	if id == actor.ID.Hex() {
		return model.User{}, errOwnAccount
	}
	user, err := s.userByHex(ctx, id)
	if err == nil && user.IDPID != model.LocalIDP {
		err = errNotFound
	}
	return user, err
}

// insertAccount saves a new user of the built-in provider. Call it inside inTx.
func (s *Service) insertAccount(ctx context.Context, email, name string, admin bool, account model.Password) (model.User, error) {
	user := model.User{ID: bson.NewObjectID(), IDPID: model.LocalIDP, Subject: strings.ToLower(email),
		Email: strings.ToLower(email), Name: name, IsAdmin: admin, CreatedAt: s.now()}
	_, err := s.db.Collection(model.UserCollection).InsertOne(ctx, user)
	if mongo.IsDuplicateKeyError(err) {
		return user, errUserExists
	}
	if err != nil {
		return user, fmt.Errorf("save user: %w", err)
	}
	account.UserID = user.ID
	if _, err := s.db.Collection(model.PasswordCollection).InsertOne(ctx, account); err != nil {
		return user, fmt.Errorf("save password account: %w", err)
	}
	return user, nil
}

func (s *Service) newInvite() (model.Password, Invite) {
	token, hash := newToken()
	expires := s.now().Add(inviteLifetime)
	return model.Password{InviteHash: hash, InviteExpires: expires},
		Invite{Link: s.publicURL + "/invite#" + token, ExpiresAt: expires}
}

// invited finds the account of an invite token that can still be used.
func (s *Service) invited(ctx context.Context, token string) (model.Password, model.User, error) {
	var account model.Password
	if err := s.passwordLoginOn(ctx); err != nil {
		return account, model.User{}, err
	}
	err := s.db.Collection(model.PasswordCollection).FindOne(ctx, bson.D{
		{Key: "invite_hash", Value: tokenHash(token)}, {Key: "off", Value: false},
		{Key: "invite_expires", Value: bson.D{{Key: "$gt", Value: s.now()}}},
	}).Decode(&account)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return account, model.User{}, errInviteInvalid
	}
	if err != nil {
		return account, model.User{}, fmt.Errorf("read invite: %w", err)
	}
	user, err := s.user(ctx, account.UserID)
	return account, user, err
}

func (s *Service) passwordLoginOn(ctx context.Context) error {
	doc, err := findOne[model.IDP](ctx, s.db.Collection(model.IDPCollection), model.LocalIDP)
	if errors.Is(err, errNotFound) || err == nil && !doc.Enabled {
		return errPasswordLoginOff
	}
	return err
}

// startPasswordSession creates the session of a password login. Call it inside inTx.
func (s *Service) startPasswordSession(ctx context.Context, user model.User) (NewSession, error) {
	_, err := s.db.Collection(model.UserCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: user.ID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "last_login_at", Value: s.now()}}}})
	if err != nil {
		return NewSession{}, fmt.Errorf("save login time: %w", err)
	}
	return s.startSession(ctx, user)
}

// checkPassword compares a password with the account. An account without a
// password costs the same time, so nobody learns which emails exist.
func (s *Service) checkPassword(ctx context.Context, account model.Password, password string) (bool, error) {
	salt, iterations := account.Salt, account.Iterations
	if account.Hash == nil {
		salt, iterations = make([]byte, 16), passwordIterations
	}
	hash, err := s.pbkdf2(ctx, password, salt, iterations)
	return account.Hash != nil && subtle.ConstantTimeCompare(hash, account.Hash) == 1, err
}

func (s *Service) hashPassword(ctx context.Context, password string) (salt, hash []byte, err error) {
	salt = make([]byte, 16)
	_, _ = rand.Read(salt) // never fails, see crypto/rand
	hash, err = s.pbkdf2(ctx, password, salt, passwordIterations)
	return salt, hash, err
}

func (s *Service) pbkdf2(ctx context.Context, password string, salt []byte, iterations int) ([]byte, error) {
	select {
	case s.hashing <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.hashing }()
	hash, err := pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}
	return hash, nil
}

// passwordSet are the stored fields of a new password.
func passwordSet(salt, hash []byte) bson.D {
	return bson.D{{Key: "hash", Value: hash}, {Key: "salt", Value: salt}, {Key: "iterations", Value: passwordIterations}}
}

// weakPassword is true for a very common password, one repeated character or
// the email itself.
func weakPassword(password, email string) bool {
	p := strings.ToLower(password)
	return commonPasswords[p] || p == strings.ToLower(email) || strings.Trim(p, p[:1]) == ""
}
