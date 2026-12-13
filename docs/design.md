# leasegate - Design

Status: draft, 2026-12-12.

leasegate is an open source tool for just-in-time (JIT) access to MongoDB.
People do not keep permanent database access. They ask for access when they
need it, other people approve it, and the access ends by itself.

## 1. Goals

- Login with the company's identity provider (IdP). Phase 1: Microsoft Entra ID
  and Google Workspace. Any other OIDC provider (Okta, Auth0, Keycloak) works
  for login through the generic OIDC option.
- Use the company's groups from the IdP, plus local groups created only in
  leasegate. A user gets the rights of all their groups.
- One leasegate manages many databases (clusters) and can use many IdPs. Each
  cluster can have its own IdP, managers and policies, or share them.
- Admins draw approval chains: who can ask for what, who approves.
- Any approval step can ask the approver for a 6-digit code from their phone.
- Two kinds of access:
  - **Credential**: a temporary MongoDB user (for example 15 or 30 minutes),
    limited to some collections or views.
  - **Query**: one exact query is approved, and leasegate runs it after the
    last approval. Only the requester sees the result, for a short time.
- Everything is written to an audit log.
- Works with self-hosted MongoDB and MongoDB Atlas. A company that does not
  want to give an admin user, and every Atlas cluster, gets queries only (4.2).

## 2. Non-goals

- **Data masking.** leasegate does not change data. If some fields must be
  hidden, the company creates a MongoDB view without those fields and gives
  access to the view, not to the collection. MongoDB checks access to the view
  only, so the user never needs access to the real collection.
- Other databases (Postgres, MySQL).
- Being an IdP. We use the company's IdP. The optional password login for small
  companies (5.1) is only for leasegate itself, never for other apps.

## 3. Main concepts

| Concept | Meaning | Example |
|---|---|---|
| IdP | One login connection (SSO) | `acme` (Entra ID), `partner` (Google) |
| User | A person, from one IdP | `ada@company.com` in `acme` |
| Group | IdP group or local group | `acme/backend-dev`, `acme/dba`, `local/champions` |
| Cluster | A MongoDB deployment leasegate manages. The UI calls it "database" | `prod` (self-hosted), `analytics` (Atlas) |
| Admin | Manages everything: IdPs, clusters, local groups, other admins | the person who did the setup |
| Cluster manager | Manages one cluster only, see "Many databases, many IdPs" below | members of `partner/dba` |
| Resource | A database, collection or view in a cluster | `prod / shop / coupons`, `prod / shop / users_safe` |
| Policy | Who can ask for what, and how it is approved | see below |
| Request | One ask from one user | "read on coupons for 15 min, reason: ticket 123" |
| Grant | A temporary MongoDB user created for an approved request | `jit_7f3a...`, expires 14:45 |
| Audit event | One action, never changed or deleted | "dba-ayse approved request 42" |

### Many databases, many IdPs

An admin can connect any number of clusters and any number of IdPs, and
decides who meets whom. Each cluster has two settings for this:

- **Allowed IdPs**: only users of these IdPs can see the cluster, ask for
  access or approve.
- **Managers**: groups that manage only this cluster. They write its policies,
  revoke its grants, and see its requests and audit events. They cannot change
  its credentials, allowed IdPs or managers. Admins can do all of this too.

| Wish | Setup |
|---|---|
| A and B fully apart | A allows IdP `acme`, B allows IdP `partner`; different managers |
| A and B for the same people | both allow `acme`; a policy on each names the same group |
| One shared, one not | A allows `acme` and `partner`, B allows only `acme` |

Rules:

- A policy belongs to exactly one cluster. The same group can be in policies
  of many clusters.
- Groups belong to their IdP, so `acme/dba` and `partner/dba` are different.
- A policy can only name groups of the cluster's allowed IdPs, or local
  groups. A local group can mix users of several IdPs, so the user's own IdP
  is checked again on every request and approval.
- The same person in two IdPs is two users, with separate rights. But for
  "nobody approves their own request" and "one person, one step", two users
  with the same email count as one person. Otherwise somebody with two
  accounts could approve their own request. Email is used only to refuse,
  never to give rights.
- Removing an IdP from a cluster, or disabling an IdP, cancels the pending
  requests and revokes the active grants of its users there. Disabling an IdP
  also ends its users' sessions. An admin cannot disable the IdP they are
  logged in with.

### Policy

A policy is the "permission chain" of a request.

```yaml
name: backend read on shop
requesters: [acme/backend-dev]     # groups that can ask
cluster: prod
resources:
  - shop.coupons
  - shop.promotions
  - shop.users_safe                # a view made by the company
actions: [read]                    # read | write
modes: [credential, query]         # what kind of access can be asked
max_duration: 30m                  # only for credential mode
steps:                             # approval chain, in order
  - approvers: [acme/backend-team-lead]
    require_code: true             # approver enters a 6-digit code (4.5)
  - approvers: [acme/dba]
    require_code: true
```

A second example, for writes by team leads:

```yaml
name: team lead write on shop
requesters: [acme/team-lead]
cluster: prod
resources: [shop.coupons]
actions: [write]
modes: [query]
steps:
  - approvers: [acme/dba]
```

Rules that are always true, in every policy:

- A policy has at least one step.
- Steps run in order. The next step's approvers are asked only after the step
  before is approved.
- A request keeps a copy of the steps from when it was made. A later policy
  change never removes a step or a code from a pending request.
- Nobody approves their own request.
- One person approves at most one step of the same request.
- A user's rights are the sum of all policies of all their groups.
- If two policies match, the user picks one when making the request. We never
  merge policies in a hidden way.

## 4. Main flows

### 4.1 First setup

1. The operator starts leasegate with three settings: the metadata database URI,
   a secret key, and the public URL (see section 8).
2. On every start until setup is finished, leasegate prints a new one-time
   **setup token** to the log. Only its SHA-256 hash is stored; older tokens
   stop working. Run one instance during setup, or the last one to start wins.
   Wrong tokens are written to the audit log.
3. The operator opens the UI and enters the token. The browser gets an
   encrypted **setup cookie** (30 minutes). With it, the operator connects the
   IdP (Entra ID, Google Workspace or generic OIDC). leasegate loads the IdP's
   OIDC discovery document before saving, so a wrong tenant or issuer fails
   here. The client secret is stored encrypted.
4. The operator logs in with the IdP. This user becomes the first leasegate
   admin, and setup is finished. Until then, only a browser with the setup
   cookie may log in: otherwise any employee could log in first, once the IdP
   is saved, and become admin.
5. The admin adds clusters (section 4.2), more IdPs if needed, syncs groups,
   and writes policies.

### 4.2 Adding a cluster and checking the admin user

The admin who adds a cluster chooses what leasegate may do with it: **temporary
users and queries**, which needs an admin user, or **queries only**, which does
not. The form says the risk of the first (that user can create users with any
right) and what the second one loses. The choice cannot change later, like the
kind: policies and grants depend on it.

**With an admin user**, the company gives leasegate one admin MongoDB user per
cluster. Before we save it, we check that it can really do everything we need. We do not only read its
privileges. We **do the real steps** on a test user and clean up after:

1. Connect and run `ping`.
2. Create a test role that can only `find` on one collection.
3. Create a test user with that role.
4. Log in as the test user. Check that `find` works on that collection and
   fails on another one.
5. Drop the test user and the test role. Check they are gone.
6. Check that it can list running operations (`$currentOp`) and has the
   `killop` right. The test user runs nothing, so the right is read from the
   admin user's privileges. On a sharded cluster, also check that it can read
   `config.mongos` and run `invalidateUserCache` on each mongos. All of this
   is needed for revoke (section 12).

The UI shows each step as passed or failed, with a clear reason but no host,
port or user name (9.1). The cluster
is saved only if all steps pass. The docs give the smallest MongoDB role the
admin user needs (section 12), so companies do not have to give `root`.

