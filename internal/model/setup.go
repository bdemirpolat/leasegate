// Package model holds the documents stored in the metadata database.
package model

import "time"

// SettingsCollection holds one document per settings area.
const SettingsCollection = "settings"

// SetupID is the _id of the Setup document in SettingsCollection.
const SetupID = "setup"

// RepairID is the _id of the one-time IdP repair token in SettingsCollection.
const RepairID = "repair"

// Setup tracks the first-run setup (design.md section 4.1).
type Setup struct {
	ID string `bson:"_id"`
	// TokenHash is the SHA-256 of the current one-time setup token.
	TokenHash []byte `bson:"token_hash,omitempty"`
	// CompletedAt is set when the first admin has logged in.
	CompletedAt *time.Time `bson:"completed_at,omitempty"`
}

// DebugID is the _id of the debug mode in SettingsCollection.
const DebugID = "debug"

// Debug holds until when debug logging is on. The zero time means off.
type Debug struct {
	ID    string    `bson:"_id"`
	Until time.Time `bson:"until"`
}
