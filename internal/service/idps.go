package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/bdemirpolat/leasegate/internal/config"
	"github.com/bdemirpolat/leasegate/internal/identity"
	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
)

// CallbackPath + an IdP id is where that IdP sends the browser back after login.
const CallbackPath = "/api/auth/callback/"

const discoveryDeadline = 15 * time.Second

// AddIDPInput is the body of PUT /api/setup/idp and POST /api/idps. "local"
// is not a valid id, because local groups are shown as local/<name>.
type AddIDPInput struct {
	ID           string `json:"id" validate:"required,alphanum,lowercase,ne=local,max=30"`
	Name         string `json:"name" validate:"required,max=60"`
	Kind         string `json:"kind" validate:"required,oneof=entra google oidc"`
	TenantID     string `json:"tenant_id" validate:"required_if=Kind entra,omitempty,uuid"`
	Domain       string `json:"domain" validate:"required_if=Kind google,omitempty,fqdn"`
	Issuer       string `json:"issuer" validate:"required_if=Kind oidc,omitempty,url,max=500"`
	ClientID     string `json:"client_id" validate:"required,max=300"`
	ClientSecret string `json:"client_secret" validate:"required,max=1000"`
	// Google group sync only, both or neither.
	AdminEmail     string `json:"admin_email" validate:"required_with=ServiceAccount,omitempty,email,max=300"`
	ServiceAccount string `json:"service_account" validate:"required_with=AdminEmail,max=10000"`
}

// UpdateIDPInput is the body of PUT /api/idps/{id}. The other fields decide
// who the users are: if they could change, a user of the new IdP could get
// the account of an old user with the same subject.
type UpdateIDPInput struct {
	Name         string `json:"name" validate:"required,max=60"`
	ClientID     string `json:"client_id" validate:"required,max=300"`
	ClientSecret string `json:"client_secret" validate:"max=1000"` // empty: keep the old one
	// Google group sync only. Empty keeps the old value.
	AdminEmail     string `json:"admin_email" validate:"omitempty,email,max=300"`
	ServiceAccount string `json:"service_account" validate:"max=10000"`
}

// SetIDPEnabledInput is the body of PUT /api/idps/{id}/enabled.
type SetIDPEnabledInput struct {
	Enabled *bool `json:"enabled" validate:"required"`
}

// IDP is an identity provider as admins see it, without the client secret.
type IDP struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	TenantID string `json:"tenant_id,omitempty"`
	Domain   string `json:"domain,omitempty"`
	Issuer   string `json:"issuer,omitempty"`
	ClientID string `json:"client_id"`
	Enabled  bool   `json:"enabled"`

	AdminEmail string     `json:"admin_email,omitempty"`
	Syncs      bool       `json:"syncs"` // leasegate reads its groups in the background
	SyncedAt   *time.Time `json:"synced_at,omitempty"`
	SyncError  string     `json:"sync_error,omitempty"`
}

// cachedProvider is a loaded provider and the IdP version it was made from.
type cachedProvider struct {
	*identity.Provider
	updatedAt time.Time
}

// SetupIDP connects the first IdP. The caller has already checked the setup
// cookie. Saving again during setup replaces it, so a mistake leaves nothing.
func (s *Service) SetupIDP(ctx context.Context, in AddIDPInput) error {
	doc, err := s.newIDP(ctx, in)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		setup, err := s.setup(ctx)
		if err != nil {
			return err
		}
		if setup.CompletedAt != nil {
			return errSetupCompleted
		}
		// The built-in provider of password logins stays.
		others := bson.D{{Key: "_id", Value: bson.D{{Key: "$ne", Value: model.LocalIDP}}}}
		if _, err := s.db.Collection(model.IDPCollection).DeleteMany(ctx, others); err != nil {
			return fmt.Errorf("replace setup IdP: %w", err)
		}
		return s.insertIDP(ctx, model.AuditEvent{Actor: model.ActorSetup}, doc)
	})
}

// AddIDP connects one more IdP.
func (s *Service) AddIDP(ctx context.Context, actor model.User, in AddIDPInput) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	doc, err := s.newIDP(ctx, in)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context) error { return s.insertIDP(ctx, byUser(actor, ""), doc) })
}

// ListIDPs returns all IdPs, for admins.
func (s *Service) ListIDPs(ctx context.Context, actor model.User) ([]IDP, error) {
	if !actor.IsAdmin {
		return nil, errForbidden
	}
	docs, err := s.findIDPs(ctx, bson.D{})
	if err != nil {
		return nil, err
	}
	list := make([]IDP, len(docs))
	for i, d := range docs {
		list[i] = IDP{ID: d.ID, Name: d.Name, Kind: d.Kind, TenantID: d.TenantID, Domain: d.Domain,
			Issuer: d.Issuer, ClientID: d.ClientID, Enabled: d.Enabled, AdminEmail: d.AdminEmail,
			Syncs:    identity.Kind(d.Kind) == identity.KindEntra || d.ServiceAccount != nil,
			SyncedAt: d.SyncedAt, SyncError: d.SyncError}
	}
	return list, nil
}