**Queries only** (`queries_only`), for a company that does not want to give
that right. A cluster of kind `atlas` is always like this: on Atlas,
`createUser`, `dropUser`, `createRole`, `dropRole`, `grantRolesToUser`,
`revokeRolesFromUser` and `updateUser` cannot be used from a database
connection. Atlas rolls back user changes made any other way than the Atlas UI,
CLI or Admin API.

Such a cluster gets no temporary users. The admin makes the users and gives
leasegate a connection string of a read user and, optionally, of a write user.
Never an admin user. The check first connects without a login and refuses a
server that answers, because then the rights of a user limit nothing. Then it
reads the privileges (`connectionStatus`) and refuses a read user that can write
and any user that can manage users, roles or databases. Passwords are not
changed (the user belongs to the company, and Atlas does not allow it over a
connection). The two strings must name the same servers.

What runs there: one approved query of a person (4.4) and agents in query mode
(4.7). Policies with temporary users are refused, and write policies need the
write user.

MongoDB then enforces only read or write, so **leasegate itself keeps a query
inside the approved collections**: one named collection, never `system.*`, an
allow list of aggregation stages (no `$lookup`, `$unionWith`, `$graphLookup`,
`$out`, `$merge`) and no `$where`, `$function`, `$accumulator` or code values.
A new stage is refused until it is added to the list. A query that breaks the
rules is refused when it is asked, not after the approvals.

**Later: the Atlas Admin API**, for temporary users. The admin then gives an
API key with project access. From the MongoDB docs:

- `POST /api/atlas/v2/groups/{groupId}/databaseUsers` and
  `DELETE .../databaseUsers/{databaseName}/{username}`.
- `deleteAfterDate`: Atlas deletes the user by itself, at most 7 days ahead.
  We always set it, so Atlas removes the user even if leasegate is down.
- `scopes`: a user can be limited to some clusters of the project.
- Roles can be limited to one collection (`collectionName`). Custom roles can
  give actions like `FIND`, `INSERT`, `UPDATE`, `REMOVE` on a db and collection.
- Limits: 500 database users per project, 100 custom roles per project by
  default, 20 custom roles per user.

### 4.3 Credential request (temporary user)

1. A user picks a policy, resources, action, duration, and writes a reason.
2. The request goes through the policy steps. Each step's approvers get a
   notification.
3. After the last approval the requester has 24 hours to press "Take access".
   Their time starts then, not at the approval, so no minute is lost while they
   are away. leasegate checks their rights again and then:
   - creates a role with exactly the asked actions on exactly the asked
     resources,
   - creates a user `jit_<id>` with a random password and that role,
   - saves the grant with its expiry time (the password is **not** saved),
   - shows the connection string to the requester **once**.

   `write` includes `read`. The longest time a policy can give is 24 hours.
4. At expiry, a background job revokes the grant. Revoke is always these
   steps, in this order (section 12 shows why each one is needed):
   1. `dropUser` and `dropRole`.
   2. Find the user's running operations with `$currentOp` and `killOp` them.
   3. On a sharded cluster, run `invalidateUserCache` on every mongos listed
      in `config.mongos`.

   The same job runs on start, so grants that expired while leasegate was down
   are cleaned too.
5. The requester, an admin or a manager of the cluster can end a grant early.
6. A grant also ends when its reason is gone: the requester left the group, the
   policy was deleted or now gives less, or their IdP was turned off or is no
   longer allowed on the cluster.
7. The servers of a cluster cannot be changed while it has temporary users.
   Otherwise we could not remove them from the old servers.

The policy form tells this story while the admin fills it in: who asks, who
gets the request in which order, and what happens at the end.

### 4.4 Query request

A policy for people can be for one query at a time (`queries`).

1. The user picks the policy and writes the query: collection, operation,
   arguments as JSON, and a reason. Operations: `find`, `count`, `aggregate`,
   `insertMany`, `updateMany`, `deleteMany`.
2. Approval goes through the policy steps. Approvers see the exact query.
3. After the last approval leasegate runs the query by itself, **once**. A job
   picks up approved queries every 2 seconds. It checks the requester's rights
   again first, and does not run a query that waited more than 24 hours (no
   server was up). The request is active before the query starts, so two
   servers, or a server that stops in between, never run it twice.
4. With an admin user it runs as a temporary user with the requested rights,
   dropped right after, so MongoDB itself enforces the limits. On a queries
   only cluster it runs with the stored limited user (4.2).
5. Only the requester sees what came back: the documents or the count, or the
   error of MongoDB. Approvers and admins do not. A read returns at most 100
   documents, within 10 seconds.
6. The result is kept in `results`, sealed (9.1) and bound to its request, for
   the time an admin chose in Settings (5 minutes to 24 hours, default 30
   minutes). A TTL index deletes it. The audit log holds who ran which query
   and how many documents, never the result.

Approvers cannot see the result, and the requester cannot change the query
after the approval. Not built: a dry run for writes of people.

### 4.5 Approving with a 6-digit code

Each approval step has the setting `require_code`. It is off by default. The
person who writes the policy turns it on for the steps they want, for example
only for team leads, or for every step.

We use TOTP (RFC 6238: SHA-1, 6 digits, 30 seconds). Microsoft Authenticator,
Google Authenticator, Bitwarden and 1Password all support it. No SMS, no
external service, and no new Go module: it is a few lines with `crypto/hmac`.

**Approving**

1. The developer makes a request. The team lead gets a notification.
2. The team lead opens the request and presses "Approve". A dialog repeats
   what is approved (who, database, collections, action, duration) and asks
   for the code.
3. The server checks the code and the approval rules, and saves the approval.
   Only then does the request move to the next step. A wrong code changes
   nothing in the request.
4. The same happens for each later step that has `require_code`.

Every approval needs a new code. Rejecting needs no code, because it gives
nobody access. Approving from Slack or email (phase 3) can never skip the
code: these messages only link to the web app.

**Connecting the authenticator app**

1. The user opens their profile, or presses "Approve" with no app connected,
   and logs in with the IdP again (see section 11.5).
2. leasegate shows a QR code and the same key as text, once. We draw the QR
   code ourselves, never with an external service.
3. The app is connected after the user enters one correct code.

- With no app connected, a step with `require_code` cannot be approved. The
  policy page shows which approvers have not connected one yet.
- New phone: the user enters a code from the old one. Lost phone: an admin
  resets it, and the user connects again. Nobody can reset their own.
- Connecting, replacing and resetting are audited, and the user is notified.

**Security rules**

- The key is sealed with `internal/secret`. It is never logged, and never
  returned again after the app is connected.
- We accept the current code and the one before and after it, for small clock
  differences. The server clock must be right (NTP).
- A code works once. The last used time step is saved with an atomic update,
  so two requests at the same moment cannot use the same code.
- After 5 wrong codes, code checks for this user are locked for 15 minutes.
  Wrong codes and locks are audited. The code itself is never saved.
- The audit event of an approval says if a code was checked.

Limit: a fake site can trick a user into giving a code. Passkeys are stronger
and can be added later.

### 4.6 Notifications

Every notification is saved in leasegate first. Email, and later Slack, Teams
and Telegram, only carry a copy of it. So nothing is lost when a channel is
down or not set up.

| Event | Who gets it |
|---|---|
| A request reaches a step | the approvers of that step, not the requester |
| Approved by the last step, rejected | the requester |
| Temporary user expired or revoked | the requester |
| Query result is ready | the requester |
| Authenticator app connected, replaced or reset | that user |

**In the app**

- A bell shows the number of unread notifications. The list shows all of them.
- Opening a notification marks it as read and opens its page. There is also
  "Mark all as read". A user sees only their own notifications.

**Email (the first channel)**

1. An admin enters the SMTP settings in the UI: host, port, TLS mode, user,
   password and sender address. User and password are optional, because some
   company mail servers do not need them. The password is stored encrypted and
   never shown again.
2. "Send test email" asks for the address, with the admin's own filled in,
   and shows the error if it fails.
3. The email says who asks for what: requester, database, collections, action,
   duration. It has one button, "Open request". Example: "Ahmet asks for read
   access to `prod / shop.coupons` for 15 minutes."
