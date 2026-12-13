package model

import (
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// LocalIDP is the IdP id of local groups.
const LocalIDP = "local"

// GroupCollection holds IdP groups and local groups.
const GroupCollection = "groups"

// Group is a set of users. Its ID is "<idp id>/<group id at the IdP>", so two
// IdPs can have groups with the same name.
type Group struct {
	ID    string `bson:"_id"`
	IDPID string `bson:"idp_id"` // or LocalIDP
	Name  string `bson:"name"`
	// Members are user ids at the IdP. In local groups they are our own user ids.
	Members []string `bson:"members"`
}

// ClusterCollection holds the MongoDB deployments that leasegate manages.
const ClusterCollection = "clusters"

// Cluster is one managed MongoDB deployment.
type Cluster struct {
	ID          string   `bson:"_id"` // short id chosen by the admin
	Name        string   `bson:"name"`
	URI         []byte   `bson:"uri" json:"-"`                // admin connection string, sealed with secret.Box
	NextURI     []byte   `bson:"next_uri,omitempty" json:"-"` // sealed; set while the admin password changes
	AllowedIDPs []string `bson:"allowed_idps"`
	Managers    []string `bson:"managers"`         // group ids
	NoTLS       bool     `bson:"no_tls,omitempty"` // an admin allowed a connection without TLS
	Kind        string   `bson:"kind,omitempty"`   // "" (self-hosted) or ClusterAtlas
	// QueriesOnly: no temporary users. URI is then a user that can only read,
	// WriteURI (optional) one that can write, and leasegate runs approved
	// queries with them. Ask Limited, not this field.
	QueriesOnly bool   `bson:"queries_only,omitempty"`
	WriteURI    []byte `bson:"write_uri,omitempty" json:"-"` // sealed
	// Private are the fields agents never read.
	Private []PrivateFields `bson:"private,omitempty"`
	// Sensitive are "db.collection" or "db.*" that agents never approve.
	Sensitive []string `bson:"sensitive,omitempty"`
	// RequirePerson: agents alone cannot complete an approval.
	RequirePerson bool `bson:"require_person,omitempty"`
}

// PrivateFields are the fields of one collection that agents never read.
type PrivateFields struct {
	Collection string   `bson:"collection" json:"collection" validate:"required,max=200"` // "db.collection"
	Fields     []string `bson:"fields" json:"fields" validate:"required,min=1,max=100,dive,max=200"`
}

// PrivateFieldsOf are the private fields of a collection, "db.collection".
func (c Cluster) PrivateFieldsOf(collection string) []string {
	for _, p := range c.Private {
		if p.Collection == collection {
			return p.Fields
		}
	}
	return nil
}

// PrivateIn reports whether a database has a collection with private fields.
func (c Cluster) PrivateIn(db string) bool {
	return slices.ContainsFunc(c.Private, func(p PrivateFields) bool { return strings.HasPrefix(p.Collection, db+".") })
}

// ClusterAtlas is the Kind of MongoDB Atlas clusters.
const ClusterAtlas = "atlas"

// Limited reports whether the cluster has no temporary users, only queries:
// the admin gave no admin user, or it is Atlas, which allows none.
func (c Cluster) Limited() bool { return c.QueriesOnly || c.Kind == ClusterAtlas }

// Covers reports whether one of the resources, "db.collection" or "db.*",
// includes want, a "db.collection".
func Covers(resources []string, want string) bool {
	db, collection, _ := strings.Cut(want, ".")
	return slices.ContainsFunc(resources, func(r string) bool {
		return r == want || r == db+".*" && !strings.HasPrefix(collection, "system.")
	})
}

// PolicyCollection holds the access policies.
const PolicyCollection = "policies"

// Access levels. Write includes read.
const (
	AccessRead  = "read"
	AccessWrite = "write"
)

// Policy says who can ask for what in one cluster, and who must approve.
type Policy struct {
	ID         bson.ObjectID `bson:"_id,omitempty"`
	ClusterID  string        `bson:"cluster_id"`
	Name       string        `bson:"name"`
	Requesters []string      `bson:"requesters"` // group ids
	Resources  []string      `bson:"resources"`  // "db.collection" or "db.*"
	Access     string        `bson:"access"`
	MaxMinutes int           `bson:"max_minutes"`
	Steps      []PolicyStep  `bson:"steps"`
	// Agents says who uses the policy: "" people, else agents, and how.
	Agents string `bson:"agents,omitempty"`
	// Queries: people send one exact query to approve, and get no user.
	Queries bool `bson:"queries,omitempty"`
	// MaxWriteDocuments is how much one write of an agent in query mode may
	// change. 0: the default, see WriteLimit.
	MaxWriteDocuments int `bson:"max_write_documents,omitempty"`
	// What an agent in query mode may read per request. 0: see ReadLimit.
	MaxReadDocuments int `bson:"max_read_documents,omitempty"`
	MaxReadMB        int `bson:"max_read_mb,omitempty"`
}

// ReadLimit is how much an agent may read through leasegate with one request.
func (p Policy) ReadLimit() (documents, mb int) {
	documents, mb = p.MaxReadDocuments, p.MaxReadMB
	if documents == 0 {
		documents = 1000
	}
	if mb == 0 {
		mb = 5
	}
	return documents, mb
}

// WriteLimit is the most documents one write of an agent may change.
func (p Policy) WriteLimit() int {
	if p.MaxWriteDocuments == 0 {
		return 100
	}
	return p.MaxWriteDocuments
}

// Mode is the Request.Mode of this policy.
func (p Policy) Mode() string {
	if p.Queries {
		return AgentQuery
	}
	return p.Agents
}

// How agents use a policy.
const (
	AgentCredential = "credential" // the agent gets a temporary user
	AgentQuery      = "query"      // no user: leasegate runs the queries, also for people
)

// PolicyStep is one approval. Steps run in order.
type PolicyStep struct {
	Approvers   []string `bson:"approvers" json:"approvers" validate:"required,min=1,max=20,unique,dive,max=200"` // group ids
	RequireCode bool     `bson:"require_code" json:"require_code"`
	// AllowAgents lets agents of the approvers approve this step. Never a step
	// with a code: the code shows that a person is there.
	AllowAgents bool `bson:"allow_agents,omitempty" json:"allow_agents"`
}

// RequestCollection holds access requests.
const RequestCollection = "requests"

// Request statuses.
const (
	StatusPending   = "pending"
	StatusApproved  = "approved" // the requester has not taken the access yet
	StatusActive    = "active"   // a temporary user exists
	StatusExpired   = "expired"
	StatusRevoked   = "revoked"
	StatusRejected  = "rejected"
	StatusCancelled = "cancelled"
	StatusDone      = "done" // the one approved query of a person ran
)

// Person is a user as they were when they did something.
type Person struct {
	ID    bson.ObjectID `bson:"id" json:"id"`
	IDPID string        `bson:"idp_id" json:"idp_id"`
	Email string        `bson:"email" json:"email"`
	Name  string        `bson:"name" json:"name"`
	// AgentID and Agent are set when an agent of this person did it.
	AgentID bson.ObjectID `bson:"agent_id,omitempty" json:"agent_id,omitzero"`
	Agent   string        `bson:"agent,omitempty" json:"agent,omitempty"`
}

// Request is one ask for temporary access.
type Request struct {
	ID         bson.ObjectID `bson:"_id,omitempty"`
	Requester  Person        `bson:"requester"`
	ClusterID  string        `bson:"cluster_id"`
	PolicyID   bson.ObjectID `bson:"policy_id"`
	PolicyName string        `bson:"policy_name"`
	Resources  []string      `bson:"resources"`
	Access     string        `bson:"access"`
	Mode       string        `bson:"mode,omitempty"` // Agents of the policy
	Minutes    int           `bson:"minutes"`
	Reason     string        `bson:"reason"`
	Status     string        `bson:"status"`
	// Steps is a copy from the policy, so a later change never removes a step.
	Steps          []PolicyStep   `bson:"steps"`
	Approvals      []Approval     `bson:"approvals"`
	WaitingFor     []string       `bson:"waiting_for"` // approvers of the current step
	CreatedAt      time.Time      `bson:"created_at"`
	ApprovedAt     *time.Time     `bson:"approved_at,omitempty"`
	ExpiresAt      *time.Time     `bson:"expires_at,omitempty"` // of the temporary user
	EndNote        string         `bson:"end_note,omitempty"`   // why it was rejected, cancelled or revoked
	IdempotencyKey string         `bson:"idempotency_key,omitempty"`
	Query          *ExactQuery    `bson:"query,omitempty"`          // of a person: what was approved
	ResultUntil    *time.Time     `bson:"result_until,omitempty"`   // of the kept result of Query
	GrantID        *bson.ObjectID `bson:"grant_id,omitempty"`       // latest grant, serializes concurrent grant changes
	LastQuery      *bson.ObjectID `bson:"last_query,omitempty"`     // changed by every query, so a revoke at the same moment wins
	ReadDocuments  int64          `bson:"read_documents,omitempty"` // by the queries of an agent
	ReadBytes      int64          `bson:"read_bytes,omitempty"`
}

// Approval is one approved step.
type Approval struct {
	By          Person    `bson:"by" json:"by"`
	Time        time.Time `bson:"time" json:"time"`
	CodeChecked bool      `bson:"code_checked" json:"code_checked"`
}

// GrantCollection holds the temporary users.
const GrantCollection = "grants"

// Grant is a temporary MongoDB user. It is saved before the user is created,
// so a crash in between can never leave a user that nobody removes.
type Grant struct {
	ID        bson.ObjectID `bson:"_id"`
	RequestID bson.ObjectID `bson:"request_id"`
	ClusterID string        `bson:"cluster_id"`
	Username  string        `bson:"username"`
	ExpiresAt time.Time     `bson:"expires_at"` // an early revoke sets it to now
	RemovedAt *time.Time    `bson:"removed_at"` // null until the user is gone from the cluster
	EndStatus string        `bson:"end_status"` // status of the request after the end
	// FailedAt is when removing the user first failed. It makes the audit log
	// say so once, not at every retry.
	FailedAt *time.Time `bson:"failed_at,omitempty"`
	// NoUser: the grant only ends a request at its time, nothing is on the cluster.
	NoUser bool `bson:"no_user,omitempty"`
}

// AuthenticatorCollection holds the authenticator apps of users.
const AuthenticatorCollection = "authenticators"

// Authenticator is the app that makes a user's 6-digit codes.
type Authenticator struct {
	UserID        bson.ObjectID `bson:"_id"`
	Secret        []byte        `bson:"secret,omitempty" json:"-"`         // sealed
	PendingSecret []byte        `bson:"pending_secret,omitempty" json:"-"` // sealed, until the first right code
	LastStep      int64         `bson:"last_step"`                         // time step of the last used code
	Tries         int           `bson:"tries"`                             // since the last right code
	LockedUntil   time.Time     `bson:"locked_until"`
}

// NotificationCollection holds in-app notifications.
const NotificationCollection = "notifications"

// Notification tells a user that something happened with a request or their
// account.
type Notification struct {
	ID        bson.ObjectID `bson:"_id,omitempty" json:"id"`
	UserID    bson.ObjectID `bson:"user_id" json:"-"`
	RequestID bson.ObjectID `bson:"request_id,omitempty" json:"request_id,omitzero"` // none: about the account
	Text      string        `bson:"text" json:"text"`
	Read      bool          `bson:"read" json:"read"`
	CreatedAt time.Time     `bson:"created_at" json:"created_at"`
	Email     *EmailState   `bson:"email,omitempty" json:"-"` // none: no email
}

// States of the email of a notification.
const (
	EmailWaiting = "waiting"
	EmailSent    = "sent"
	EmailFailed  = "failed"
)

// EmailState says how far the email of a notification is.
type EmailState struct {
	State  string    `bson:"state"`
	Tries  int       `bson:"tries"`
	NextAt time.Time `bson:"next_at"`
}

// EmailID is the _id of the mail settings in SettingsCollection.
const EmailID = "email"

// Email is how leasegate reaches the mail server.
type Email struct {
	ID       string `bson:"_id"`
	Host     string `bson:"host"`
	Port     int    `bson:"port"`
	TLS      string `bson:"tls"`
	Username string `bson:"username,omitempty"`
	Password []byte `bson:"password,omitempty" json:"-"` // sealed
	From     string `bson:"from"`
}

// AgentKeyCollection holds the keys of agents.
const AgentKeyCollection = "agent_keys"

// Agent is one agent of a user. It logs in with a key that is stored only as a
// hash.
type Agent struct {
	ID        bson.ObjectID `bson:"_id" json:"id"`
	UserID    bson.ObjectID `bson:"user_id" json:"-"`
	IDPID     string        `bson:"idp_id" json:"-"` // to end all keys of an IdP
	Name      string        `bson:"name" json:"name"`
	TokenHash []byte        `bson:"token_hash" json:"-"`
	CreatedAt time.Time     `bson:"created_at" json:"created_at"`
	ExpiresAt time.Time     `bson:"expires_at" json:"expires_at"`
	// Approves lets the agent approve where the owner may and the policy step
	// allows agents. The owner chooses it for each key.
	Approves bool `bson:"approves,omitempty" json:"approves"`
}

// QueryCollection holds the queries that agents sent through leasegate.
const QueryCollection = "queries"

// Query statuses.
const (
	QueryPending  = "pending" // a write that waits for a person
	QueryRunning  = "running" // a write that started; it never runs again
	QueryDone     = "done"
	QueryFailed   = "failed"
	QueryRejected = "rejected"
)

// ExactQuery is the query of a request of a person. It runs once, as written.
type ExactQuery struct {
	Operation  string `bson:"operation" json:"operation"`
	Database   string `bson:"database" json:"database"`
	Collection string `bson:"collection" json:"collection"`
	Text       string `bson:"text" json:"text"` // the query as JSON
}

// Query is one query that leasegate ran or was asked to run. Results are never stored.
type Query struct {
	ID         bson.ObjectID `bson:"_id" json:"id"`
	RequestID  bson.ObjectID `bson:"request_id" json:"-"`
	ClusterID  string        `bson:"cluster_id" json:"-"` // of the request, for the history
	Time       time.Time     `bson:"time" json:"time"`
	Operation  string        `bson:"operation" json:"operation"`
	Database   string        `bson:"database" json:"database"`
	Collection string        `bson:"collection" json:"collection"`
	Text       string        `bson:"text" json:"text"` // the query as JSON
	Status     string        `bson:"status" json:"status"`
	Matched    int64         `bson:"matched" json:"matched"` // of a write, before it ran
	// IDs are the documents a waiting updateMany or deleteMany may change.
	// Deleted with the decision.
	IDs []bson.RawValue `bson:"ids,omitempty" json:"-"`
	// AgentID and Read add up what an agent read, over all its requests.
	AgentID   bson.ObjectID `bson:"agent_id,omitempty" json:"-"`
	Read      int64         `bson:"read,omitempty" json:"-"`
	Documents int64         `bson:"documents" json:"documents"` // returned or changed
	Error     string        `bson:"error,omitempty" json:"error,omitempty"`
	DecidedBy *Person       `bson:"decided_by,omitempty" json:"decided_by,omitempty"`
}

// ResultCollection holds the results of approved queries, for a short time.
const ResultCollection = "query_results"

// QueryResult is what a query returned, sealed. Only who asked reads it.
type QueryResult struct {
	RequestID bson.ObjectID `bson:"_id"`
	Data      []byte        `bson:"data" json:"-"`
	ExpiresAt time.Time     `bson:"expires_at"` // the TTL index deletes it then
}

// TimeZoneID is the settings document of TimeZone.
const TimeZoneID = "time_zone"

// TimeZone is the zone the web app shows times in, for everybody.
type TimeZone struct {
	ID   string `bson:"_id"`
	Name string `bson:"name"` // IANA name, like "Europe/Istanbul"
}

// OwnerID is the settings document of Owner.
const OwnerID = "owner"

// Owner is the one person who decides who sees the history.
type Owner struct {
	ID     string        `bson:"_id"`
	UserID bson.ObjectID `bson:"user_id"`
}

// HistoryViewersID is the settings document of HistoryViewers.
const HistoryViewersID = "history_viewers"

// HistoryViewers are who may see the whole history, besides admins.
type HistoryViewers struct {
	ID     string   `bson:"_id" json:"-"`
	Groups []string `bson:"groups" json:"groups"` // group ids
	Users  []string `bson:"users" json:"users"`   // user ids
}

// ResultsID is the settings document that says how long results are kept.
const ResultsID = "results"

// ResultsKept is that document.
type ResultsKept struct {
	ID      string `bson:"_id"`
	Minutes int    `bson:"minutes"`
}
