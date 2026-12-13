package model

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// AuditEventCollection holds the audit log. Code only ever inserts into it.
const AuditEventCollection = "audit_events"

// Actors that are not users.
const (
	ActorSystem = "system" // the server itself, for example on start
	ActorSetup  = "setup"  // someone using the setup token
	ActorRepair = "repair" // someone using an IdP repair token
)

// Audit actions.
const (
	ActionSetupTokenCreated   = "setup_token_created"
	ActionSetupTokenRejected  = "setup_token_rejected"
	ActionIDPConfigured       = "idp_configured"
	ActionIDPChanged          = "idp_changed"
	ActionIDPEnabled          = "idp_enabled"
	ActionIDPDisabled         = "idp_disabled"
	ActionSetupCompleted      = "setup_completed"
	ActionClusterSaved        = "cluster_saved"
	ActionPasswordChanged     = "cluster_password_changed"
	ActionPrivateFieldsSaved  = "private_fields_saved"
	ActionAgentGuardsSaved    = "agent_guards_saved"
	ActionPolicySaved         = "policy_saved"
	ActionPolicyDeleted       = "policy_deleted"
	ActionGroupSaved          = "group_saved"
	ActionAdminChanged        = "admin_changed"
	ActionRequestCreated      = "request_created"
	ActionRequestApproved     = "request_approved"
	ActionRequestRejected     = "request_rejected"
	ActionRequestCancelled    = "request_cancelled"
	ActionGrantCreated        = "grant_created"
	ActionGrantReplaced       = "grant_replaced"
	ActionGrantFailed         = "grant_failed"
	ActionGrantEnded          = "grant_ended"
	ActionRevokeFailed        = "revoke_failed"
	ActionCodeWrong           = "code_wrong"
	ActionCodeLocked          = "code_locked"
	ActionCodeAppConnected    = "authenticator_connected"
	ActionCodeAppReset        = "authenticator_reset"
	ActionLogin               = "login"
	ActionLogout              = "logout"
	ActionSecretKeyChanged    = "secret_key_changed"
	ActionRepairTokenCreated  = "repair_token_created"
	ActionDebugChanged        = "debug_changed"
	ActionResultsChanged      = "results_changed"
	ActionRepairRejected      = "repair_token_rejected"
	ActionEmailChanged        = "email_settings_changed"
	ActionGroupsSynced        = "groups_synced"
	ActionUserGone            = "user_removed_at_idp"
	ActionAgentCreated        = "agent_created"
	ActionAgentRemoved        = "agent_removed"
	ActionQueryRun            = "query_run"
	ActionQueryProposed       = "query_proposed"
	ActionQueryApproved       = "query_approved"
	ActionMonitoringChanged   = "monitoring_changed"
	ActionUserInvited         = "user_invited"
	ActionLoginReset          = "login_reset"
	ActionPasswordSet         = "password_set"
	ActionUserPasswordChanged = "user_password_changed"
	ActionUserEnabled         = "user_enabled"
	ActionUserDisabled        = "user_disabled"
	ActionQueryRejected       = "query_rejected"
	ActionHistoryViewers      = "history_viewers_changed"
	ActionTimeZone            = "time_zone_changed"
	ActionOwnerChanged        = "owner_changed"
)

// AuditEvent is one entry of the audit log.
type AuditEvent struct {
	ID        bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Time      time.Time     `bson:"time" json:"time"`
	Actor     string        `bson:"actor" json:"actor"` // user id, or one of the actors above
	ActorName string        `bson:"actor_name,omitempty" json:"actor_name"`
	Action    string        `bson:"action" json:"action"`
	ClusterID string        `bson:"cluster_id,omitempty" json:"cluster_id"`
	Details   string        `bson:"details,omitempty" json:"details"` // plain text, never a secret
	Target    string        `bson:"target,omitempty" json:"target"`   // id of what was changed or used
}