4. The button opens the request page in the web app. The link is
   `LEASEGATE_PUBLIC_URL` (section 8) + the path of the request. A user who is
   not logged in logs in first and then lands on that request, not on the home
   page.

Rules:

- A message never approves or rejects anything. It only links to the web app,
  where the normal login, approval rules and 6-digit code apply. Links hold no
  token, so a forwarded email gives nobody any rights.
- A message never contains passwords, connection strings, query text or query
  results.
- After login we only go to a path inside leasegate, never to another site.
- The notification is saved in the same transaction as the change it is about.
  A background job sends the email later, so a slow mail server never blocks a
  request. It tries again with growing waits, then gives up and logs it. With
  several servers, only one takes each email. If a server stops while sending,
  an email can come twice; that is better than losing it.
- SMTP must use TLS. Without TLS only for localhost.
- Names and reasons come from users, so they are escaped in the email.

**Slack, Teams, Telegram (later)**

Same events, same text, same "Open request" button, same send job. An admin
connects each one once. Only the way to find the person differs. First idea, to
be checked before we build it (section 11.7):

| Channel | Admin enters | How we find the person |
|---|---|---|
| Slack | bot token | by email address |
| Teams | bot app from the company's Microsoft tenant | by their Entra ID user |
| Telegram | bot token from BotFather | each user connects their own account once from their profile, because a bot cannot write first |

### 4.7 Agents

An agent is a program (for example a coding assistant) that works for one
person. It asks for database access in that person's name, and it never gets
more than the admin gives to agents.

**Agent key**
- A user makes a key on the profile page: a name, and a token shown once.
  It needs a fresh login, lives for 30 days and is stored only as a hash.
- The key works only on the MCP endpoint, never on the web API. So an agent
  can do only what the tools below do. It cannot manage anything (also when
  its owner is an admin), sees only its own requests (and those it may
  decide), and approves only as described under "Agents that approve".
- The key ends, and all access from it, when the owner removes it, when the
  owner is removed at the IdP, or when the IdP is turned off.

**Policies**
- A policy says who uses it: people (default), or agents. So an agent has no
  access until an admin writes an agent policy. "Who can ask" are the groups
  of the owners. It has its own collections, access, time and approval steps.
- An agent policy has one of two kinds:
  - **Temporary user** (`credential`): the agent gets a user and password,
    like a person. MongoDB limits the collections, access and time.
  - **Queries only** (`query`): the agent never gets a password. It sends one
    query at a time and leasegate runs it.
- The owner cannot approve the request of their own agent.

**Agents that approve** (decided 2026-12-13)
- Two opt-ins, both off: the policy step has "agents can approve"
  (`allow_agents`), and the owner made the key with "may approve".
- A step asks for a 6-digit code or allows agents, never both: an agent has no
  code, and a code is there to prove that a person acts.
- Everything else is as for a person: the owner must be in the approver groups
  now, never the own request or the own agent's request, one step per person.
- **Read access only.** An agent never approves or rejects a request with
  write access, also not a one-query write. A write of a query is approved by a
  person (4.8). An agent may still reject a waiting write.
- **Guards per database** (admins and cluster managers, audited, checked at
  approval time):
  - Sensitive collections (`db.collection` or `db.*`): an agent never approves
    or rejects a request that touches one, also through `db.*`.
  - Person required: the last step cannot be approved by an agent when no
    person approved a step before. With one step, agents never approve.
- Tools for such a key: `list_approvals`, `approve_request`, `reject_request`,
  `reject_query`. The audit log shows the agent's name.
- Known risk: the reason is text of the requester, and can try to steer the
  agent. That is why both switches are off by default.

**Queries through leasegate**
1. The agent asks for access, people approve. The time starts at the first
   query.
2. For each query leasegate makes a temporary user with the request's rights,
   runs the query as that user and removes the user. MongoDB enforces the
   rights; we do not parse queries. A read runs as a read-only user, also in a
   write request, so `$out` and `$merge` cannot write.
3. A read returns at most 100 documents and 1 MB, and may run 10 seconds.
4. A write (`insertMany`, `updateMany`, `deleteMany`) does not run. leasegate
   reads which documents match (4.8), and a person who approves for the request
   (not the owner) approves or rejects that one query, with a code if a step of
   the policy needs one. It runs once. It is never run again by itself.
5. Every query is saved with its text, result count and who decided, and is
   shown on the request page. The results are not saved. The query text is in
   the metadata database, never in the server log.

**MCP** (the common way agents use outside tools): `POST /mcp`, streamable
HTTP without sessions or server messages, `Authorization: Bearer <key>`.
Tools: `list_access`, `request_access`, `get_request`, `get_credentials`,
`run_query`, `end_access`.

**Not covered:** what the agent does with data after it reads it, and database
passwords that the agent can find elsewhere (for example in a `.env` file).

### 4.8 Limits for agents (built)

These limits work only for agents in **query** mode, because leasegate sees
every query there. A temporary user (`credential`) connects to MongoDB
directly, so no limit below can apply to it. The policy form says this.

**Safe writes**
- A policy has `max_write_documents` (default 100, at most 10,000).
- When an agent sends `updateMany` or `deleteMany`, leasegate reads the `_id`
  of the matching documents and saves them with the query. More than the limit,
  or more than 1 MB of ids: refused at once, nobody is asked.
- After the approval the write runs with `{$and: [filter, {_id: {$in: ids}}]}`.
  So it changes only documents that the approver's count included. A document
  that starts to match later is not touched. One that no longer matches is
  skipped, and the result shows the smaller number.
- `insertMany`: the number of documents must be within the limit.
- The limit of the policy is checked again at approval. The ids are deleted
  after the decision.
- Agents can no longer approve a write (`approve_query` is removed, they may
  still reject). A write always needs a person. This changes the decision in
  4.7 "Agents that approve".

**Read limit**
- A policy has `max_read_documents` (default 1,000) and `max_read_mb`
  (default 5). Both count over one request. An old policy gets the defaults.
- Both are needed: `$group` with `$push: "$$ROOT"` returns a whole collection as
  one document.
- Every query costs at least one document, also `count` and a failed one. The
  error text of MongoDB counts as bytes, because it can quote data, and is cut
  at 1 KB. A proposed write costs one document.
- The counters are on the request. leasegate reserves the most a query can
  return before it runs and gives back the rest after, so queries at the same
  moment cannot pass the limit. A read returns no more than what is left.
- At the limit: `read_limit_reached`. The agent must ask again, so somebody
  approves again, also for a write. Running an approved write costs nothing.
  A person's one approved query (4.4) has no read limit.
- `list_access` shows the limits, `get_request` shows what is left. The request
  page shows what was read, and what this agent read in the last 24 hours.

**Private fields**
- They belong to a database, not to a policy: per `db.collection`, a list of
  field paths (`email`, `profile.phone`). So no new policy can forget them.
  Cluster managers edit them. Every change is audited.
- They apply to agents only. People see what their policy gives.
- leasegate puts `$unset` of these fields in front of every agent read.
  `find` and `count` run as a pipeline. So a private field cannot be returned,
  filtered, sorted or copied. A `sort` on other fields goes before `$unset`, to
  keep the index. Find-only projection operators stop working.
- On such a collection only the aggregation stages of `target.Check` are
  allowed (no `$lookup`, `$unionWith`, ...). `$geoNear` is refused.
- On a database with private fields, agents cannot query a view, because a view
  can show the field under another name. leasegate asks MongoDB for the type of
  the collection before each query.
- No agent writes on a collection with private fields. A filter or an update
  could read the field (`$rename`, `$set: {note: "$email"}`, matched counts).
- No `credential` access for agents on any collection of a database with
  private fields: its user could read a view. This is checked when a policy is
  saved, at request, and at take. Adding a private field ends such access that
  is open.
- A field path has no number (`cards.no`, not `cards.0.no`): `$unset` would
  not remove an array item by its number.
- We do not use MongoDB views for this: views need write access to the managed
  database and do not work on queries only clusters. The price: leasegate, not
  MongoDB, hides the fields.
