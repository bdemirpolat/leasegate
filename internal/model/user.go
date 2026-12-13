package model

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// UserCollection holds everyone who has logged in, and the people that group
// sync found in an IdP.
const UserCollection = "users"

// User is a person of an IdP. LastLoginAt is zero until the first login.
type User struct {
	ID          bson.ObjectID `bson:"_id,omitempty"`
	IDPID       string        `bson:"idp_id"`
	Subject     string        `bson:"subject"` // stable ID at the IdP
	Email       string        `bson:"email"`
	Name        string        `bson:"name"`
	IsAdmin     bool          `bson:"is_admin"`
	CreatedAt   time.Time     `bson:"created_at"`
	LastLoginAt time.Time     `bson:"last_login_at"`
	LoggedInAt  time.Time     `bson:"-"` // start of the current session; set by UserBySession
	Agent       *Agent        `bson:"-"` // set when an agent acts for the user
}

// SessionCollection holds login sessions. A TTL index removes expired ones.
const SessionCollection = "sessions"

// Session is one logged-in browser.
type Session struct {
	ID        []byte        `bson:"_id"` // SHA-256 of the cookie value
	UserID    bson.ObjectID `bson:"user_id"`
	IDPID     string        `bson:"idp_id"` // to end all sessions of an IdP
	CreatedAt time.Time     `bson:"created_at"`
	ExpiresAt time.Time     `bson:"expires_at"`
}
