# leasegate

[![CI](https://github.com/bdemirpolat/leasegate/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/bdemirpolat/leasegate/actions/workflows/ci.yml)
[![CodeQL](https://github.com/bdemirpolat/leasegate/actions/workflows/github-code-scanning/codeql/badge.svg)](https://github.com/bdemirpolat/leasegate/actions/workflows/github-code-scanning/codeql)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/bdemirpolat/leasegate/badge)](https://scorecard.dev/viewer/?uri=github.com/bdemirpolat/leasegate)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Temporary database access for MongoDB, for people and AI agents.** They
request access, others approve the request, and leasegate creates a MongoDB
user that is removed when the time is over. An agent can also work without any
password: it sends queries through leasegate, and every write waits for a
person.

leasegate is open source (MIT) and runs on your own servers.

Website: <https://bdemirpolat.github.io/leasegate/>

> **Status: early development (v0.5.0). Not ready for production.**
> The main flow works and is tested on MongoDB 8.0.
> See [what is missing](#not-there-yet).

## Install

Choose one. All use the image `bdemirpolat/leasegate` (also
`ghcr.io/bdemirpolat/leasegate`), for amd64 and arm64.

### 1. Docker Compose, everything included

leasegate and its own MongoDB with one command. Nothing to fill in.

```sh
curl -fsSLO https://raw.githubusercontent.com/bdemirpolat/leasegate/master/deploy/quickstart/docker-compose.yml
docker compose up -d
docker compose logs setup    # email and password of the first login
```

Open <http://localhost:8080>.
[Full guide, also for a server with a domain and HTTPS](docs/install/docker-compose.md).

### 2. Your own MongoDB

Run only leasegate, and keep its data in your MongoDB or Atlas: a replica set
or sharded cluster, with a user that has `readWrite` on one database.

```sh
docker run -d --name leasegate --env-file leasegate.env \
  -p 127.0.0.1:8080:8080 bdemirpolat/leasegate:latest
```

[Full guide, with the settings file](docs/install/own-mongodb.md).

### 3. Let your coding agent do it

Give it this. It asks you the questions first, then installs.

```text
Read https://raw.githubusercontent.com/bdemirpolat/leasegate/master/docs/install/agent.md
and follow it to install leasegate in my stack.
```

## The problem it solves

Developers often keep a production password "just in case". It never expires,
it is shared in chats, and nobody knows who used it for what.

With leasegate there is no permanent password. Each access has a person, a
reason, an approval, an end time and a line in the audit log.

## How it works

1. A developer asks for access: which collections, read or write, how long,
   and why.
2. The approvers in the policy approve it, step by step.
3. The developer takes the access. leasegate creates a temporary MongoDB user
   with only those rights and shows the password once.
4. When the time is over, leasegate removes the user and stops its running
   queries. Open connections stop working too.

Temporary users need an admin user on the database. You do not have to give
one: see [With or without an admin user](#with-or-without-an-admin-user).

A policy can also be for **one query at a time**: the developer writes the
exact query, and the approvers see it and approve. After the last approval
leasegate runs it, once. Only the developer sees what MongoDB returned, or its
error. Nobody gets a password.

That result is kept encrypted for a short time (30 minutes, an admin can change
it), then deleted.

The form shows ready examples (filter, sort, limit, distinct, group and more),
and agents get the same ones.

## With or without an admin user

You choose this for each database when you add it. It cannot be changed later.

| | With an admin user | Queries only (no admin user) |
|---|---|---|
| Temporary user and password (people or agents) | Yes | No |
| One approved query (people) | Yes | Yes |
| Agents: queries through leasegate, approving agents | Yes | Yes |
| What you give leasegate | A user that can create and remove users | A user that can only read, and one that can write if you want writes |
| Who keeps a query inside the approved collections | MongoDB | leasegate |

**With an admin user**, developers and agents can ask for a temporary user, and
leasegate creates and removes it. This is a strong right: the admin user can
create users with any right. Whoever takes over leasegate controls that
database.

**Queries only** is for teams that do not want to give that right. Read and
write queries still run after the same approval steps. You make the users
yourself and give leasegate their connection strings, for example:

```js
const admin = db.getSiblingDB("admin");
admin.createUser({ user: "leasegate_read", pwd: passwordPrompt(), roles: [{ role: "read", db: "shop" }] });
// Only if you want writes:
admin.createUser({ user: "leasegate_write", pwd: passwordPrompt(), roles: [{ role: "readWrite", db: "shop" }] });
```

leasegate refuses a user that can manage users or the database, a read user
that can write, and a server that answers without a login.

The limit to the approved collections is different here. MongoDB enforces only
read or write. **leasegate itself** keeps a query inside the collections: it
allows only aggregation stages that stay in one collection (no `$lookup`,
`$unionWith`, `$graphLookup`, `$out`, `$merge`) and no server-side JavaScript.
Give the two users access only to the databases people may ask for.

**MongoDB Atlas is always queries only**, because Atlas does not allow creating
users over a database connection. Make the two users in Atlas.

Tested with a self-hosted MongoDB and limited users. **Not yet tested on a real
Atlas cluster.**

## Agents (coding assistants and other programs)

An agent can ask for database access too, without your password.

1. You make an **agent key** on your profile page. It works for 30 days.
2. You add leasegate to the agent as an MCP server (streamable HTTP):
   address `https://your-leasegate/mcp`, header
   `Authorization: Bearer <agent key>`. MCP is the common way agents use
   outside tools.
3. The agent asks for access. A person approves it, like any request.

Agents get access only from **policies written for agents**, so they have none
until an admin writes one. Each agent policy is one of two kinds:

- **Queries through leasegate (safer):** the agent never gets a password. It
  sends one query at a time and leasegate runs it as a temporary user. A read
  returns at most 100 documents and runs at most 10 seconds. **Every write waits
  until a person approves that exact query.** All queries are saved and shown on
  the request page.
  - One write can change at most 100 documents (the policy can set 1 to
    10,000). A bigger one is refused before anybody is asked.
  - An approved `updateMany` or `deleteMany` changes only the documents that
    matched when the agent asked. Documents that match later are not touched.
  - All reads of one request share a limit: 1,000 documents and 5 MB (the
    policy can change both). Then the agent must ask again. The approver sees
    on the request what the agent read, also over the last 24 hours.
  - You can mark **private fields**, for example `email` or `profile.phone`.
    Admins and database managers set them on the Databases page. Agents never
    get them: not in a result, a filter or a sort. leasegate removes them
    before the query runs.
- **Temporary user:** the agent gets a user and password, like a person.
  MongoDB limits collections, rights and time, but leasegate does not see the
  queries.

An agent never has admin rights, and its owner cannot approve its requests.
Removing the key ends its access at once.

### Agents that approve

A team lead or DBA can let their own agent approve **requests for read
access**. This is off by default and needs two switches:

- an admin allows it on a policy step ("Let the approvers' agents approve"),
- the approver allows it on their own agent key.

A step asks for a 6-digit code **or** lets agents approve, never both. The
usual rules stay: only an approver of that step, never their own request. The
audit log shows that the agent did it, and the owner of the agent is told (in
the app, and by email if email is set up). An agent can never approve write
access or a write, only a person can.

Admins and database managers can limit this more per database, under **Agent
approvals**: list sensitive collections that agents never approve, and require
that a person approves too, so agents alone cannot complete a request.

**Know the risk:** an agent reads text written by the person who asks (the
reason). That text can try to trick it into approving. Use this only where a
wrong approval is not a big problem, and give the key to an agent that does
nothing else.

Good to know:
- The read and write limits do not apply to a temporary user, because it
  connects to MongoDB directly.
- Private fields have a price: agents cannot write to a collection that has
  them. In a whole database that has them, agents get no temporary user and
  cannot read views.
- leasegate hides private fields, MongoDB does not. A new field, a copy in
  another collection or a renamed collection is not hidden.
- The read limit counts one request. If you let agents approve requests, an
  agent can get a new limit again without a person.
- What the agent reads, it may send to its AI provider. Give agents only data
  that may leave your company, and mark the other fields as private.
- If a permanent database password is on the same computer, the agent can use
  it and skip leasegate. Remove those passwords.
- Tested with an MCP client connection and with test programs. Not yet tested
  in daily work with different agents.

## Features

- **Login with your company account:** Microsoft Entra ID, Google Workspace or
  any OpenID Connect provider. Several providers at the same time.
  Entra ID and Google are not yet tested with a real tenant.
- **Login without SSO (optional):** password accounts with a required
  authenticator app, for companies without a login provider. Off by default.
- **Your groups:** synced from Entra ID and Google, read at login from other
  OpenID Connect providers, plus local groups.
- **Policies:** who may ask for which collections, for how long, and who
  approves. Several approval steps. Nobody approves their own request.
- **6-digit code:** a step can ask the approver for a code from an
  authenticator app.
- **Many databases:** single servers, replica sets and sharded clusters. Each
  one has its own allowed login providers and managers.
- **Temporary users:** exactly the approved collections and actions. They can
  be ended early, and they end when the person loses the right.
- **Queries only:** for a database where you give no admin user. Approved read
  and write queries, no temporary users.
- **Notifications:** in the app and by email.
- **Audit log:** every login, change, approval, temporary user and agent query.
- **History:** who asked, who approved and every query leasegate ran, with its
  text. Query results are not in it, and neither is what people do with a
  temporary user.
- **Activity:** one page for the last 24 hours: which people and agents had
  access to which databases and collections, as a diagram, queries per hour
  and who approved what.
- **Owner:** the person who does the setup. Only the owner, and the groups or
  people the owner chooses, see History and Activity. Database managers see
  those of their databases. Other admins cannot take the owner's place, and
  the owner can hand the role to another admin.
- **Time zones:** everybody sees times in their own browser's zone. An admin
  chooses the zone the server writes dates in, such as in logs. Default UTC.
- **For operators:** health checks, JSON logs, debug mode from the web app, a
  monitoring page, Prometheus metrics and OpenTelemetry.

## Not there yet

- Temporary users on MongoDB Atlas (it needs the Atlas API)
- A ready Grafana dashboard
- Slack, Teams and Telegram notifications

## Security

### Your connection strings

The connection strings of your MongoDB and Atlas databases are the most
sensitive thing you give leasegate.

- **Only admins can add or replace them.** Every other request to do so is
  refused by the server.
- **Nobody can read them back.** No page and no API returns them, also not to
  an admin. People who manage a database see its name and settings only.
- **Stored encrypted** (AES-256-GCM), one value per database. The key comes
  from `LEASEGATE_SECRET_KEY` and is not in the database. A copy of the
  database alone does not give them away.
- **Only the server uses them**, to make and remove temporary users or to run
  approved queries. They are never logged or sent to a browser, an agent or a
  developer.
- With an admin user, leasegate changes its password to a random one that
  nobody knows (you can turn this off). Users of a queries-only database and
  of Atlas keep the password you gave them.

The limit: whoever has the server's secret key **and** its database can
decrypt them. Protect the server and keep the key apart from backups.

### Everything else

- Client secrets and other stored secrets are encrypted the same way.
- TLS is required to managed databases, unless an admin turns it off.
- Temporary passwords are shown once and never stored.
- Logs hold no passwords, tokens or connection strings.
- Results of approved queries are stored encrypted, shown only to the person
  who asked, and deleted after a short time.
- Query texts stay in leasegate's database. The owner, history viewers,
  approvers of the request and database managers read them, other admins do
  not. They can hold data, for example the documents of an insert. An admin can
  still make themselves a manager of a database: the audit log shows it.
- Password accounts (if turned on) always need a 6-digit code to log in. This
  has had no outside security review.

**Protect leasegate like a database administrator.** The admin user you give
it cannot read data by itself, but it can create users and give them any
right. For a database you add as queries only, and on Atlas, the users you
give it can read, and write if you add a write user.

CI checks the Go and npm packages for known vulnerabilities on every change
and once a week, and Dependabot proposes updates. Security fixes of Go and npm
packages that are not a major step are merged automatically when all CI jobs
pass; a person merges everything else. CI also fuzz tests the code that reads
queries and login links. To report a problem, see
[SECURITY.md](SECURITY.md).

The design and its reasons are in [docs/design.md](docs/design.md).

## What you need

- A MongoDB **replica set or sharded cluster** for leasegate's own data (one
  member is enough). A standalone server does not work.
- The databases to manage, with access control turned on.
- An OpenID Connect provider, or password login turned on.
- A public `https` address. `http` works only on `localhost`.

### The admin user of a managed database

Only needed for temporary users (see
[With or without an admin user](#with-or-without-an-admin-user)).

Create it in `mongosh`, as an administrator, with your own password:

```js
const admin = db.getSiblingDB("admin");
admin.createRole({
  role: "leasegateAdmin",
  privileges: [
    {
      resource: { db: "", collection: "" },
      actions: [
        "createUser", "dropUser", "createRole", "dropRole",
        "grantRole", "revokeRole", "viewUser", "viewRole",
        "changeOwnPassword",
      ],
    },
    {
      resource: { cluster: true },
      actions: ["inprog", "killop", "invalidateUserCache"],
    },
    // Only for sharded clusters:
    // { resource: { db: "config", collection: "mongos" }, actions: ["find"] },
  ],
  roles: [],
});
admin.createUser({ user: "leasegate", pwd: passwordPrompt(), roles: ["leasegateAdmin"] });
```

When you add the database, leasegate tests every step with a test user and
shows what fails.

### Settings

Everything else is set in the web app.

| Variable | Meaning |
|---|---|
| `LEASEGATE_DATABASE_URI` | required. leasegate's own database |
| `LEASEGATE_SECRET_KEY` or `_FILE` | required. 32 bytes in base64: `openssl rand -base64 32`. Keep a copy: without it, stored secrets are lost |
| `LEASEGATE_PUBLIC_URL` | required. The address people open |
| `LEASEGATE_DATABASE_NAME` | default `leasegate` |
| `LEASEGATE_LISTEN` | default `:8080` |
| `LEASEGATE_TRUSTED_PROXIES` | IP ranges of your reverse proxy, so limits see the real client address |
| `LEASEGATE_PASSWORD_LOGIN` | `true` allows login without SSO. Default off |
| `LEASEGATE_ADMIN_EMAIL`, `LEASEGATE_ADMIN_PASSWORD` or `_FILE` | the first admin with password login. They change the password at the first login. Remove them after setup |
| `LEASEGATE_MONITOR_LISTEN` | the port of the monitoring page and `/metrics`, default `127.0.0.1:9464` |
| `LEASEGATE_LOG_LEVEL` | `info` or `debug`. If set, it wins over the web app |

## Try it on your computer

Needs Go, Node.js 24 and Docker.

```sh
docker compose up -d --wait   # MongoDB replica set and two test login servers
cd web && npm ci && npm run build && cd ..
openssl rand -base64 32 > .dev-secret-key   # once; keep it
LEASEGATE_DATABASE_URI='mongodb://root:root@localhost:27017/?replicaSet=rs0' \
LEASEGATE_PUBLIC_URL=http://localhost:8080 \
LEASEGATE_SECRET_KEY="$(cat .dev-secret-key)" \
  go run ./cmd/leasegate       # http://localhost:8080
```

On first start the server log shows a setup token. Open the app, enter it,
choose "Other OpenID Connect provider" and use the values at the top of
`dev/dex.yaml`. Log in as `admin@example.com` (password `password`).

To try the whole flow, start two databases with made-up data:

```sh
docker compose --profile demo up -d --wait
```

Add them in the app with the connection strings at the top of
`docker-compose.yml`. Then log in once as `lead`, `dba`, `dev` and `hr`
(`@example.com`, same password): a group appears after its first member has
logged in. Now you can write a policy as `admin` and ask for access as `dev`.

For web development with hot reload, also run `cd web && npm run dev` and open
http://localhost:5173 (then set `LEASEGATE_PUBLIC_URL=http://localhost:5173`).
It sends `/api` calls to the Go server.

## Running it

- `GET /livez` says the process runs. `GET /readyz` says the database answers.
  `leasegate health` calls `/readyz`, for Docker's `HEALTHCHECK`.
- Logs are JSON lines on standard output. **Set a size limit** where you start
  the server; the Settings page shows the options. All log events are listed in
  [docs/log-events.md](docs/log-events.md).
- **Nobody can log in** (for example an expired client secret): run
  `leasegate repair-idp` on the server and follow the line it prints.
- **The only admin lost the password or phone** (password login): run
  `leasegate reset-login admin@example.com` on the server. It prints a one-time
  link.
- **The owner left:** run `leasegate set-owner admin@example.com` on the
  server. The person must already be an admin.

### Monitoring

All three are off until an admin turns them on in Settings.

- **Monitoring page:** health, requests, calls to other systems and jobs of one
  server.
- **Prometheus:** `GET /metrics` on the same port.
- **OpenTelemetry:** sends metrics and traces to your collector (OTLP over
  HTTP). No users, queries or secrets are sent.

The page and `/metrics` are on their own port with their own password, shown
once. Sign in with the user name `admin` and that password (any user name
works). This port has no HTTPS: keep it on a private network, or use an SSH
tunnel. A Prometheus setup:

```yaml
scrape_configs:
  - job_name: leasegate
    basic_auth: { username: admin, password_file: /etc/prometheus/leasegate-password }
    static_configs:
      - targets: ["127.0.0.1:9464"]
rule_files: [leasegate-alerts.yml]
```

Two alerts worth having (`leasegate-alerts.yml`):

```yaml
groups:
  - name: leasegate
    rules:
      - alert: LeasegateUserNotRemoved
        expr: leasegate_grants_overdue > 0
        for: 2m
      - alert: LeasegateRevokeStopped
        expr: time() - leasegate_revoke_last_success_seconds > 120
```

Tested with our own tests and a fake collector. Not yet tested with a real
Prometheus or OpenTelemetry collector.

### Changing the secret key

Stop all servers, then run once:

```sh
openssl rand -base64 32 > new-secret-key   # keep this file safe
LEASEGATE_NEW_SECRET_KEY_FILE=new-secret-key leasegate change-key   # plus the normal settings
```

Then start the servers with the new key.

## License

[MIT](LICENSE). Anyone can use, change and share it, also in a company and in
sold products. Keep the license text with copies. There is no warranty.