- Not covered: a new field with private data, a renamed collection, and copies
  of the data in other collections. Two database entries that point to the same
  MongoDB have their own lists.

Tried on MongoDB 8.0: after `$unset`, a filter, `$expr`, `$$ROOT` and a sort
see nothing of the field; `$unionWith` gets it back, so the stage list is
needed. `$match` after `$unset` still uses the index, `$sort` after it does
not.

### 4.9 History (built)

One page shows who asked for what, who approved, and every query leasegate
ran. It never shows what a query returned: that stays with the requester
(4.4). The error text of a query is hidden too, because it can quote data.
Query texts are shown, also the documents of an `insertMany`.

- The **owner** (4.10) sees the whole history, and only the owner chooses who
  else does: any groups (of an IdP or local) and single people. The choice is
  audited.
- A **viewer** sees all databases, also those of other IdPs, and can open any
  request. It gives no other right: no approve, no revoke, no results, no audit
  log.
- **Managers named on a database** see its history.
- **Admins** have no right to the history by being admin. They still see the
  list of requests, so they can end access, but not the query texts in it.
- Agents never have this right.
- Not in the history: what a person did with a temporary user. That connection
  goes straight to MongoDB, so leasegate does not see it.
- Scale: pages of 100 with an "older than" cursor. A query stores the cluster
  of its request, so no list needs a join (old queries get it on start).

**Activity page.** The last 24 hours, for the same people: who (people and
agents) had access to which databases and collections as a diagram and a table,
requests and queries per hour, and who approved and rejected what (from the
audit log). It says "had access to": leasegate does not see what a temporary
user did. The server adds up the numbers and returns at most 200 lines of
access and 30 decisions.

**Time zones.** Data is stored in UTC. The web app shows each user the times
in their own browser's zone. An admin chooses the zone the **server** writes
dates in: log lines, the monitoring page and dates inside audit details, always
with the offset (like `+03:00`). Default UTC. Lines a server writes while it
starts are still in UTC. Each server reads a change within
15 seconds.

### 4.10 Owner (built, decided 2026-12-13)

The person who finishes the setup is the owner. There is exactly one.

- **Protected from other admins:** removing the owner's admin rights, turning
  their account off, a new login link, resetting their authenticator app and
  disabling their IdP. Also only the owner can change the members of a local
  group that has history access, or make a new login link for somebody who
  sees the history. Otherwise an admin could take the right for themselves.
- **Handover:** the owner can give the role to another admin, for example
  before leaving. If the owner is gone, `leasegate set-owner EMAIL` sets another
  admin.
- **Existing installs:** the owner is the person of the "setup completed" audit
  event, set at start. If that person is gone, the server command sets one.
- Every one of these actions is audited.

Limit: an admin can still name themselves manager of a database and then see
its history. leasegate does not stop this, but the audit log shows it. A
person who controls the server or the IdP is not stopped either.

## 5. Identity

- **Many IdPs**: each IdP has a name, a short fixed id (like `acme`), a kind
  and its own client. The login page shows one button per enabled IdP. Admins
  add, change and disable IdPs after setup. `local` is not a valid id, because
  local groups are shown as `local/<name>`.
- Admins can change only the name, client ID and client secret of an IdP. The
  kind, tenant, domain and issuer are fixed: they decide who the users are. If
  they could change, a new user could get the account of an old user with the
  same id. To move to another tenant, add a new IdP and disable the old one.
- Each IdP has its own redirect URI, `<url>/api/auth/callback/<idp id>`. The
  callback must match the IdP saved in the login cookie. So one IdP can never
  finish a login that was started with another one.
- **Login**: OIDC authorization code flow with PKCE, `state` and `nonce`, for
  all providers. One code path; the providers differ only in the issuer URL
  and a few claim rules:
  - Entra ID: issuer `https://login.microsoftonline.com/<tenant ID>/v2.0`
    (a tenant domain does not work, because Entra answers with the ID); the
    email comes from `email`, else `preferred_username`.
  - Google: issuer `https://accounts.google.com`; the `hd` claim must equal
    the configured Workspace domain.
  - Generic OIDC: any issuer.
  - All: `email_verified: false` is rejected; an email is required.
- `state`, `nonce` and the PKCE verifier live in an encrypted cookie for 10
  minutes, not in the database.
- Users are keyed by IdP id + the user's id at the IdP. Never by email (emails
  can change), and not by issuer (all Google Workspaces have the same one).
  The user's id is `sub`. For Entra ID it is `oid`: there `sub` is different
  for every app, and Microsoft Graph lists group members by `oid`.
- After login we create our own server-side session (12 hours) and send an
  `HttpOnly` cookie. Only the session token's SHA-256 is stored. No tokens in
  browser storage.
- Login errors come back to the web app as `/?login_error=<code>`, because
  login is a page navigation, not an API call.
- **Group sync**: for each IdP, we pull groups and members on a schedule
  (default 15 minutes) and with a "Sync now" button.
  - Entra ID: Microsoft Graph API.
  - Google Workspace: Admin SDK Directory API (needs a service account with
    domain-wide delegation; the docs explain the setup).
  - Generic OIDC: groups from the `groups` claim at login. No background sync.
- The same sync lists the IdP's users (Entra: `/users`, Google: Directory
  `users`, no new permission). A person who never logged in gets a `users`
  record (never admin, no last login), so an admin can put them in a local group
  early. Email and name are kept as the IdP has them. A user missing from the
  list or blocked there is gone: this replaces one read per user. Generic OIDC
  has no sync, so its people appear at the first login.
- When a user is removed from the IdP or loses a group, the next sync removes
  their rights and revokes their active grants.
- **Local groups** live only in leasegate, as `local/<name>`. The UI always shows
  the two kinds apart and says where each one lives: groups of an IdP are
  changed there, local groups only here. The other way is to create a group like
  `leasegate-dba` in the IdP, so the IdP stays the single source of truth.

Pull sync is used instead of SCIM push in phase 1. It works the same way for
every provider and needs no public endpoint. SCIM can be added later.

### 5.1 Password login, for companies without SSO

Decided 2026-12-12, built 2026-12-13. SSO stays the default and the
recommended way. Companies with Google Workspace or Microsoft 365 already have
SSO and do not need this. Argo CD works in a similar way: a built-in admin to
start, local users for small teams, SSO for everyone else.

**Turning it on**

- `LEASEGATE_PASSWORD_LOGIN=true`. Default: `false`, so a company with SSO has
  no second way in. It is an env variable and not a button in the UI, so a
  stolen admin session cannot open this door.
- It works alone or next to SSO. The login page shows what is turned on.

**The first admin**

1. The operator also sets `LEASEGATE_ADMIN_EMAIL` and `LEASEGATE_ADMIN_PASSWORD`
   (or `LEASEGATE_ADMIN_PASSWORD_FILE`, safer: `docker inspect` shows variables).
   There is no default password.
2. If setup is not finished, leasegate makes this admin on start and prints no
   setup token. Without these two, setup works with the token and SSO (4.1).
3. At the first login the admin must choose a new password and connect an
   authenticator app. Nothing else works before that. So the password from the
   variable is of no use later.
4. After setup both variables are ignored, with a warning in the log to remove
   them. Changing them never resets a password.

This is a normal admin with no extra rights. The approval rules are the same:
nobody approves their own request.

**More users**

- An admin enters the email and name and gets an invite link, shown once, valid
  for 72 hours and for one use. The admin sends it to the person. No mail server
  is needed. Only the hash of the token is stored. The token is after the `#` in
  the link, so it is in no server log.
- The person chooses a password and connects an authenticator app. The admin
  never knows the password.
- Lost password or phone: an admin makes a new link, which ends all sessions of
  the user and resets both. Nobody can do this for their own account. When no
  other admin can help, `leasegate reset-login EMAIL` on the server makes the
  link for an admin (11.6).
- Admins can turn a user off. Sessions and temporary users end at once.
- All of this is audited.

**How it fits in**

- These users belong to a built-in provider with the id `local`. Each database
  still chooses which providers are allowed. Policies, approvals and audit work
  without changes.
