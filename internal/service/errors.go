package service

import "net/http"

// Error is an expected problem the user can act on. The API sends Status,
// Code and Message to the client; any other error becomes a 500.
type Error struct {
	Status  int    // HTTP status
	Code    string // stable snake_case; the web app translates by this code
	Message string // English, safe to show
}

func (e *Error) Error() string { return e.Message }

var (
	errSetupCompleted = &Error{Status: http.StatusConflict,
		Code: "setup_completed", Message: "Setup is already finished."}
	errInvalidSetupToken = &Error{Status: http.StatusForbidden,
		Code: "invalid_setup_token", Message: "The setup token is not valid. Use the token from the latest server log."}
	errInvalidRepairToken = &Error{Status: http.StatusForbidden,
		Code: "invalid_repair_token", Message: "The repair token is not valid or too old. Make a new one on the server."}
	errSetupInProgress = &Error{Status: http.StatusForbidden,
		Code: "setup_in_progress", Message: "Setup is not finished. Finish it with the setup token first."}
	errOTelEndpoint = &Error{Status: http.StatusBadRequest,
		Code: "otel_endpoint", Message: "Use an https address. http works only for an address inside your private network."}
	errOTelNothing = &Error{Status: http.StatusBadRequest,
		Code: "otel_nothing", Message: "Choose metrics, traces or both."}
	errOTelHeaders = &Error{Status: http.StatusBadRequest,
		Code: "otel_headers", Message: "Write one header on each line, like Authorization: your-key."}
	errOTelHeadersAgain = &Error{Status: http.StatusBadRequest,
		Code: "otel_headers_again", Message: "The address changed. Enter the headers again, or remove them."}
	errOTelTest = &Error{Status: http.StatusBadGateway,
		Code: "otel_test_failed", Message: "The collector did not accept the test data. The server log says why."}
	errAgentStepCode = &Error{Status: http.StatusBadRequest,
		Code: "agent_step_code", Message: "A step can ask for a 6-digit code or let agents approve, not both."}
	errPrivateUser = &Error{Status: http.StatusConflict,
		Code: "private_fields_user", Message: "This database has private fields, so agents get no temporary user on it. Use queries through leasegate."}
	errPrivateWrite = &Error{Status: http.StatusForbidden,
		Code: "private_fields_write", Message: "Agents cannot write to a collection with private fields."}
	errPrivateName = &Error{Status: http.StatusBadRequest,
		Code: "private_fields_name", Message: "Write each collection once, as database.collection, and field names like email or profile.phone."}
	errReadLimit = &Error{Status: http.StatusConflict,
		Code: "read_limit_reached", Message: "This request has no reading left. Ask for access again."}
	errWriteNeedsPerson = &Error{Status: http.StatusForbidden,
		Code: "write_needs_person", Message: "Only a person can approve a write."}
	errWriteLimit = &Error{Status: http.StatusConflict,
		Code: "write_limit", Message: "This write changes more documents than the policy allows now. Reject it."}
	errBadLogin = &Error{Status: http.StatusUnauthorized,
		Code: "bad_login", Message: "The email, password or code is not right."}
	errPasswordLoginOff = &Error{Status: http.StatusConflict,
		Code: "password_login_off", Message: "Login with a password is turned off on this server."}
	errInviteInvalid = &Error{Status: http.StatusNotFound,
		Code: "invite_invalid", Message: "This link is not valid anymore. Ask your leasegate admin for a new one."}
	errWeakPassword = &Error{Status: http.StatusBadRequest,
		Code: "weak_password", Message: "Choose another password: a long one that is not common and not used before."}
	errWrongPassword = &Error{Status: http.StatusBadRequest,
		Code: "wrong_password", Message: "The old password is not right."}
	errUserExists = &Error{Status: http.StatusConflict,
		Code: "user_exists", Message: "A person with this email already exists."}
	errUseNewLink = &Error{Status: http.StatusConflict,
		Code: "use_new_link", Message: "Make a new login link for this person instead."}
	errSetByServer = &Error{Status: http.StatusConflict,
		Code: "set_by_server", Message: "Password login is turned on and off on the server, with LEASEGATE_PASSWORD_LOGIN."}
	errNotFound = &Error{Status: http.StatusNotFound,
		Code: "not_found", Message: "Not found."}
	errForbidden = &Error{Status: http.StatusForbidden,
		Code: "forbidden", Message: "You are not allowed to do this."}
	errIDPNotAvailable = &Error{Status: http.StatusNotFound,
		Code: "idp_not_available", Message: "This identity provider does not exist or is turned off."}
	errIDPExists = &Error{Status: http.StatusConflict,
		Code: "idp_exists", Message: "An identity provider with this ID already exists."}
	errOwnIDP = &Error{Status: http.StatusConflict,
		Code: "own_idp", Message: "You are logged in with this identity provider, so you cannot turn it off."}
	errIssuerNotSafe = &Error{Status: http.StatusBadRequest,
		Code: "idp_issuer_not_https", Message: "The issuer URL must use https (http is allowed only for localhost)."}
	// ErrNotAuthenticated is also used by the API when there is no session cookie.
	ErrNotAuthenticated = &Error{Status: http.StatusUnauthorized,
		Code: "not_authenticated", Message: "Please log in."}
	errLoginNotAllowed = &Error{Status: http.StatusForbidden,
		Code: "login_not_allowed", Message: "Your account is not allowed to log in here. Ask your leasegate admin."}
	errNoSuchAdmin = &Error{Status: http.StatusNotFound,
		Code: "no_such_admin", Message: "No admin with password login has this email."}
	errOwnAccount = &Error{Status: http.StatusConflict,
		Code: "own_account", Message: "You cannot do this with your own account. Ask another admin."}
	errGroupName = &Error{Status: http.StatusBadRequest,
		Code: "bad_group_name", Message: "A group name can have small letters, digits and \"-\"."}
	errSensitiveName = &Error{Status: http.StatusBadRequest,
		Code: "sensitive_name", Message: "Write each entry as database.collection or database.*."}
	errOwnerOnly = &Error{Status: http.StatusForbidden,
		Code: "owner_only", Message: "Only the owner of leasegate can do this."}
	errIsOwner = &Error{Status: http.StatusConflict,
		Code: "is_owner", Message: "This is the owner of leasegate. Only the owner can hand the role to somebody else."}
	errOwnerIDP = &Error{Status: http.StatusConflict,
		Code: "owner_idp", Message: "The owner of leasegate logs in with this identity provider."}
	errOwnerNotAdmin = &Error{Status: http.StatusBadRequest,
		Code: "owner_not_admin", Message: "Make this person an admin first."}
	errTimeZone = &Error{Status: http.StatusBadRequest,
		Code: "unknown_time_zone", Message: "This time zone does not exist."}
	errUnknownGroup = &Error{Status: http.StatusBadRequest,
		Code: "unknown_group", Message: "A group does not exist, or its identity provider is not allowed for this database."}
	errNoURI = &Error{Status: http.StatusBadRequest,
		Code: "uri_required", Message: "Enter the connection string."}
	errBadURI = &Error{Status: http.StatusBadRequest,
		Code: "bad_uri", Message: "The connection string is not valid."}
	errTLSRequired = &Error{Status: http.StatusBadRequest,
		Code: "tls_required", Message: "The connection is not encrypted. Add tls=true to the connection string, or allow a connection without TLS."}
	errNoSync = &Error{Status: http.StatusConflict,
		Code: "no_group_sync", Message: "Group sync is not set up for this identity provider."}
	errServiceAccount = &Error{Status: http.StatusBadRequest,
		Code: "bad_service_account", Message: "This is not a service account key file. Paste the whole JSON file from Google."}
	errEmailNoTLS = &Error{Status: http.StatusBadRequest,
		Code: "email_tls_required", Message: "Without TLS, the mail server must be on this computer. Choose TLS or STARTTLS."}
	errEmailFrom = &Error{Status: http.StatusBadRequest,
		Code: "email_bad_sender", Message: "The sender must be an email address, like leasegate <jit@example.com>."}
	errEmailPasswordAgain = &Error{Status: http.StatusBadRequest,
		Code: "email_password_again", Message: "The server or user name changed. Enter the password again."}
	errEmailNotSet = &Error{Status: http.StatusConflict,
		Code: "email_not_set", Message: "Save the mail server first."}
	errClusterExists = &Error{Status: http.StatusConflict,
		Code: "cluster_exists", Message: "A database with this ID already exists."}
	errClusterInUse = &Error{Status: http.StatusConflict,
		Code: "cluster_in_use", Message: "Temporary users still exist on the old servers. Revoke them before you change the servers."}
	errBadResource = &Error{Status: http.StatusBadRequest,
		Code: "bad_resource", Message: "A collection must look like shop.orders, or shop.* for all collections. System databases and collections are not allowed."}
	errPolicyCluster = &Error{Status: http.StatusBadRequest,
		Code: "policy_cluster", Message: "A policy cannot move to another database."}
	errPolicyExists = &Error{Status: http.StatusConflict,
		Code: "policy_exists", Message: "A policy with this name already exists for this database."}
	errPolicyNotForYou = &Error{Status: http.StatusForbidden,
		Code: "policy_not_for_you", Message: "This policy does not give you access."}
	errOutsidePolicy = &Error{Status: http.StatusForbidden,
		Code: "outside_policy", Message: "The policy does not allow these collections, this access or this duration."}
	errIdempotencyConflict = &Error{Status: http.StatusConflict,
		Code: "idempotency_conflict", Message: "This Idempotency-Key was already used for a different request."}
	errRequestChanged = &Error{Status: http.StatusConflict,
		Code: "request_changed", Message: "This request has changed. Reload the page."}
	errNotApprover = &Error{Status: http.StatusForbidden,
		Code: "not_approver", Message: "You are not an approver of the current step."}
	errOwnRequest = &Error{Status: http.StatusForbidden,
		Code: "own_request", Message: "You cannot approve your own request."}
	errApprovedBefore = &Error{Status: http.StatusForbidden,
		Code: "approved_before", Message: "You approved an earlier step. Another person must approve this one."}
	errTakenTooLate = &Error{Status: http.StatusConflict,
		Code: "taken_too_late", Message: "The approval is older than 24 hours. Make a new request."}
	errTakeFailed = &Error{Status: http.StatusBadGateway,
		Code: "take_failed", Message: "The database did not create the temporary user. Try again, or ask your leasegate admin."}
	errRevokeLater = &Error{Status: http.StatusBadGateway,
		Code: "revoke_later", Message: "The database does not answer. leasegate keeps trying to remove the user."}
	errCodeRequired = &Error{Status: http.StatusBadRequest,
		Code: "code_required", Message: "Enter the 6-digit code from your authenticator app."}
	errCodeWrong = &Error{Status: http.StatusForbidden,
		Code: "code_wrong", Message: "The code is wrong or was already used. Wait for the next code."}
	errCodeLocked = &Error{Status: http.StatusTooManyRequests,
		Code: "code_locked", Message: "Too many wrong codes. Try again in 15 minutes."}
	errNoAuthenticator = &Error{Status: http.StatusConflict,
		Code: "no_authenticator", Message: "Connect an authenticator app on your profile page first."}
	errLoginAgain = &Error{Status: http.StatusForbidden,
		Code: "login_again", Message: "For your safety, log out and log in again, then connect the app within 10 minutes."}
	errAgentExists = &Error{Status: http.StatusConflict,
		Code: "agent_exists", Message: "You already have an agent with this name."}
	errTooManyAgents = &Error{Status: http.StatusConflict,
		Code: "too_many_agents", Message: "You have 10 agent keys. Remove one first."}
	errClusterKind = &Error{Status: http.StatusBadRequest,
		Code: "cluster_kind", Message: "The type of a database cannot change. Add it again as a new database."}
	errWriteURI = &Error{Status: http.StatusBadRequest,
		Code: "write_uri", Message: "A write connection string is only for queries only, together with the read one."}
	errWriteServers = &Error{Status: http.StatusBadRequest,
		Code: "write_servers", Message: "Both connection strings must name the same servers."}
	errResultGone = &Error{Status: http.StatusNotFound, Code: "result_deleted",
		Message: "The result was deleted. Ask again if you still need it."}
	errQueriesOnly = &Error{Status: http.StatusBadRequest,
		Code: "atlas_queries_only", Message: "This database gives no temporary users. Choose queries."}
	errNoWriteUser = &Error{Status: http.StatusBadRequest,
		Code: "no_write_user", Message: "This database has no write user, so it is read only."}
	errQueriesForPeople = &Error{Status: http.StatusBadRequest,
		Code: "queries_for_people", Message: "One approved query at a time is a policy for people. Agents have their own query kind."}
	errQueryPolicy = &Error{Status: http.StatusBadRequest,
		Code: "query_policy", Message: "This policy gives one approved query at a time: send a query, and only then."}
	errQueryOnly = &Error{Status: http.StatusForbidden,
		Code: "query_only", Message: "This access gives no password. Send queries with run_query."}
	errNotQueryAccess = &Error{Status: http.StatusConflict,
		Code: "not_query_access", Message: "This request is not for queries through leasegate."}
	errAccessNotOpen = &Error{Status: http.StatusConflict,
		Code: "access_not_open", Message: "This access is not approved yet, or it has ended."}
	errReadOnly = &Error{Status: http.StatusForbidden,
		Code: "read_only", Message: "This access can only read."}
	errBadQuery = &Error{Status: http.StatusBadRequest,
		Code: "bad_query", Message: "The query is not valid. Writes need a filter or documents, all values must be JSON, and the text can be 16 KB at most."}
	errQueryChanged = &Error{Status: http.StatusConflict,
		Code: "query_changed", Message: "This query was already decided. Reload the page."}
)
