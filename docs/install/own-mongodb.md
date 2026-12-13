# Install with your own MongoDB

Run only leasegate (web app and server, one image) and keep its data in a
MongoDB that you already have, for example a small database on MongoDB Atlas.

This database holds leasegate's own data. The databases that leasegate manages
are added later, in the web app.

## What you need

- Docker.
- A MongoDB **replica set or sharded cluster**. One member is enough. Every
  Atlas cluster is a replica set. A standalone server does not work, because
  leasegate uses transactions.

## 1. Make a database user

leasegate needs `readWrite` on one database, `leasegate`, and nothing else.

On Atlas: add a database user with the role `readWrite` on the database
`leasegate`, and add the address of your server to the IP access list.

On your own MongoDB, in `mongosh`:

```js
db.getSiblingDB("admin").createUser({
  user: "leasegate_app",
  pwd: passwordPrompt(),
  roles: [{ role: "readWrite", db: "leasegate" }],
});
```

## 2. Write `leasegate.env`

```sh
# Atlas: mongodb+srv://leasegate_app:PASSWORD@your-cluster.mongodb.net/?authSource=admin
# Special characters in the password must be percent-encoded. No quotes.
LEASEGATE_DATABASE_URI=mongodb://leasegate_app:PASSWORD@db1.internal:27017/?replicaSet=rs0&authSource=admin

# openssl rand -base64 32   Keep a copy: without it stored secrets are lost.
LEASEGATE_SECRET_KEY=

# Where people open leasegate: https, or http for localhost only.
LEASEGATE_PUBLIC_URL=http://localhost:8080

# Without SSO, add these three. The password (12 characters or more) is changed
# at the first login.
# LEASEGATE_PASSWORD_LOGIN=true
# LEASEGATE_ADMIN_EMAIL=you@example.com
# LEASEGATE_ADMIN_PASSWORD=
```

Keep the file private: `chmod 600 leasegate.env`. To use another database name,
set `LEASEGATE_DATABASE_NAME` and give the user `readWrite` on it.

## 3. Run it

```sh
docker run -d --name leasegate --restart unless-stopped \
  --env-file leasegate.env \
  -p 127.0.0.1:8080:8080 -p 127.0.0.1:9464:9464 \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  --log-opt max-size=10m --log-opt max-file=5 \
  bdemirpolat/leasegate:latest
docker logs leasegate
```

The image is also at `ghcr.io/bdemirpolat/leasegate`, for amd64 and arm64. In
production, use a version such as `0.3.0` instead of `latest`.

With SSO, the log shows a one-time setup token. Open the app, enter it and add
your identity provider. With password login, log in with the email and password
from the file, then remove those two lines.

## HTTPS

The ports above are open on this computer only. For other people, put your
reverse proxy with HTTPS in front of port 8080, set `LEASEGATE_PUBLIC_URL` to
its `https` address, and set `LEASEGATE_TRUSTED_PROXIES` to the proxy's address,
so limits count each person on their own. Keep port 9464 private: it has no
HTTPS.

Tested with a local replica set and a user with only these rights. Not yet
tested on a real Atlas cluster.