- Their groups are local groups (`local/<name>`).
- The same email in SSO and here is two accounts. We never join them by email:
  that would let one take over the other.

**Security rules**

- A 6-digit code is always needed to log in, with the rules of 4.5. An approval
  with `require_code` needs another, new code.
- Passwords: 12 to 128 characters, all characters allowed, no rules like "one
  digit". The most common passwords are refused. No forced change by time.
- Stored with PBKDF2-HMAC-SHA256, 600,000 rounds and a random salt (OWASP), from
  the Go standard library. The number of rounds is stored too, so it can grow.
- The answer is the same, and takes the same time, for an unknown user, a wrong
  password and a wrong code.
- Limits per account and per IP address, and few password checks at the same
  time, because each one costs CPU (9.3). Too many tries slow an account down
  but never lock it for good: otherwise anyone could lock out the admin.
- Changing the password needs the old one and ends all other sessions.

**Moving to SSO later**

1. The admin connects the IdP in the UI and allows it for the databases.
2. People log in with SSO. They are new accounts. The admin makes one of them
   admin, and uses the SSO groups in the policies.
3. The operator sets `LEASEGATE_PASSWORD_LOGIN=false` and restarts. Sessions and
   temporary users of password accounts end. The accounts stay for the audit log.

If no SSO user is admin, leasegate does not start with `false` and says why, so
nobody locks themselves out.

**Not included:** sign-up without an invite, "forgot password" by email,
passkeys.

## 6. Data (metadata database)

leasegate keeps its own data in MongoDB, in its own database (default `leasegate`).
This can be a separate small deployment or a separate database on an existing
cluster. It must be a replica set (a single-node replica set is fine), because
every state change and its audit event are written in one transaction.

| Collection | Content |
|---|---|
| `settings` | one document per area: setup state, email, monitoring, debug mode. Secrets encrypted (8.5) |
| `idps` | id, name, kind, client, encrypted client secret, enabled, sync settings |
| `users` | id, IdP id, user id at the IdP, email, name, admin flag, last login |
| `authenticators` | user id, encrypted key, last used time step, wrong tries, locked until |
| `groups` | id, name, IdP id (empty for local groups), external id |
| `group_members` | group id, user id |
| `sessions` | session id (hashed), user id, IdP id, expiry (TTL index) |
| `clusters` | name, kind (`mongodb`, `atlas`), queries only, encrypted credentials, last check result, allowed IdPs, manager groups |
| `policies` | as in section 3 |
| `requests` | requester, cluster, policy, copy of the steps, mode, resources, query, reason, status, approvals (who, when, code checked) |
| `grants` | request id, MongoDB user and role names, expiry, revoked time |
| `results` | request id, sealed result or error, expiry (TTL index) |
| `notifications` | user id, text, link, read time, email state (waiting, sent, failed), tries |
| `audit_events` | time, actor, action, target, details. Insert only. |

Request status:

```
pending -> approved -> active (credential) -> expired | revoked
                    -> active (query, while it runs) -> done
pending -> rejected | cancelled
```

Cluster credentials are encrypted with AES-GCM using the secret key. They are
never returned by the API and never written to logs.

## 7. Code structure

The reasons behind the style are in section 7.3.

```
cmd/leasegate/main.go        reads config, connects, starts the server and jobs
internal/
  config/                   env config + validation
  api/                      HTTP layer
    router.go               all routes in one place
    middleware.go           recover, request id, logging, auth, admin check
    errors.go               writeError: the only way errors reach the client
    requests.go ...         one file per area: handlers
  service/                  business logic, one Service struct
    service.go              type Service struct { db, cfg, ... }
    requests.go policies.go clusters.go groups.go audit.go ...
                            inputs and results (with validate tags) live here,
                            because api imports service, not the reverse
  model/                    documents stored in the metadata database
  identity/                 OIDC login + group sync (entra.go, google.go, oidc.go)
  target/                   everything that talks to managed clusters
    mongodb.go atlas.go     create/drop role and user, run query, kill sessions
    check.go                the admin user check from section 4.2
  secret/                   encrypt/decrypt cluster credentials
web/                        React app (Vite + TypeScript), built and embedded into the Go binary
```

### 7.1 Style

- Flow: middleware -> parse -> validate -> service -> response.
- No repository layer. Services use the MongoDB driver directly.
- Any service code can use any other service code. No access rules between
  services.
- One error type for business errors (status, code, message) and one function
  that writes every error to the client. Raw errors never reach the client.
- `go-playground/validator` tags on request structs. No manual checks for what
  a tag can express. Business rules are checked in the service.
- Every database call has a context with a timeout, from the request context.
- Errors are wrapped with `fmt.Errorf("...: %w", err)` and checked with
  `errors.Is` / `errors.As`.

### 7.2 Handler example

```go
func (h *Handler) CreateRequest(w http.ResponseWriter, r *http.Request) {
	var req CreateRequestBody
	if err := decode(r, &req); err != nil { // decode = JSON parse + validate
		writeError(w, r, err)
		return
	}
	res, err := h.svc.CreateRequest(r.Context(), currentUser(r), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}
```

### 7.3 Choices, and why

| We use | Why |
|---|---|
| `net/http` with Go 1.22+ route patterns | Enough for us, one less dependency |
| `log/slog` | Standard library |
| The official MongoDB Go driver v2 | We manage MongoDB anyway |
| One concrete `Service` struct, methods in files by area | Every method can call every other method with no wiring. Interfaces only where there are real multiple implementations (`target` kinds) |
| Dependencies injected as fields of `Service`, no globals | One way, easy to test |
| Stable error codes + English message | Open source; the UI can translate by code |
| The MongoDB client default timeout; only slow work sets its own | Less repeated code, same safety |
| Inputs and results defined in `service` | They belong to the service; avoids an import cycle |
| Small packages named by what they do | Avoid a junk drawer. A helper used by one package stays in that package |
| Tests from day one | See below |

### 7.4 Tests and checks

- Unit tests for pure logic: policy matching, approval rules, status changes.
- Integration tests against a **real MongoDB** in Docker: create user, log in
  as it, check allowed and denied actions, expire, revoke. These are the most
  important tests, because the product is about real MongoDB rights.
- The admin user check (section 4.2) is tested against an admin user with
  missing privileges, to see the right step fail.
- CI: `go vet`, `golangci-lint`, `go test ./...`, the web build and its lint.

## 8. Configuration

Only what is needed to start. Everything else is set in the UI and stored in
the metadata database (8.5).

| Env var | Meaning |
|---|---|
| `LEASEGATE_DATABASE_URI` | metadata database connection string (required) |
| `LEASEGATE_DATABASE_NAME` | metadata database name, default `leasegate` |
| `LEASEGATE_SECRET_KEY` | 32-byte key (base64) that encrypts stored secrets and cookies (required; `openssl rand -base64 32`). Changing it makes stored secrets unreadable |
| `LEASEGATE_SECRET_KEY_FILE` | a file with the same key, for Docker secrets. Safer than the variable, because `docker inspect` shows variables. Set only one of the two |
| `LEASEGATE_PUBLIC_URL` | where users open leasegate, for example `https://jit.example.com` (required). Gives the OIDC redirect URIs `<url>/api/auth/callback/<idp id>` and the links in emails. Must be https; http only for localhost |
| `LEASEGATE_PASSWORD_LOGIN` | `true` allows login without SSO (5.1). Default `false` |
| `LEASEGATE_ADMIN_EMAIL`, `LEASEGATE_ADMIN_PASSWORD` or `LEASEGATE_ADMIN_PASSWORD_FILE` | the first admin, only with password login and only until setup is finished (5.1) |
| `LEASEGATE_LISTEN` | listen address, default `:8080` |
| `LEASEGATE_TRUSTED_PROXIES` | IP ranges of the reverse proxy in front of leasegate. Only from these do we believe `X-Forwarded-For` (9.3). Empty (default): never |
| `LEASEGATE_MONITOR_LISTEN` | listen address of the monitoring port, default `127.0.0.1:9464` (`:9464` in the Docker image; not 9090, which Prometheus itself uses). It serves the monitoring page (8.2) and `/metrics` (8.4), and answers 404 until an admin turns them on in the UI |
| `LEASEGATE_LOG_LEVEL` | `info` or `debug`. Optional: if set, it wins over the UI, for when nobody can log in (8.3) |

