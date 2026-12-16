<p align="center">
  <img src="frontend/static/icon.svg" alt="Budgestify logo" width="112" height="112">
</p>

<h1 align="center">Budgestify</h1>

<p align="center">
  A self-hosted budget app for households: shared and personal money in one place,<br>
  what is left to live this month, who owes whom, and your investments.
</p>

<p align="center">
  <a href="https://github.com/Rombond/budgestify/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/Rombond/budgestify/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="AGPL-3.0 license" src="https://img.shields.io/badge/license-AGPL--3.0-blue"></a>
  <img alt="Status: pre-alpha" src="https://img.shields.io/badge/status-pre--alpha-orange">
</p>

> [!WARNING]
> **Pre-alpha.** Budgestify is under active development and not ready to hold your real finances yet. The data model
> and API can still change without migration paths between pre-alpha builds.

Budgestify is a single Go binary with the web app built in, plus native iOS and Android apps later. It is made for
people who share part of their money: a couple, a flat share, or friends on a trip. Each person keeps private accounts,
the household shares joint accounts and common expenses, and Budgestify tells everyone what is left to live this month
once the recurring charges are counted.

## Features

Legend: ✅ done · 🚧 in progress · 📅 planned for 1.0

- ✅ **Households and members**: one person can belong to several households (home, a trip with friends). Members join
  by invitation and accept it.
- ✅ **Accounts**: personal or joint, any currency, checking, savings, credit card, loan, investment.
- ✅ **Transactions and transfers**: categories in an unlimited tree, tags, notes, transfers across currencies, and a
  full change history. Personal lines stay private; every line on a joint account is visible to the household, with a
  "personal charge" marker for what one member owes back.
- ✅ **Sign-in**: local accounts and OpenID Connect (Authelia, Authentik, Keycloak…), closed registration with
  invitations.
- 🚧 **Web app**: installable PWA, English and French, light and dark.
- 📅 **Recurring charges and "left to live"**: rent, salaries, subscriptions with real periodicities (monthly, yearly,
  every two years, last business day…), a monthly-equivalent view, and scenarios ("what if one salary stops?").
- 📅 **Caps** per category, at any depth of the tree, with alerts.
- 📅 **Splitting**: equal, income-proportional, fixed shares or exact amounts; member balances and the smallest set of
  settlements.
- 📅 **Bank connections** through [Plaid](https://plaid.com) (bring your own keys), direct APIs, and CSV/OFX import.
- 📅 **Investments**: positions, operations, prices, performance, TFSA/RRSP/FHSA contribution room, net worth.
- 📅 **Reports**: spending by category, planned vs actual, savings per member, net worth over time.
- 📅 **Native iOS and Android apps** with push notifications.

## Run it

Budgestify is not released yet. To try the current development build:

```sh
git clone https://github.com/Rombond/budgestify.git
cd budgestify
make dev        # backend on 127.0.0.1:8080, web on http://localhost:5173
```

Requires Go (see `backend/go.mod`) and Node 24. The first person to open the app creates the admin account.

A Docker image and a compose file will be published with the first alpha.

## Configuration

| Variable | Default | Purpose |
|---|---|---|
| `BUDGESTIFY_ADDR` | `:8080` | Listen address |
| `BUDGESTIFY_DATABASE_URL` | `sqlite:data/budgestify.db` | Database (SQLite now, PostgreSQL before 1.0) |
| `BUDGESTIFY_BACKUP_DIR`, `_KEEP` | –, `7` | Directory for a consistent copy of the database every day and before each migration, and how many of each to keep. Off by default, see [Backups](#backups) |
| `BUDGESTIFY_TRUST_PROXY` | `false` | Set to `true` behind a reverse proxy (client IP, secure cookies). The proxy must keep the public `Host` header. |
| `BUDGESTIFY_OIDC_ISSUER`, `_CLIENT_ID`, `_CLIENT_SECRET`, `_REDIRECT_URL` | – | Enable OpenID Connect sign-in |
| `BUDGESTIFY_OIDC_AUTO_CREATE` | `false` | Create a user on first OIDC sign-in |
| `BUDGESTIFY_NTFY_HOSTS` | – | Comma-separated origins (`https://ntfy.example.com`, `http://ntfy.lan:8080`) of ntfy servers users may add, besides `https://ntfy.sh` |
| `BUDGESTIFY_FX_FETCH` | `on` | `off` stops the background fetch of exchange rates (Bank of Canada, ECB); stored and forced rates still apply |
| `BUDGESTIFY_PRICES` | `off` | Where the daily Prices of held Securities come from: `off` (default: nothing leaves the server, Positions are valued with your own buys and sales), `yahoo` (opt-in: sends the symbols you hold to Yahoo Finance's public chart endpoint, no key), `fake` (invented Prices, development only) |
| `BUDGESTIFY_OUTBOUND_PRIVATE_HOSTS` | – | Comma-separated exact origins (host and port) allowed to resolve to private addresses (a ntfy server or push relay on the LAN). Never opens a whole host |
| `BUDGESTIFY_PUSH_RELAY_URL`, `_KEY` | – | Self-hosted push relay for the native apps (both or neither); plain `http` only for an origin listed above. See ADR 0009 for the relay app it needs |

### Locked out

An Admin makes a reset link under Settings > Users. If no Admin can log in, run
`docker exec budgestify /budgestify reset-password LOGIN` on the server: it prints a new password once.

### Backups

The SQLite database is spread over several files while the server runs: a tool that copies the data directory may get a
damaged copy. Give it a consistent one instead:

- on demand: `docker exec budgestify /budgestify backup /data/backups/today.db`;
- every day: set `BUDGESTIFY_BACKUP_DIR=/data/backups`, and exclude `budgestify.db`, `budgestify.db-wal` and
  `budgestify.db-shm` from your backup tool (Backrest, restic, Borg…), which then saves the copies.

To restore: stop the server, replace `budgestify.db` with the copy, delete `budgestify.db-wal` and `budgestify.db-shm`,
make sure the file belongs to the container's user (65532), start. Restore `budgestify.key` too: without it the
server refuses to start when bank connections or notification channels hold encrypted tokens. A copy made by a newer
version needs that version.

**Secret key.** Notification channel tokens (and bank access tokens) are encrypted with a key that is now created at every first start, as `budgestify.key` next to the database, unless `BUDGESTIFY_SECRET_KEY_FILE`, `BUDGESTIFY_SECRET_KEY` or `BUDGESTIFY_SECRET_PASSPHRASE` is set. Back it up apart from the database: without it the stored tokens are unreadable, and the server refuses to start when encrypted secrets exist and the key is missing.

## Tech

Go (chi, oapi-codegen, SQLite) · SvelteKit + shadcn-svelte · OpenAPI 3.1 as the single source of truth for the server
and every client · money stored as integer minor units ([ADR 0001](docs/adr/0001-money-as-integer-minor-units.md)).

Architecture decisions live in [`docs/adr/`](docs/adr), the domain vocabulary in [`GLOSSARY.md`](GLOSSARY.md).

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md). Please report vulnerabilities privately, as described in
[SECURITY.md](SECURITY.md).

## License

[GNU Affero General Public License v3.0](LICENSE). If you run a modified Budgestify as a service for others, you must
share your changes with them.
