# Log events

Every line the server writes, with its level and why. The rules are in
`design.md` 8.3. A change to a log line updates
this table.

## Start and stop

Times are in the time zone set in Settings (default UTC), with their offset.
The first lines of a start are in UTC.

| Event | Level | Why |
|---|---|---|
| `server stopped` (bad config, database not reachable, port in use) | Error | the server cannot run, exit code 1 |
| `debug logging is on` (`LEASEGATE_LOG_LEVEL`) | Debug | says which mode the lines come from |
| `debug mode is on`, `debug mode is off` (web app, also when its time ends) | Info | the operator sees why the log grows. Who did it is on the `debug_changed` event line |
| `connected to metadata database`, `listening`, `shutting down` | Info | normal events |
| setup token, repair token, link of `reset-login` | Warn | the operator must see and use them |
| `the owner was changed` (`set-owner` command) | Warn | somebody with server access did it |
| `no owner: the person who finished the setup is gone` | Warn | run `set-owner` |
| `close metadata database` failed | Error | a person should look |
| errors of Go's HTTP server, panics | Error | unexpected |
| `all stored secrets now use the new key` | Info | result of `change-key` |
| `setup is finished: remove LEASEGATE_ADMIN_EMAIL and LEASEGATE_ADMIN_PASSWORD, they are ignored` | Warn | a password is still in the settings of the server |

## Requests

| Event | Level | Why |
|---|---|---|
| `request` (method, route, status, time, user ID) | Debug | only to find a problem. Not for `/livez`, `/readyz` |
| `request failed` (any 500) | Error | unexpected |
| `request failed`, the client went away | Debug | the caller's doing |
| `request refused`: `forbidden`, `wrong_host`, `cross_origin` | Warn | an attack or a setup problem |
| `request refused`: any other 4xx, also `429` | Debug | the caller's mistake |
| `login refused` | Debug | the caller's mistake |
| `login not allowed` (wrong domain, email not verified) | Warn | setup problem or a stranger |
| `IdP returned an error` to the callback | Warn | can be a setup problem (user not assigned) |
| `login failed` (IdP refuses our secret, IdP down) | Error | nobody can log in |
| `agent tool failed` (any unexpected error of an MCP tool) | Error | unexpected |
| `end of a query request failed, the job tries again` (request ID) | Error | unexpected |

## Actions

`event` lines come from the audit log: one for every saved change, written
after the transaction. They hold the action, IDs and the cluster.

| Action | Level | Why |
|---|---|---|
| `setup_token_rejected`, `repair_token_rejected`, `code_locked` | Warn | can be an attack |
| all others (login, cluster saved, request approved, user created, ...) | Info | normal, important events |

## Temporary users, clusters, IdPs, mail

| Event | Level | Why |
|---|---|---|
| `create temporary user failed`, `undo ... failed` | Error | a flow we must trust stopped |
| `remove query user failed, the job tries again` | Error | a query user may still be there |
| `temporary user not removed`, first minute after its end | Warn | tried again |
| the same, later | Error | somebody still has access |
| the same: wrong admin password, missing right, secret cannot be opened | Error | trying again cannot help |
| `check rights`, `remove expired users`, job `... failed` (database) | Error | access may not end in time |
| `change admin password failed` | Warn, Error as above | tried again at the next use |
| `group sync failed`: IdP refuses our credentials, secret cannot be opened | Error | a person must act |
| `group sync failed`, other | Warn | tried again |
| `IdP discovery failed` (admin saves an IdP) | Warn | the admin sees it too |
| `test email failed` | Warn | the admin sees it too |
| `OpenTelemetry test failed` | Warn | the admin sees it too |
| `sending to the OpenTelemetry collector failed, data is dropped` (once), `... works again` | Warn, Info | leasegate works without the collector |
| `OpenTelemetry problem` (inside the OpenTelemetry library) | Debug | only to find a problem |
| `email not sent, trying again` | Warn, Error if the secret cannot be opened | tried again |
| `email not sent, giving up` | Error | somebody did not get a message |
| `outgoing call` (`cluster`, `idp discovery`, `idp token`, `idp directory`, `mail server`) | Debug | where, time, ok. The error is on the line of who handles it |

## Not logged on purpose

- Cluster check steps that fail: the admin sees them on the page.
- Job runs with nothing to do: the revoke job runs every 5 seconds.
- Start and end of steps, successful requests at Info, health checks.
