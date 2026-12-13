# Installation guide for agents

You are a coding agent and a developer asked you to install leasegate. leasegate
gives temporary, approved access to MongoDB. It will hold connection strings of
production databases, so install it with care.

## Ask first

Do not run or write anything before the developer has answered. Ask these
questions, with the choices, in one message:

1. **Which setup?**
   - **A. Docker Compose, everything included.** I start leasegate and its own
     MongoDB with one command. Nothing to fill in.
   - **B. Your own MongoDB.** I run only leasegate. You give me a replica set or
     Atlas cluster where it can keep its data.
2. **Where?** On this computer only, or on a server that other people use? For a
   server: which domain, and is there a reverse proxy already?
3. **How do people log in?** Company SSO (Entra ID, Google Workspace or another
   OpenID Connect provider), or email and password?
4. **Who is the first admin?** Their email.
5. **Is there a stack to add it to?** For example an existing
   `docker-compose.yml`, Kubernetes or a deploy tool.

For B also ask for the connection string. Ask the developer to write it into
the env file themselves, so that it does not pass through the chat.

## Then install

Follow the guide that matches and use its files as they are:

- A, this computer: <https://raw.githubusercontent.com/bdemirpolat/leasegate/master/docs/install/docker-compose.md>
- A, a server with a domain: the section "Use it on a server" of the same guide.
- B: <https://raw.githubusercontent.com/bdemirpolat/leasegate/master/docs/install/own-mongodb.md>

For an existing stack, copy the services into it and keep their settings:
health check, private database network, read-only file system, log limits.

## Rules

- Never invent a connection string, domain or email. Ask.
- Never print, commit or send away a secret. Put secrets in a file that is in
  `.gitignore`, with mode 600. The one exception: give the developer the first
  password and the setup token, which work only once.
- Never open port 9464 to other computers, and never port 8080 without HTTPS.
- Never run `docker compose down -v` or delete a volume or database without a
  clear yes.
- Do not reuse a database that holds other data for leasegate's own data.
- Ask before you change an existing compose file, proxy or firewall.

## Check

The install is done only when both work:

```sh
docker compose exec leasegate leasegate health   # B: docker exec leasegate leasegate health
curl -fsS http://localhost:8080/api/setup        # on a server: its https address
```

With password login the second one shows `"completed":true`.

## Tell the developer

- The address, and how to log in the first time.
- Where the settings and the encryption key are, and that both need a backup.
- How to update, stop and read the logs.
- What you did not do.