The database name is its own setting, not the path in the connection string,
because the path also changes which database MongoDB checks the password in.

Health checks, for Docker, Kubernetes and load balancers:

| Path | 200 means | When it fails |
|---|---|---|
| `GET /livez` | the process answers. It checks nothing else | restart the container |
| `GET /readyz` | the metadata database answers, and the server is not shutting down | send no traffic, do not restart |

- They are separate, because a restart does not help when the database is down.
- Managed clusters, IdPs and the mail server are not part of them: one broken
  company database must not take leasegate down. They are on the monitoring
  page (8.2).
- On shutdown the listener closes first, so `/readyz` fails; then running
  requests finish.
- They show no details and need no login.
- The image has no shell or curl, so Docker's `HEALTHCHECK` runs
  `leasegate health`, which calls `/readyz`.

### 8.1 Delivery

One Go binary with the web app embedded, and an open source Docker image. The
company needs only Docker and a domain.

- Image: `ghcr.io/bdemirpolat/leasegate`, for amd64 and arm64. It holds only
  the binary and the CA certificates, and does not run as root.
- A git tag `v1.2.3` builds and pushes the image from GitHub Actions, as
  `1.2.3` and `latest`. Nobody pushes images by hand.
- The same image goes to Docker Hub when the repository holds a Docker Hub
  user name and token.
- The base images are pinned to digests; Dependabot updates them.
- The repo has a ready `deploy/docker-compose.yml` with three services:
  leasegate, its metadata MongoDB (single-node replica set, not reachable from
  outside), and Caddy, which gets the HTTPS certificate for the domain.
- The company writes the domain, the secret key and the database password in a
  `.env` file, points the domain to the server, and runs
  `docker compose up -d`. The setup token is in `docker compose logs`.
- A company that already has a MongoDB or a reverse proxy runs only the image.
- `deploy/quickstart/docker-compose.yml` is for one computer, with nothing to
  fill in: leasegate and its MongoDB, password login, the secret key and the
  first password made on the first start. No Caddy and no domain.
- `docs/install/` has one guide for each way, and one for coding agents that
  install it: they ask the developer first.
- The docs say: back up the metadata database and the secret key. Without the
  key, the stored cluster credentials and secrets cannot be read.

### 8.2 Monitoring page

A small page for the people who run the server, on its own port. It shows the
state of the leasegate process, not of the managed databases:

- CPU, memory, goroutines (running tasks in Go), uptime, version
- incoming requests: count, per second, errors, slow ones, per route
- outgoing calls: metadata database, managed clusters, IdPs, mail server:
  count, errors, time
- health: metadata database reachable, last run of the revoke job, grants that
  are past their expiry but not revoked yet

Rules:

- It is off until an admin turns it on in the UI (8.5). leasegate then makes a
  password and shows it once; only its hash is stored. The page and `/metrics`
  ask for it with HTTP Basic auth, which browsers and Prometheus both support.
  So it does not need the SSO, and works when the SSO is broken. Only the
  password is checked. The UI, the login prompt and the docs name the user
  `admin`, because a browser asks for a name.
- The compose file opens the port only on `127.0.0.1` of the server. From
  outside, use an SSH tunnel: this port has no HTTPS.
- It only reads. It never shows user names, emails, queries, request bodies,
  secrets or full URLs: routes are shown as patterns (`/api/requests/{id}`).
- Numbers live in memory: they are per server and start again after a restart.
  For history and graphs, use Prometheus (8.4).
- One plain HTML page that refreshes itself. It reads the same metrics as
  `/metrics`, so nothing is counted twice. It also works when the login or the database is
  broken, because that is when it is needed most.

### 8.3 Logs

One JSON line per event, written to standard output with `log/slog`. Docker,
Kubernetes or systemd collects them. The app writes no log files.

The level says what the operator must do, not which HTTP status it was:

| Level | Meaning | Examples |
|---|---|---|
| fatal | The server cannot run. Log it as an error and stop with exit code 1 (`slog` has no fatal level) | wrong config, metadata database not reachable on start, port in use |
| error | Something important failed and a person must look | temporary user could not be deleted after its time, stored secret cannot be decrypted, any 500 |
| warning | Something is wrong, but the app goes on or tries again | IdP or mail server did not answer once, wrong setup token, many wrong 6-digit codes |
| info | Normal, important events | started, stopped, login, cluster added, request approved, temporary user created or deleted |
| debug | Only to find a problem | see below |

How to pick the level:

- Ask: "does this stop a flow we must be able to trust?" If yes, it is an
  error, whatever the status code.
- A 4xx **we send** is the caller's mistake. Most are normal (a wrong field, a
  session that ended) and go to debug. Ones that can mean an attack or a setup
  problem are warnings: refused cross-site request, no permission, too many
  wrong codes.
- A 4xx **we receive** is usually our problem. A 401 or 400 from an IdP while
  logging in with our client secret means nobody can log in: error. The same
  from a managed cluster while deleting a temporary user: error.
- A failed call that we try again is a warning. When we give up, it is an
  error. Deleting a temporary user is special: after its expiry time has
  passed by one minute, every failure is an error.
- One problem, one log line. No "start" and "done" lines, no line for every
  successful request, no health checks. Those numbers are in the metrics.
- Every line of a request has its request ID, so the lines can be put together.

**Debug mode** (turned on in the UI, 8.5) also logs every request (method,
route, status, time, user ID), every outgoing call (where, time, result), each
step of login, approval, create and revoke, and the job runs. A log line
says when debug is turned on or off, and by whom.

Never in a log, also not in debug: passwords, tokens, cookies, 6-digit codes,
secrets, connection strings, request bodies, query text or results. The one
exception is the setup token, because the log is how the operator gets it.

The log is not the audit log. Who did what is in `audit_events`.

**Size.** A container cannot limit its own Docker log, so the limit is set
where it starts:

- `deploy/docker-compose.yml` sets it for all three services: Docker's `local`
  log driver, `max-size: 64m`, `max-file: 4`. So at most 256 MB each.
- The docs give the same options for `docker run`, and say how to limit logs
  with systemd and Kubernetes. They say clearly: with Docker's default
  settings, logs grow with no limit.

### 8.4 OpenTelemetry and Prometheus

OpenTelemetry (OTel) is the industry standard for metrics and traces. A trace
shows one request from start to end: which steps it had and how long each took.
We measure everything **once**, with the OTel Go SDK, and give it out in two
ways. A company can use none, one or both:

| | Prometheus | OpenTelemetry |
|---|---|---|
| Who connects | Prometheus calls us | we send to their collector |
| Address | ours, fixed: `GET /metrics` on the monitoring port | theirs, entered in the UI |
| Gives | metrics | metrics and traces |
| Works with | Prometheus, Grafana | any OTLP receiver: OTel Collector, Grafana, Datadog, Elastic... |

**Metrics**: process and Go runtime, incoming requests, outgoing calls, jobs,
pending requests, active grants, expired grants not deleted yet, log lines per
level. The monitoring page (8.2) reads the same numbers.

**Traces**: a middleware starts one for each request (not for health checks and
static files). Inside are steps for the metadata database, managed clusters,
IdPs, the mail server, and the jobs. If the caller is a trusted proxy (9.3)
that already started a trace, we continue it. Log lines get the trace ID, so a
log line and its trace can be found together.

**What may leave the server**: this data goes to other systems, so the rules
for logs (8.3) apply, and more:

- Labels and attributes hold only short fixed lists: route pattern, method,
  status, IdP id, cluster id. Never a user, an email, a full URL, a query or a
  secret. Each new label value also makes a new series and fills the memory.
