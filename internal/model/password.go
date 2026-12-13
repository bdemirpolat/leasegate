package model

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// PasswordCollection holds the password accounts (design 5.1). Their users
// belong to the built-in provider LocalIDP.
const PasswordCollection = "passwords"

// KindPassword is the kind of the built-in provider.
const KindPassword = "password"

// Password is the login data of one password account.
type Password struct {
	UserID     bson.ObjectID `bson:"_id"`
	Hash       []byte        `bson:"hash,omitempty" json:"-"` // PBKDF2; nil until an invite is accepted
	Salt       []byte        `bson:"salt,omitempty" json:"-"`
	Iterations int           `bson:"iterations,omitempty"`
	// InviteHash is the SHA-256 of the one-time token that sets a new
	// password and authenticator app.
	InviteHash    []byte    `bson:"invite_hash,omitempty" json:"-"`
	InviteExpires time.Time `bson:"invite_expires,omitempty"`
	Off           bool      `bson:"off"` // turned off by an admin
}
