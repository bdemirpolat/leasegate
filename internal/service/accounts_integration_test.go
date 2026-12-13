//go:build integration

package service

import (
	"encoding/base32"
	"errors"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// Login without SSO: the first admin from the env variables, an invited
// person, a lost password, a turned off account and turning it all off.
func TestPasswordLogin(t *testing.T) {
	svc := newTestService(t)
	ctx := t.Context()
	now := time.Now()
	svc.now = func() time.Time { return now }
	// Each code works once, so every login uses a later one.
	code := func(secret string) string {
		key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
		if err != nil {
			t.Fatal(err)
		}
		now = now.Add(codePeriod * time.Second)
		return codeAt(key, now.Unix()/codePeriod)
	}
	login := func(email, password, c string) (PasswordLoginResult, error) {
		return svc.LoginWithPassword(ctx, PasswordLoginInput{Email: email, Password: password, Code: c})
	}
	mustFail := func(email, password, c string) {
		t.Helper()
		if _, err := login(email, password, c); !errors.Is(err, errBadLogin) {
			t.Fatalf("login(%s) error = %v, want errBadLogin", email, err)
		}
	}
	accept := func(token, password string) (string, NewSession) {
		t.Helper()
		app, err := svc.OpenInvite(ctx, InviteInput{Token: token})
		if err != nil {
			t.Fatalf("OpenInvite() error = %v", err)
		}
		session, err := svc.AcceptInvite(ctx, AcceptInviteInput{Token: token, Password: password, Code: code(app.Secret)})
		if err != nil {
			t.Fatalf("AcceptInvite() error = %v", err)
		}
		return app.Secret, session
	}
	userOf := func(s NewSession) model.User {
		t.Helper()
		u, err := svc.UserBySession(ctx, s.Token)
		if err != nil {
			t.Fatalf("UserBySession() error = %v", err)
		}
		return u
	}
	linkToken := func(i Invite) string { _, token, _ := strings.Cut(i.Link, "/invite#"); return token }

	const first = "first-password-from-env"
	if err := svc.PreparePasswordLogin(ctx, true, "Admin@Example.com", first); err != nil {
		t.Fatalf("PreparePasswordLogin() error = %v", err)
	}
	if token, err := svc.PrepareSetup(ctx); err != nil || token != "" {
		t.Fatalf("PrepareSetup() = %q, %v; want no setup token", token, err)
	}
	status, err := svc.GetSetupStatus(ctx)
	if err != nil || !status.Completed || !status.PasswordLogin || len(status.IDPs) != 0 {
		t.Fatalf("GetSetupStatus() = %+v, %v", status, err)
	}

	mustFail("admin@example.com", "wrong-password-x", "")
	mustFail("nobody@example.com", first, "")
	res, err := login("admin@example.com", first, "")
	if err != nil || res.Enroll == "" || res.Session.Token != "" {
		t.Fatalf("first login = %+v, %v; want only an enroll token", res, err)
	}
	if _, err := svc.AcceptInvite(ctx, AcceptInviteInput{Token: res.Enroll, Password: first, Code: "000000"}); !errors.Is(err, errWeakPassword) {
		t.Fatalf("keeping the env password: error = %v, want errWeakPassword", err)
	}
	adminApp, session := accept(res.Enroll, "a much better password")
	admin := userOf(session)
	if !admin.IsAdmin || admin.IDPID != model.LocalIDP {
		t.Fatalf("first admin = %+v", admin)
	}
	if _, err := svc.OpenInvite(ctx, InviteInput{Token: res.Enroll}); !errors.Is(err, errInviteInvalid) {
		t.Fatalf("used token: error = %v, want errInviteInvalid", err)
	}
	mustFail("admin@example.com", first, "")
	mustFail("admin@example.com", "a much better password", "") // the code is needed now
	if _, err := login("ADMIN@example.com", "a much better password", code(adminApp)); err != nil {
		t.Fatalf("admin login error = %v", err)
	}

	// The only admin lost the phone. Nobody can reset their own account, so a
	// server command makes the link.
	if _, err := svc.ResetLogin(ctx, admin, admin.ID.Hex()); !errors.Is(err, errOwnAccount) {
		t.Fatalf("resetting the own account: error = %v", err)
	}
	if _, err := svc.ResetAdminLogin(ctx, "nobody@example.com"); !errors.Is(err, errNoSuchAdmin) {
		t.Fatalf("ResetAdminLogin(unknown) error = %v", err)
	}
	link, err := svc.ResetAdminLogin(ctx, "ADMIN@example.com")
	if err != nil {
		t.Fatalf("ResetAdminLogin() error = %v", err)
	}
	if _, err := svc.UserBySession(ctx, session.Token); !errors.Is(err, ErrNotAuthenticated) {
		t.Fatalf("session after ResetAdminLogin(): error = %v", err)
	}
	mustFail("admin@example.com", "a much better password", code(adminApp))
	adminApp, session = accept(linkToken(link), "a much better password")

	invite, err := svc.InviteUser(ctx, admin, InviteUserInput{Email: "dev@example.com", Name: "Dev"})
	if err != nil {
		t.Fatalf("InviteUser() error = %v", err)
	}
	if _, err := svc.InviteUser(ctx, admin, InviteUserInput{Email: "DEV@example.com", Name: "Dev"}); !errors.Is(err, errUserExists) {
		t.Fatalf("second invite of one email: error = %v", err)
	}
	_, devSession := accept(linkToken(invite), "developer pass phrase")
	dev := userOf(devSession)
	if dev.IsAdmin {
		t.Fatal("an invited person must not be admin")
	}
	if _, err := svc.ResetAdminLogin(ctx, dev.Email); !errors.Is(err, errNoSuchAdmin) {
		t.Fatalf("ResetAdminLogin(not an admin) error = %v", err)
	}
	if _, err := svc.InviteUser(ctx, dev, InviteUserInput{Email: "x@example.com", Name: "X"}); !errors.Is(err, errForbidden) {
		t.Fatalf("invite by a normal user: error = %v", err)
	}
	if err := svc.ResetAuthenticator(ctx, admin, dev.ID.Hex()); !errors.Is(err, errUseNewLink) {
		t.Fatalf("ResetAuthenticator() error = %v, want errUseNewLink", err)
	}

	// Changing the password keeps this session and ends the others.
	change := ChangePasswordInput{OldPassword: "not the old one!", NewPassword: "another pass phrase"}
	if err := svc.ChangePassword(ctx, dev, devSession.Token, change); !errors.Is(err, errWrongPassword) {
		t.Fatalf("ChangePassword() with a wrong password: error = %v", err)
	}
	if err := svc.ChangePassword(ctx, dev, "some other session", ChangePasswordInput{
		OldPassword: "developer pass phrase", NewPassword: "another pass phrase"}); err != nil {
		t.Fatalf("ChangePassword() error = %v", err)
	}
	if _, err := svc.UserBySession(ctx, devSession.Token); !errors.Is(err, ErrNotAuthenticated) {
		t.Fatalf("other session after a password change: error = %v", err)
	}

	// A new link resets the password and the app.
	again, err := svc.ResetLogin(ctx, admin, dev.ID.Hex())
	if err != nil {
		t.Fatalf("ResetLogin() error = %v", err)
	}
	mustFail("dev@example.com", "another pass phrase", "000000")
	devApp, devSession := accept(linkToken(again), "a third pass phrase")

	off, on := false, true
	if err := svc.SetUserEnabled(ctx, admin, admin.ID.Hex(), SetUserEnabledInput{Enabled: &off}); !errors.Is(err, errOwnAccount) {
		t.Fatalf("turning off the own account: error = %v", err)
	}
	if err := svc.SetUserEnabled(ctx, admin, dev.ID.Hex(), SetUserEnabledInput{Enabled: &off}); err != nil {
		t.Fatalf("SetUserEnabled(false) error = %v", err)
	}
	if _, err := svc.UserBySession(ctx, devSession.Token); !errors.Is(err, ErrNotAuthenticated) {
		t.Fatalf("session of a turned off account: error = %v", err)
	}
	mustFail("dev@example.com", "a third pass phrase", code(devApp))
	if err := svc.SetUserEnabled(ctx, admin, dev.ID.Hex(), SetUserEnabledInput{Enabled: &on}); err != nil {
		t.Fatalf("SetUserEnabled(true) error = %v", err)
	}
	if _, err := login("dev@example.com", "a third pass phrase", code(devApp)); err != nil {
		t.Fatalf("login after turning on: error = %v", err)
	}

	// Without an SSO admin, turning password login off would lock everyone out.
	if err := svc.PreparePasswordLogin(ctx, false, "", ""); err == nil {
		t.Fatal("PreparePasswordLogin(false) without an SSO admin must fail")
	}
	if _, err := svc.db.Collection(model.IDPCollection).InsertOne(ctx, model.IDP{ID: "sso", Kind: "oidc", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.db.Collection(model.UserCollection).InsertOne(ctx,
		bson.D{{Key: "idp_id", Value: "sso"}, {Key: "subject", Value: "boss"}, {Key: "is_admin", Value: true}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.PreparePasswordLogin(ctx, false, "", ""); err != nil {
		t.Fatalf("PreparePasswordLogin(false) error = %v", err)
	}
	if _, err := svc.UserBySession(ctx, session.Token); !errors.Is(err, ErrNotAuthenticated) {
		t.Fatalf("password session after turning it off: error = %v", err)
	}
	if _, err := login("admin@example.com", "a much better password", code(adminApp)); !errors.Is(err, errPasswordLoginOff) {
		t.Fatalf("login while off: error = %v", err)
	}
}