// UpdateIDP changes the name or the client of an IdP.
func (s *Service) UpdateIDP(ctx context.Context, actor model.User, id string, in UpdateIDPInput) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	if id == model.LocalIDP {
		return errSetByServer
	}
	set := bson.D{{Key: "name", Value: in.Name}, {Key: "client_id", Value: in.ClientID}}
	if in.ClientSecret != "" {
		set = append(set, bson.E{Key: "client_secret", Value: s.box.Seal([]byte(in.ClientSecret), secret.IDPSecret, id)})
	}
	if in.AdminEmail != "" {
		set = append(set, bson.E{Key: "admin_email", Value: in.AdminEmail})
	}
	if in.ServiceAccount != "" {
		sealed, err := s.sealServiceAccount(in.ServiceAccount, id)
		if err != nil {
			return err
		}
		set = append(set, bson.E{Key: "service_account", Value: sealed})
	}
	set = append(set, bson.E{Key: "next_sync_at", Value: nil}) // try the new values soon
	return s.inTx(ctx, func(ctx context.Context) error {
		return s.changeIDP(ctx, byUser(actor, ""), id, model.ActionIDPChanged, set)
	})
}

func (s *Service) sealServiceAccount(key, idpID string) ([]byte, error) {
	if identity.CheckServiceAccount([]byte(key)) != nil {
		return nil, errServiceAccount
	}
	return s.box.Seal([]byte(key), secret.ServiceAccount, idpID), nil
}

// SetIDPEnabled turns logins with an IdP on or off. Turning it off also ends
// the sessions of its users.
func (s *Service) SetIDPEnabled(ctx context.Context, actor model.User, id string, in SetIDPEnabledInput) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	if id == model.LocalIDP {
		return errSetByServer
	}
	if !*in.Enabled && id == actor.IDPID {
		return errOwnIDP
	}
	if !*in.Enabled {
		owner, err := s.owner(ctx)
		if err != nil {
			return err
		}
		user, err := s.user(ctx, owner)
		if err != nil && !errors.Is(err, errNotFound) {
			return err
		}
		if err == nil && user.IDPID == id {
			return errOwnerIDP
		}
	}
	err := s.inTx(ctx, func(ctx context.Context) error {
		if *in.Enabled {
			return s.changeIDP(ctx, byUser(actor, ""), id, model.ActionIDPEnabled, bson.D{{Key: "enabled", Value: true}})
		}
		return s.disableIDP(ctx, byUser(actor, ""), id)
	})
	if err != nil {
		return err
	}
	s.wakeRevoker()
	return nil
}

// disableIDP turns an IdP off and ends everything its users have. Call it inside inTx.
func (s *Service) disableIDP(ctx context.Context, event model.AuditEvent, id string) error {
	if err := s.changeIDP(ctx, event, id, model.ActionIDPDisabled, bson.D{{Key: "enabled", Value: false}}); err != nil {
		return err
	}
	if _, err := s.endLogins(ctx, bson.D{{Key: "idp_id", Value: id}}); err != nil {
		return err
	}
	return s.endAccess(ctx, bson.D{{Key: "requester.idp_id", Value: id}}, "The identity provider was turned off.")
}

// newIDP checks the input and makes the document. It loads the IdP's
// discovery document, so a wrong issuer or tenant fails here and not at the
// first login.
func (s *Service) newIDP(ctx context.Context, in AddIDPInput) (model.IDP, error) {
	doc := model.IDP{
		ID: in.ID, Name: in.Name, Kind: in.Kind, ClientID: in.ClientID,
		ClientSecret: s.box.Seal([]byte(in.ClientSecret), secret.IDPSecret, in.ID), Enabled: true, UpdatedAt: s.now(),
	}
	switch identity.Kind(in.Kind) {
	case identity.KindEntra:
		doc.TenantID = in.TenantID
	case identity.KindGoogle:
		doc.Domain = in.Domain
		if in.ServiceAccount != "" {
			sealed, err := s.sealServiceAccount(in.ServiceAccount, in.ID)
			if err != nil {
				return model.IDP{}, err
			}
			doc.ServiceAccount, doc.AdminEmail = sealed, in.AdminEmail
		}
	case identity.KindOIDC:
		doc.Issuer = in.Issuer
	}
	issuer := identityConfig(doc).IssuerURL()
	if u, err := url.Parse(issuer); err != nil || !config.SafeURL(u) {
		return model.IDP{}, errIssuerNotSafe
	}
	if _, err := s.loadProvider(ctx, doc); err != nil {
		s.log.WarnContext(ctx, "IdP discovery failed", "issuer", issuer, "error", err)
		return model.IDP{}, &Error{Status: http.StatusBadRequest, Code: "idp_discovery_failed",
			Message: "Could not load the OpenID Connect settings from " + issuer + ". Check the tenant, domain or issuer."}
	}
	return doc, nil
}

