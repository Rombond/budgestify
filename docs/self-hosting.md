# Self-hosting

Budgestify is one container and one directory. No image is published yet: build it from the repository.

```sh
git clone https://github.com/Rombond/budgestify.git && cd budgestify
docker build -f deployments/Dockerfile --build-arg VERSION=$(git rev-parse --short HEAD) -t budgestify:local .
mkdir -p /srv/budgestify && chown 65532:65532 /srv/budgestify
docker compose -f deployments/docker-compose.example.yml up -d
```

[`deployments/docker-compose.example.yml`](../deployments/docker-compose.example.yml) is a starting point; every setting is
in [configuration](configuration.md). The **first person to open the app becomes its Admin**: do it before anyone else can
reach it. Everyone else joins with an invitation (Settings > Users).

## HTTPS

Over plain `http://` browsers refuse service workers: the app works, but cannot be installed and gets no push
notification. This is true on a LAN address too. Put a reverse proxy in front, set `BUDGESTIFY_TRUST_PROXY=true` and keep the
public `Host` header. With Caddy:

```
budget.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

A server that stays on the LAN can still have a certificate: own a domain, point its name to the LAN address, and let the
proxy prove ownership by DNS instead of HTTP (Caddy's `tls { dns … }`, with the module of your DNS provider).

## Banks with Plaid

Budgestify uses your own [Plaid](https://plaid.com) account. Set `PLAID_CLIENT_ID`, `PLAID_SECRET` and
`PLAID_ENV=production`. A Trial plan gives a small number of bank logins **for life**: unlinking does not give one back, so do
not link a bank to try things out, use `PLAID_ENV=sandbox`. Two servers must never run on copies of the same database: both
would sync the same logins.

## Upgrade

1. Set `BUDGESTIFY_BACKUP_DIR`, or copy the database first (below).
2. Build the new image and run `docker compose up -d`. Migrations run at start; the log says `database ready schema_version=…`.

Going back to an older version is not possible on an upgraded database: the old version refuses to start. Restore the copy
made before the upgrade.

## Back up and restore

The live database is spread over `budgestify.db`, `budgestify.db-wal` and `budgestify.db-shm`: copying those files while the
server runs may give a damaged copy.

- On demand: `docker exec budgestify /budgestify backup /data/backups/today.db`.
- Every day: `BUDGESTIFY_BACKUP_DIR=/data/backups`. Point Backrest, restic or Borg at the directory and exclude the three live
  files.
- Keep `budgestify.key` somewhere else: with the database, it opens the bank tokens.

To restore: stop the container, put the copy in place as `budgestify.db`, delete the `-wal` and `-shm` files, make sure it
belongs to 65532, put `budgestify.key` back, start. If the key is lost, the server refuses to start while encrypted tokens
exist: the rest of the data is intact, but banks have to be linked again.

## Locked out

An Admin makes a reset link under Settings > Users. If no Admin can log in:
`docker exec budgestify /budgestify reset-password LOGIN` prints a new password once, ends every session and removes the linked OIDC identities.

## Is it healthy?

`GET /api/v1/health` answers 200 with the version when the server can read its database, 503 otherwise. The image's own
health check uses it.
