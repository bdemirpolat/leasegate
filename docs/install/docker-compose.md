# Install with Docker Compose (everything included)

One command starts leasegate (web app and server) and its own MongoDB. You fill
in nothing. You need only Docker.

## Start

```sh
mkdir leasegate && cd leasegate
curl -fsSLO https://raw.githubusercontent.com/bdemirpolat/leasegate/master/deploy/quickstart/docker-compose.yml
docker compose up -d
docker compose logs setup
```

The last command shows the email and password of the first login. Open
<http://localhost:8080>, log in (leave the code empty the first time), then
choose your own password and connect an authenticator app.

## What it made

| Part | What it is |
|---|---|
| `leasegate` | the web app and the server, on `127.0.0.1:8080` |
| `mongo` | leasegate's own data. No published port; only leasegate reaches it |
| `secrets` volume | the encryption key and the first password, made on the first start |

The monitoring page and `/metrics` are on `127.0.0.1:9464`, off until you turn
them on in Settings.

## Change a setting

Put these in a `.env` file next to `docker-compose.yml`, then run
`docker compose up -d` again.

| Variable | Default |
|---|---|
| `LEASEGATE_ADMIN_EMAIL` | `admin@example.com`. Set it before the first start |
| `LEASEGATE_PORT` | `8080` |
| `LEASEGATE_MONITOR_PORT` | `9464` |
| `LEASEGATE_PUBLIC_URL` | `http://localhost:<port>` |
| `LEASEGATE_VERSION` | `latest` |

## Daily work

```sh
docker compose logs leasegate                                        # logs
docker compose pull && docker compose up -d                          # update
docker compose down                                                  # stop, keep data
docker compose exec leasegate leasegate reset-login admin@example.com  # lost password or phone
```

`docker compose down -v` deletes the data **and** the encryption key.

## Back up

Back up both volumes, `leasegate_mongo-data` and `leasegate_secrets`, and keep
the two copies in different places. Without the key, the stored connection
strings cannot be read.

## Use it on a server

This setup is for the computer it runs on: it has no HTTPS. For a team, use
[`deploy/docker-compose.yml`](../../deploy/docker-compose.yml), which adds Caddy
and an HTTPS certificate for your domain:

```sh
git clone https://github.com/bdemirpolat/leasegate.git
cd leasegate/deploy
cp .env.example .env    # then fill it in
chmod 600 .env
docker compose up -d
docker compose logs leasegate    # the setup token
```

Point the domain to the server first (ports 80 and 443). Tested on one computer
with a local certificate, not yet with a real domain.