// insertIDP saves a new IdP with its audit event. Call it inside inTx.
func (s *Service) insertIDP(ctx context.Context, event model.AuditEvent, doc model.IDP) error {
	_, err := s.db.Collection(model.IDPCollection).InsertOne(ctx, doc)
	if mongo.IsDuplicateKeyError(err) {
		return errIDPExists
	}
	if err != nil {
		return fmt.Errorf("save IdP: %w", err)
	}
	event.Action, event.Target = model.ActionIDPConfigured, doc.ID
	return s.audit(ctx, event)
}

// changeIDP updates an IdP with its audit event. Call it inside inTx.
func (s *Service) changeIDP(ctx context.Context, event model.AuditEvent, id, action string, set bson.D) error {
	set = append(set, bson.E{Key: "updated_at", Value: s.now()})
	res, err := s.db.Collection(model.IDPCollection).UpdateOne(ctx,
		bson.D{{Key: "_id", Value: id}}, bson.D{{Key: "$set", Value: set}})
	if err != nil {
		return fmt.Errorf("change IdP %s: %w", id, err)
	}
	if res.MatchedCount == 0 {
		return errIDPNotAvailable
	}
	event.Action, event.Target = action, id
	return s.audit(ctx, event)
}

func (s *Service) findIDPs(ctx context.Context, filter bson.D) ([]model.IDP, error) {
	return find[model.IDP](ctx, s.db.Collection(model.IDPCollection), filter, byName)
}

// provider returns an enabled IdP, ready for logins. Loaded providers are
// kept until the IdP document changes, also when another server changed it.
func (s *Service) provider(ctx context.Context, id string) (*identity.Provider, error) {
	var doc model.IDP
	err := s.db.Collection(model.IDPCollection).
		FindOne(ctx, bson.D{{Key: "_id", Value: id}, {Key: "enabled", Value: true},
			{Key: "kind", Value: bson.D{{Key: "$ne", Value: model.KindPassword}}}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, errIDPNotAvailable
	}
	if err != nil {
		return nil, fmt.Errorf("read IdP %s: %w", id, err)
	}
	s.providersMu.Lock()
	cached, ok := s.providers[id]
	s.providersMu.Unlock()
	if ok && cached.updatedAt.Equal(doc.UpdatedAt) {
		return cached.Provider, nil
	}
	// Not under the lock: one slow IdP must not block logins with the others.
	p, err := s.loadProvider(ctx, doc)
	if err != nil {
		return nil, err
	}
	s.providersMu.Lock()
	s.providers[id] = cachedProvider{Provider: p, updatedAt: doc.UpdatedAt}
	s.providersMu.Unlock()
	return p, nil
}

func (s *Service) loadProvider(ctx context.Context, doc model.IDP) (*identity.Provider, error) {
	cfg, err := s.idpConfig(doc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, discoveryDeadline)
	defer cancel()
	start := time.Now()
	p, err := identity.NewProvider(ctx, cfg)
	s.logCall(ctx, "idp discovery", start, err, "idp", doc.ID)
	return p, err
}

// idpConfig is the only function that opens the secrets of an IdP.
func (s *Service) idpConfig(doc model.IDP) (identity.Config, error) {
	cfg := identityConfig(doc)
	clientSecret, err := s.box.Open(doc.ClientSecret, secret.IDPSecret, doc.ID)
	if err != nil {
		return cfg, fmt.Errorf("decrypt IdP client secret (was LEASEGATE_SECRET_KEY changed?): %w", err)
	}
	cfg.ClientSecret = string(clientSecret)
	cfg.RedirectURL = s.redirectBase + doc.ID
	if doc.ServiceAccount != nil {
		cfg.ServiceAccount, err = s.box.Open(doc.ServiceAccount, secret.ServiceAccount, doc.ID)
		if err != nil {
			return cfg, fmt.Errorf("decrypt service account key: %w", err)
		}
	}
	return cfg, nil
}

// identityConfig has no secrets.
func identityConfig(doc model.IDP) identity.Config {
	return identity.Config{Kind: identity.Kind(doc.Kind), TenantID: doc.TenantID, Domain: doc.Domain, Issuer: doc.Issuer,
		ClientID: doc.ClientID, AdminEmail: doc.AdminEmail}
}
