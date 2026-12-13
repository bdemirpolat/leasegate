package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 and all authenticator apps use HMAC-SHA1
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
)

const (
	codePeriod   = 30 // seconds
	maxCodeTries = 5
	codeLockTime = 15 * time.Minute
	// freshLogin: connecting an app needs a new login, so somebody with a
	// stolen session cannot connect their own phone.
	freshLogin = 10 * time.Minute
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// CodeInput is a 6-digit code. Where a code is not always needed it may be empty.
type CodeInput struct {
	Code string `json:"code" validate:"omitempty,len=6,number"`
}

// NewAuthenticator is shown once, to add the key to an authenticator app.
type NewAuthenticator struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"` // otpauth://, the content of the QR code
}

// AuthenticatorStatus tells a user if their app is connected.
type AuthenticatorStatus struct {
	Connected bool `json:"connected"`
}

// usersWithApp are the users who have a connected app.
func (s *Service) usersWithApp(ctx context.Context) (map[bson.ObjectID]bool, error) {
	apps, err := find[model.Authenticator](ctx, s.db.Collection(model.AuthenticatorCollection),
		bson.D{{Key: "secret", Value: bson.D{{Key: "$exists", Value: true}}}})
	if err != nil {
		return nil, err
	}
	has := map[bson.ObjectID]bool{}
	for _, a := range apps {
		has[a.UserID] = true
	}
	return has, nil
}

// connectApp makes the new key of an app the one in use.
func connectApp(key []byte, step int64) bson.D {
	return bson.D{
		{Key: "$set", Value: bson.D{{Key: "secret", Value: key}, {Key: "last_step", Value: step}, {Key: "tries", Value: 0}}},
		{Key: "$unset", Value: bson.D{{Key: "pending_secret", Value: ""}}},
	}
}

// checkFreshLogin asks for a new login before something that lasts longer than
// a session.
func (s *Service) checkFreshLogin(actor model.User) error {
	if s.now().Sub(actor.LoggedInAt) > freshLogin {
		return errLoginAgain
	}
	return nil
}

// GetAuthenticator reports if the actor has a connected app.
func (s *Service) GetAuthenticator(ctx context.Context, actor model.User) (AuthenticatorStatus, error) {
	app, err := s.authenticator(ctx, actor.ID)
	return AuthenticatorStatus{Connected: app.Secret != nil}, err
}

// StartAuthenticator makes a new key. It is used only after
// ConfirmAuthenticator. Replacing a connected app needs a code from it.
func (s *Service) StartAuthenticator(ctx context.Context, actor model.User, in CodeInput) (NewAuthenticator, error) {
	if err := s.checkFreshLogin(actor); err != nil {
		return NewAuthenticator{}, err
	}
	app, err := s.authenticator(ctx, actor.ID)
	if err != nil {
		return NewAuthenticator{}, err
	}
	if app.Secret != nil {
		if err := s.checkCode(ctx, actor, in.Code); err != nil {
			return NewAuthenticator{}, err
		}
	}
	return s.newAppKey(ctx, actor)
}

// newAppKey makes a key that is used only after one right code from it.
func (s *Service) newAppKey(ctx context.Context, user model.User) (NewAuthenticator, error) {
	key := make([]byte, 20)
	_, _ = rand.Read(key) // never fails, see crypto/rand
	_, err := s.db.Collection(model.AuthenticatorCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: user.ID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "pending_secret", Value: s.box.Seal(key, secret.Authenticator, user.ID.Hex())}}}},
		options.UpdateOne().SetUpsert(true))
	if err != nil {
		return NewAuthenticator{}, fmt.Errorf("save new authenticator key: %w", err)
	}
	secret := base32NoPad.EncodeToString(key)
	return NewAuthenticator{Secret: secret, URI: "otpauth://totp/" + url.PathEscape("leasegate:"+user.Email) +
		"?" + url.Values{"secret": {secret}, "issuer": {"leasegate"}}.Encode()}, nil
}

// ConfirmAuthenticator connects the app after one right code from it.
func (s *Service) ConfirmAuthenticator(ctx context.Context, actor model.User, in CodeInput) error {
	if err := s.checkFreshLogin(actor); err != nil {
		return err
	}
	app, err := s.authenticator(ctx, actor.ID)
	if err != nil {
		return err
	}
	if app.PendingSecret == nil {
		return errNoAuthenticator
	}
	step, ok, err := s.matchCode(app.UserID, app.PendingSecret, in.Code, 0)
	if err != nil {
		return err
	}
	if !ok {
		return errCodeWrong
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		res, err := s.db.Collection(model.AuthenticatorCollection).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: actor.ID}, {Key: "pending_secret", Value: app.PendingSecret}},
			connectApp(app.PendingSecret, step))
		if err != nil {
			return fmt.Errorf("connect authenticator: %w", err)
		}
		if res.MatchedCount == 0 {
			return errCodeWrong // another key was started meanwhile
		}
		err = s.notify(ctx, bson.NilObjectID, "An authenticator app was connected to your account. If this was not you, tell your leasegate admin now.", actor.ID)
		if err != nil {
			return err
		}
		return s.audit(ctx, byUser(actor, model.ActionCodeAppConnected))
	})
}