- Never the host or port of a managed cluster (9.1). So we do **not** use the
  ready MongoDB package (`otelmongo`): we checked its code, and it always sends
  the host and port. We write these few steps ourselves, with only the cluster
  id and the kind of work.

**Sending to a collector**

- Protocol: OTLP over HTTP. Not gRPC: one is enough, and every collector
  supports it.
- It runs in the background, with a limited queue. If the collector is slow or
  down, data is thrown away and leasegate works normally. We log one warning
  when it stops working and one line when it works again.
- Turning it on or off, or changing it, works without a restart.
- Logs are not sent through OTel. They stay on standard output, and a collector
  can read them there. The Go packages for OTel logs are not stable yet.

The README gives an example Prometheus config and alerts for the important
cases: an expired temporary user still exists, the revoke job stopped. Still to
do: an OTel Collector example, a Grafana dashboard file, an error rate alert.

### 8.5 Settings page

Admins manage leasegate from the web app, on one "Settings" page. The values
live in the `settings` collection.

| Section | What an admin can do |
|---|---|
| Email | SMTP settings, send a test email (4.6). Slack, Teams, Telegram later |
| Monitoring page | turn it on or off, make a new password |
| Prometheus | turn `/metrics` on or off, see the address of the port |
| OpenTelemetry | turn it on or off; collector address (https; http only for a private network address, with a warning); extra headers, for example an API key (secret); send metrics, traces or both; which share of the requests to trace (default 10%); "Send test data", which shows if the collector accepted it |
| Query results | how long the result of a query is kept (4.4) |
| Logs | turn debug mode on for 1, 8 or 24 hours; see how to limit the log size |
| About | version, public URL and ports, read-only |

Identity providers, databases, groups and policies have their own pages.

How Prometheus connects: Prometheus calls us, we do not call it (with
OpenTelemetry it is the other way round). So the admin does not enter a
Prometheus address here. They copy our address and config into
Prometheus. Grafana then reads from Prometheus, never from us. The path
`/metrics` is fixed, because every Prometheus setup expects it.

What stays outside the UI, and why:

| Setting | Why |
|---|---|
| Database URI, secret key | Needed to read the settings. Also, the key must not be stored next to what it protects |
| Public URL | Needed before the first login. A wrong value in the UI would lock everyone out |
| Ports | Docker decides which ports are open when the container starts |
| Log size limit | Docker sets it when the container starts. The page shows the exact options |

Rules:

- Only admins can see or change settings. Every change is in the audit log, with
  the old and new value, but never a secret: there it says only "changed".
- Secrets are stored encrypted and never sent back to the browser. An empty
  field keeps the old one.
- Changes work without a restart. Each server reads the settings again every 15
  seconds, so this is also true with several servers. If the metadata database
  is down, a server keeps the last values it read.
- Debug mode turns itself off after the chosen time, so nobody forgets it.

## 9. Security

leasegate holds admin access to production databases. It is a high-value
target, so:

- Cluster credentials are encrypted at rest and never leave the server.
- Temporary passwords are shown once and never stored.
- Temporary users are named `jit_<id>`, so orphans can always be found and
  dropped.
- Sessions are server-side, cookies are `HttpOnly`, `Secure`, `SameSite=Lax`.
  (`Secure` is off only for an `http://localhost` public URL.)
- CSRF: Go's `http.CrossOriginProtection` refuses cross-origin non-GET
  requests, using the `Sec-Fetch-Site` and `Origin` headers browsers send.
  No CSRF token is needed.
- Audit events are insert-only in code. The docs advise copying them to an
  external log system.
- Admin actions (policy, cluster, group changes) are audited too.
- The cluster admin user is **as strong as `root`**, even with the smallest
  role. A user that can grant roles can grant itself `root` (we tested this,
  section 12). The docs must say this clearly, so companies protect it like a
  root password.

- Dependencies: CI runs `govulncheck` and `npm audit` on every change and once
  a week. Dependabot proposes updates. CI merges a Go or npm security fix by
  itself when it is not a major step and every job passed; a person merges all
  other updates. Actions in CI are
  pinned to a commit. npm packages cannot run install scripts (`web/.npmrc`).
- Problems are reported privately (`SECURITY.md`).

### 9.1 The admin credentials of a cluster

This is the most valuable secret we hold: the host, port, user name and
password of a MongoDB user that can create users. All four are secret.

**Write once, never read back**

- An admin enters the connection string once, over HTTPS. After that, nobody
  can see any part of it: not in the UI, the API, the logs, the audit log, an
  email, an error text or the metrics. To change it, enter all of it again.
- Everyone sees only the name of the database, like `prod`.
- Errors of the MongoDB driver can hold a host and port. They are turned into
  our own short reasons (cannot connect, wrong password, missing right, TLS
  problem) before they leave `internal/target`.
- One exception that cannot be avoided: after a request is approved, the
  requester gets a connection string with the host and port, but with the
  temporary user. Without the address they could not connect. It is shown
  once, only to them, and never has the admin user or password.

**Encryption**

- The whole connection string is sealed as one value with AES-256-GCM, with a
  new random nonce each time. The id of the cluster is part of the seal, so a
  value copied to another cluster cannot be opened.
- No RSA. RSA and other public key methods can be broken by a future large
  quantum computer. AES with a 256-bit key is still considered safe then. We
  also do not need public keys here, because the same server seals and opens.
- The main key is never used directly. HKDF makes a separate key from it for
  each kind of secret: clusters, IdP secrets, authenticator apps, cookies,
  query results.
- We use only the Go standard library. We never invent our own encryption.
- The main key is never in the metadata database. So a stolen database or
  backup alone is useless.
- Changing the key: a server command seals everything again with a new key.

**One place that opens it**

- Exactly one function opens a cluster credential: `withCluster(ctx, id, fn)`.
  It reads the sealed value, opens it, connects, gives `fn` only the connected
  cluster, and closes the connection after. The connection string itself never
  leaves this function.
- It is used only to create a temporary user, remove one, and check the
  cluster. Query requests run as a temporary user (4.4), never as the admin.
- A test reads the source code and fails if a second place opens this kind of
  secret.
- Limit: while a connection is open, the password is in the memory of the
  process. Go cannot promise to wipe it. So somebody with root on the server can
  always get it. The measures below make it worth less.

**Less damage if it leaks anyway**

- Own password: after the check, leasegate can change the password of the
  admin user to a random one that no human knows. Then the password the admin
  typed, sent in a chat or saved somewhere is useless. It needs the MongoDB
  action `changeOwnPassword`. On by default, can be turned off when adding the
  cluster. The new password is saved before the change and the old one is kept
  until a login with the new one works, so a crash cannot lock us out.
- Address limit: the docs say to create the admin user with
  `authenticationRestrictions: clientSource`, so MongoDB accepts it only from
  the leasegate server. A stolen password then does not work from elsewhere.
  Both were tested on MongoDB 8.0 (section 12).
- The smallest role (section 12), never `root`. It can still give itself more
  rights, so the password stays critical.
- TLS is required for managed clusters, with certificate check. An admin can
  turn it off per cluster only after a clear warning. Localhost is free.

**Later, if companies ask**: keep the main key in an external key service
(HashiCorp Vault, AWS KMS, Azure Key Vault, Google Cloud KMS), and log in to
MongoDB with a certificate (X.509) instead of a password.

### 9.2 Protection in the browser

**CORS stays off.** The web app and the API come from the same server and the
same address, so the browser needs no CORS. CORS does not protect an API: it
only lets other websites read it. Turning it on would make us weaker. So we send
no `Access-Control-*` headers at all.

What the company enters is `LEASEGATE_PUBLIC_URL`, the one address of the app:

- A request with another `Host` is refused with 421, except the health checks.
  This also stops DNS rebinding, where a bad website points its own domain to
  our server.
- The cookies belong to this host only, and after login we only go to this host.

