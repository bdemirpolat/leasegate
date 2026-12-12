package model

import "time"

// IDPCollection holds the connected identity providers.
const IDPCollection = "idps"

// IDP is one login connection. Users and groups belong to it, so the fields
// that say who its users are (kind, tenant, domain, issuer) never change.
type IDP struct {
	ID           string     `bson:"_id"` // short id chosen by the admin, part of the redirect URI
	Name         string     `bson:"name"`
	Kind         string     `bson:"kind"`
	TenantID     string     `bson:"tenant_id,omitempty"`
	Domain       string     `bson:"domain,omitempty"`
	Issuer       string     `bson:"issuer,omitempty"`
	ClientID     string     `bson:"client_id"`
	ClientSecret []byte     `bson:"client_secret" json:"-"` // sealed with secret.Box
	Enabled      bool       `bson:"enabled"`
	UpdatedAt    time.Time  `bson:"updated_at"`
	LastLoginAt  *time.Time `bson:"last_login_at,omitempty"`
	// Google group sync only.
	AdminEmail     string `bson:"admin_email,omitempty"`
	ServiceAccount []byte `bson:"service_account,omitempty" json:"-"` // sealed
	// Group sync (Entra ID and Google). These do not change updated_at.
	NextSyncAt *time.Time `bson:"next_sync_at,omitempty"`
	SyncedAt   *time.Time `bson:"synced_at,omitempty"` // last sync that worked
	SyncError  string     `bson:"sync_error,omitempty"`
}
