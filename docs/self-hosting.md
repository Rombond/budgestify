# Self-hosting

Budgestify is one container and one directory. The image is `ghcr.io/rombond/budgestify`, for amd64 and arm64.

```sh
curl -o docker-compose.yml https://raw.githubusercontent.com/Rombond/budgestify/master/deployments/docker-compose.example.yml
install -d -m 700 -o 65532 -g 65532 /srv/budgestify   # as root
docker compose up -d
```

To build it yourself: `docker build -f deployments/Dockerfile -t budgestify:local .` from the repository. [SECURITY.md](../SECURITY.md)
tells how to check the signature of the published one.

[`deployments/docker-compose.example.yml`](../deployments/docker-compose.example.yml) is a starting point; every setting is
in [configuration](configuration.md). The directory holds every User's data and the key of the bank tokens: only the container's
user (65532) and root should enter it. If you made it with other rights, `chmod 700 /srv/budgestify`.

## The first Admin

The **first person to open an empty server becomes its Admin**, and a new name is public as soon as it has a certificate.
Create your account before the proxy knows the server. The example only listens on the machine itself, so go through SSH:

```sh
ssh -L 8080:127.0.0.1:8080 you@your-server   # then open http://localhost:8080 and register
```

Everyone else joins with an invitation (Settings > Users).

A server that has Users never offers this setup. If it comes back after an upgrade or a move, the server started on an empty
database: do not register, stop it and check that `/srv/budgestify` is still mounted on `/data`.

## HTTPS

Over plain `http://` browsers refuse service workers: the app works, but cannot be installed and gets no push
notification. This is true on a LAN address too. Put a reverse proxy in front, set `BUDGESTIFY_TRUST_PROXY=true` and keep the
public `Host` header. With Caddy:

```
budget.example.com {
	header Strict-Transport-Security "max-age=31536000"
	reverse_proxy 127.0.0.1:8080
}
```

That header (HSTS) tells browsers to refuse plain `http://` for this name for a year. Budgestify leaves it to the proxy, which
holds the certificate: add it once HTTPS works.

A server that stays on the LAN can still have a certificate: own a domain, point its name to the LAN address, and let the
proxy prove ownership by DNS instead of HTTP (Caddy's `tls { dns … }`, with the module of your DNS provider).

## Banks with Plaid

Budgestify uses your own [Plaid](https://plaid.com) account. Set `PLAID_CLIENT_ID`, `PLAID_SECRET` and
`PLAID_ENV=production`. A Trial plan gives a small number of bank logins **for life**: unlinking does not give one back, so do
not link a bank to try things out, use `PLAID_ENV=sandbox`. Two servers must never run on copies of the same database: both
would sync the same logins.

Outside Canada and the US, set `PLAID_COUNTRY_CODES` too, to countries your Plaid account is enabled for. Plaid's Trial plan is for the
US and Canada only: in Europe, use [Enable Banking](#banks-with-enable-banking). Another aggregator can be added to the code: see
[`backend/internal/connector/CLAUDE.md`](../backend/internal/connector/CLAUDE.md).

## Banks with Enable Banking

[Enable Banking](https://enablebanking.com) reaches banks in 30 European countries through open banking (PSD2). Its restricted mode is for
your own accounts, without a contract. Your server must answer on HTTPS.

1. Create an account, then an application in the [control panel](https://enablebanking.com/cp/applications), for the *Production*
   environment. Declare this redirect URL, with the name of your server: `https://budget.example.com/settings/connections/return`.
2. Your browser downloads the private key, a file named after the application's id (`<id>.pem`). Put it in the data directory,
   readable by the container's user only: `chown 65532 <id>.pem && chmod 400 <id>.pem`. Save it apart from the backups, like
   `budgestify.key`.
3. Activate the application by linking your accounts, in the control panel. **Link every account you want in Budgestify**: Enable
   Banking hides the others, and a login that shows none fails, with `NO_ACCOUNTS_ADDED` in the log.
4. Set `ENABLE_BANKING_APP_ID=<id>` and `ENABLE_BANKING_KEY_FILE=/data/<id>.pem`, restart, then Settings > Bank connections.

Good to know:

- A login lasts as long as the bank allows, 180 days for most. Then log in again from the same screen: accounts and lines stay.
- Decide where the accounts go right after linking a bank: many give more than 90 days of history only during the first hour.
- Many banks answer 4 reads a day. Budgestify syncs every 8 hours, which leaves one for the sync button.
- Open banking covers payment accounts. Many banks leave out savings, loans and investments.
- Purchases of a deferred debit card show as pending, for 10 days, until the bank books them with the statement.

## Upgrade

1. Set `BUDGESTIFY_BACKUP_DIR`, or copy the database first (below).
2. Read the [release notes](https://github.com/Rombond/budgestify/releases), then `docker compose pull && docker compose up -d`. Migrations run at start; the log says `database ready schema_version=…`.

Going back to an older version is not possible on an upgraded database: the old version refuses to start. Restore the copy
made before the upgrade.

## Back up and restore

The live database is spread over `budgestify.db`, `budgestify.db-wal` and `budgestify.db-shm`: copying those files while the
server runs may give a damaged copy.

- On demand: `docker exec budgestify /budgestify backup /data/backups/today.db`.
- Every day: `BUDGESTIFY_BACKUP_DIR=/data/backups`. Point Backrest, restic or Borg at **`/srv/budgestify/backups` only**, not at
  the directory above: it also holds the live files, `budgestify.key` and maybe `.env`. The tool has to run as root to read it.
- Save `budgestify.key` once, apart from those backups, in a password manager for example: a copy of the database and the key
  together open the bank tokens. The same goes for `/srv/budgestify/.env` if you made one: it holds your Plaid secret. The
  key is 32 raw bytes: `base64 /srv/budgestify/budgestify.key` prints it as text, and a file with that text works as well.

To restore: stop the container, put the copy in place as `budgestify.db`, delete the `-wal` and `-shm` files, make sure it
belongs to 65532, put `budgestify.key` back, start. If the key is lost, the server refuses to start while encrypted tokens
exist: the rest of the data is intact, but banks have to be linked again.

## Locked out

An Admin makes a reset link under Settings > Users. If no Admin can log in:
`docker exec budgestify /budgestify reset-password LOGIN` prints a new password once, ends every session and removes the linked OIDC identities.

## Is it healthy?

`GET /api/v1/health` answers 200 with the version when the server can read its database, 503 otherwise. The image's own
health check uses it.