**CSRF** (another website sends a request with the user's login):

- `SameSite=Lax` cookies and Go's `http.CrossOriginProtection` on every route.
- A GET never changes anything. Login and its callback are the exception, and
  are protected by `state` and the sealed login cookie.
- Request bodies must be `application/json`, so a plain HTML form cannot send
  them. The web app needs no CSRF token.

**Headers on every answer:** a strict Content-Security-Policy (only our own
scripts and styles), `frame-ancestors 'none'` so nobody can put our "Approve"
button inside their page, `X-Content-Type-Options: nosniff`,
`Referrer-Policy: same-origin`, and HSTS when the public URL is https.

### 9.3 Limits

| What | Limit (start value) | Counted per |
|---|---|---|
| Setup token tries | 10 per minute | server |
| Login start and callback | 60 per minute | IP address |
| API with login | 300 per minute | user |
| New access requests | 30 per hour | user |
| Cluster checks and test emails | 10 per minute | user |
| 6-digit codes | 5 wrong, then 15 minutes locked (4.5) | user, in the database |

- Over the limit: `429` with `Retry-After`. The web app shows when to try again.
- Counted per IP only before login. Many people of one office share an IP, so
  that limit is high. After login we count per user.
- Counters are in memory, per server: with two servers the real limit is up to
  double. That is fine here. The 6-digit code must be exact, so it is in the
  database. Old counters are removed, so an attacker cannot fill the memory.
- Never limited: health checks and the job that removes temporary users.
- A request body is at most 1 MB. Reading, writing and idle time are limited.
- This stops password guessing and broken scripts, not a big DDoS attack. The
  docs say: use a firewall or a service like Cloudflare for that, and open
  leasegate only inside the company network or VPN if possible.

### 9.4 Doing something twice (idempotency)

A user can click twice, or the network can fail after the server did the work.
Doing it again must never give two accesses.

| Action | How |
|---|---|
| Approve, reject, cancel, revoke | The database change happens only if the request is still in the expected state. The second one gets `409` and changes nothing |
| Create a request | The web app sends an `Idempotency-Key` header, a random value per opened form. It is saved with the request, unique per user. The same key again returns the first request. The same key with other content: `409` |
| Take access | One request has at most one temporary user. If the answer got lost, the password is gone. "New password" removes the old temporary user and makes a new one. The end time stays the same |
| Remove a temporary user | "User not found" counts as done, so the job can repeat it |
| Add IdP, cluster, local group | The admin picks the id, and it is unique |
| Add a policy | The name is unique per cluster |
| Run a write query (phase 2) | Marked as started before it runs. If the server stops in between, the state is "unknown" and a person decides. Never run again by itself |
| Email | Can come twice (4.6) |

The web app also disables a button while its request is running.

### 9.5 Cache

Cached:

- JS and CSS files: their names change with the content, so the browser keeps
  them for a year. `index.html` is always checked again, so a new version shows
  at once.
- IdP discovery documents and signing keys, in memory, until the IdP changes.
- Settings, for 15 seconds (8.5).

Never cached: sessions, users, groups, rights, policies, requests, approvals.
An old value there would mean access after it was taken away. Reading them
costs a few milliseconds. Every `/api/` answer has `Cache-Control: no-store`.
No Redis: nothing here needs it.

## 10. Phases

1. **Phase 1**: setup flow, OIDC login (Entra, Google, generic) with many
   IdPs, group sync (Entra, Google), local groups, many self-hosted clusters
   with the admin check and cluster managers, policies with multi-step
   approval, 6-digit codes on approval steps, credential requests, expiry and
   revoke, audit log, in-app and email notifications.
   **Phase 1b, before the first release**: limits, browser protection, health
   checks and idempotency (9.2 - 9.5), review of every log line, debug
   mode, log size limit, metrics and monitoring page, Docker image.
   Done except the Docker image and ready compose file.
2. **Phase 2**: query requests, and queries only (Atlas, or no admin user). Done. Left: a dry
   run for writes of people, temporary users on Atlas (Admin API).
3. **Phase 3**: Slack, Teams and Telegram notifications, "requester's manager" as an
   approval step (from the IdP manager field), SCIM, Okta group sync.
4. **Phase 4**: break-glass access (emergency access without approval, with
   strong audit and alerts), reports, audit export.
5. **Phase 5**: optional password login for companies without SSO (5.1). Done.

## 11. Open questions

1. Atlas with queries only is not tested on a real cluster yet.
2. Query results are limited to 100 documents. Is that enough for people?
3. Should a requester be able to extend an active grant, or must they make a
   new request?
4. Atlas: how long does a user created or deleted with the Admin API take to
   work on the cluster? Does `killOp` work on all Atlas tiers? The docs do not
   say. We need a test on a real Atlas project before temporary users on Atlas ship.
5. Connecting an authenticator app needs a fresh IdP login, so a thief with a
   stolen session cannot connect their own phone. Can each IdP force a new
   login and prove it (`max_age`, `auth_time`)? Test Entra ID and Google.
   Proposal if one cannot: an admin confirms the new app before it works.
   Built for now: the leasegate login must be younger than 10 minutes. This
   does not prove that the IdP asked for the password again.
6. If the only IdP breaks (for example its client secret expires), nobody can
   log in to fix it. Decided 2026-12-12: a server command, for people with
   server access, prints a one-time token, valid for 30 minutes. It opens only
   the form to change the client ID and secret of an IdP. It is not a login and
   gives no other rights. It is audited. With password login (5.1), a second
   command prints a new invite link for an admin who lost their password or
   phone.
7. Slack, Teams, Telegram: which permissions does each bot need, and can it
   write to one person? Teams looks like the hardest, because it needs an app in
   the company's tenant. Check the current docs before phase 3.

## 12. Spike results (2026-12-12)

We tested on real MongoDB 7.0.50 and 8.0.40 in Docker: a standalone server, a
3-member replica set, and a sharded cluster with two mongos routers.
Results were the same on both versions.

| Test | Result |
|---|---|
| `dropUser`, then the same open connection runs `find` | Denied at once (`requires authentication`) |
| `dropUser`, then `getMore` on a cursor opened before | Denied at once |
| `dropUser`, then a new login | Fails (`AuthenticationFailed`) |
| `dropRole` only, user still exists | Denied at once |
| `revokeRolesFromUser` only | Denied at once |
| Replica set: drop on primary, user reads from a secondary | Denied after 3-4 ms |
| A query **already running** when the user is dropped | **Keeps running and returns all data** (finished 9 s after the drop) |
| Same, but we run `killOp` on it after the drop | Stopped at once (`Interrupted`) |
| Sharded: drop through mongos A, user works through mongos B | **Still allowed for about 25 s** (user cache, default 30 s) |
| Same, but we run `invalidateUserCache` on mongos B | Denied after 26 ms |
| `killAllSessionsByPattern` with a `users` pattern, even as `root` | Fails: needs the `impersonate` action, which normal roles do not have |
| A user with only `changeOwnPassword` changes its password | Works; the old password fails at once (8.0) |
| A user with a `clientSource` limit logs in from another address | Fails (`AuthenticationFailed`, 8.0) |
| Admin user with only the user/role actions grants itself `root` | Works. The admin user is as strong as `root` |

What this means for the design:

- Revoke must be three steps: drop, kill running operations, clear mongos
  caches (section 4.3). Dropping the user alone is not enough.
- We use `$currentOp` + `killOp`, not `killAllSessionsByPattern`.
- The admin user never needs to read or write data. Queries run as temporary
  users. Its smallest role, tested:

```js
db.getSiblingDB("admin").createRole({
  role: "leasegateAdmin",
  privileges: [
    { resource: { db: "", collection: "" },
      actions: ["createUser", "dropUser", "createRole", "dropRole",
                "grantRole", "revokeRole", "viewUser", "viewRole",
                "changeOwnPassword"] }, // optional, see 9.1
    { resource: { cluster: true },
      actions: ["inprog", "killop", "invalidateUserCache"] },
    // sharded clusters only, to list the mongos routers:
    { resource: { db: "config", collection: "mongos" }, actions: ["find"] },
  ],
  roles: [],
})
```

  The `inprog` and `killop` parts were tested. `invalidateUserCache` was tested
  as `root`, and `config.mongos` was read as `root`; we will test both with this
  exact role in the integration tests.