// ResetAuthenticator removes the app of a user who lost their phone.
func (s *Service) ResetAuthenticator(ctx context.Context, actor model.User, id string) error {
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
	if user.IDPID == model.LocalIDP {
		return errUseNewLink // without an app, their password alone would be enough
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		if _, err := s.db.Collection(model.AuthenticatorCollection).DeleteOne(ctx, bson.D{{Key: "_id", Value: user.ID}}); err != nil {
			return fmt.Errorf("reset authenticator: %w", err)
		}
		if err := s.notify(ctx, bson.NilObjectID, "An admin removed your authenticator app. You can connect a new one on your profile.", user.ID); err != nil {
			return err
		}
		event := byUser(actor, model.ActionCodeAppReset)
		event.Target, event.Details = id, userName(user)
		return s.audit(ctx, event)
	})
}

// checkCode accepts each code of the user's app once. Every try is counted
// before the code is compared, so many tries at once cannot pass the limit.
func (s *Service) checkCode(ctx context.Context, user model.User, code string) error {
	if code == "" {
		return errCodeRequired
	}
	apps := s.db.Collection(model.AuthenticatorCollection)
	notLocked := bson.D{{Key: "_id", Value: user.ID}, {Key: "secret", Value: bson.D{{Key: "$exists", Value: true}}},
		{Key: "locked_until", Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$gt", Value: s.now()}}}}}}
	var app model.Authenticator
	err := apps.FindOneAndUpdate(ctx, notLocked, bson.D{{Key: "$inc", Value: bson.D{{Key: "tries", Value: 1}}}},
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&app)
	if errors.Is(err, mongo.ErrNoDocuments) {
		if app, err := s.authenticator(ctx, user.ID); err != nil || app.Secret == nil {
			return errors.Join(err, errNoAuthenticator)
		}
		return errCodeLocked
	}
	if err != nil {
		return fmt.Errorf("count code try: %w", err)
	}
	if app.Tries > maxCodeTries {
		return errCodeLocked
	}

	step, ok, err := s.matchCode(user.ID, app.Secret, code, app.LastStep)
	if err != nil {
		return err
	}
	if ok {
		res, err := apps.UpdateOne(ctx, bson.D{{Key: "_id", Value: user.ID}, {Key: "last_step", Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$gte", Value: step}}}}}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "last_step", Value: step}, {Key: "tries", Value: 0}}}})
		if err != nil {
			return fmt.Errorf("use code: %w", err)
		}
		if res.MatchedCount == 1 {
			return nil
		}
	}
	if app.Tries < maxCodeTries {
		return errors.Join(s.audit(ctx, byUser(user, model.ActionCodeWrong)), errCodeWrong)
	}
	_, err = apps.UpdateOne(ctx, bson.D{{Key: "_id", Value: user.ID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "locked_until", Value: s.now().Add(codeLockTime)}, {Key: "tries", Value: 0}}}})
	if err != nil {
		return fmt.Errorf("lock codes: %w", err)
	}
	return errors.Join(s.audit(ctx, byUser(user, model.ActionCodeLocked)), errCodeLocked)
}

// matchCode returns the time step of a code. It accepts the current step and
// one before and after it, but none up to lastStep: those are used.
func (s *Service) matchCode(userID bson.ObjectID, sealed []byte, code string, lastStep int64) (int64, bool, error) {
	key, err := s.box.Open(sealed, secret.Authenticator, userID.Hex())
	if err != nil {
		return 0, false, fmt.Errorf("decrypt authenticator key: %w", err)
	}
	now := s.now().Unix() / codePeriod
	for step := max(now-1, lastStep+1); step <= now+1; step++ {
		if hmac.Equal([]byte(codeAt(key, step)), []byte(code)) {
			return step, true, nil
		}
	}
	return 0, false, nil
}

// codeAt is the 6-digit code of a time step (RFC 6238).
func codeAt(key []byte, step int64) string {
	mac := hmac.New(sha1.New, key)
	_ = binary.Write(mac, binary.BigEndian, step) // a hash never fails to write
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0xf
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[offset:])&0x7fffffff%1_000_000)
}

// authenticator returns the zero value when the user never connected an app.
func (s *Service) authenticator(ctx context.Context, userID bson.ObjectID) (model.Authenticator, error) {
	app, err := findOne[model.Authenticator](ctx, s.db.Collection(model.AuthenticatorCollection), userID)
	if errors.Is(err, errNotFound) {
		return model.Authenticator{}, nil
	}
	return app, err
}
