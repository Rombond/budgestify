# Configuration

Every setting is an environment variable. The server also reads a `.env` file (`BUDGESTIFY_ENV_FILE`); a variable already
set wins. A wrong value stops the server with a message that names it.

## Server

| Variable | Default | Purpose |
| --- | --- | --- |
| `BUDGESTIFY_ADDR` | `:8080` | Listen address |
| `BUDGESTIFY_DATABASE_URL` | `sqlite:data/budgestify.db` (`sqlite:/data/budgestify.db` in the image) | Database. SQLite only for now |
| `BUDGESTIFY_ENV_FILE` | `.env` (`/data/.env` in the image) | File of settings to read; missing is fine |
| `BUDGESTIFY_TIMEZONE` | `UTC` | Time zone (`America/Toronto`) of the Households that have not chosen one, and of a User without Household |
| `BUDGESTIFY_TRUST_PROXY` | `false` | `true` behind a reverse proxy that overwrites `X-Forwarded-For` and `X-Forwarded-Proto` and keeps the public `Host` header |
| `BUDGESTIFY_REQUIRE_TWO_FACTOR` | `off` | `on` asks two-factor login of everyone who has a password: until they turn it on, they only reach their security settings. Recommended on the Internet. A login through the OpenID Connect provider is left to its own two-factor |
| `BUDGESTIFY_BACKUP_DIR` | none | Directory for a consistent copy of the database every day and before each migration |
| `BUDGESTIFY_BACKUP_KEEP` | `7` | How many copies of each kind to keep |

## Sign-in with OpenID Connect

Off until the issuer is set.

| Variable | Default | Purpose |
| --- | --- | --- |
| `BUDGESTIFY_OIDC_ISSUER` | none | Issuer URL of the provider (Authelia, Authentik, Keycloak…) |
| `BUDGESTIFY_OIDC_CLIENT_ID`, `BUDGESTIFY_OIDC_CLIENT_SECRET` | none | The client made for Budgestify at the provider |
| `BUDGESTIFY_OIDC_REDIRECT_URL` | none | `https://<host>/api/v1/auth/oidc/callback` |
| `BUDGESTIFY_OIDC_AUTO_CREATE` | `false` | `true` creates a User at the first sign-in of an unknown identity |

## Secret key

It encrypts the bank access tokens, the tokens of notification channels and the two-factor secrets. Give **one** source, or none: a key is then
created as `budgestify.key` next to the database. Without its key the server refuses to start when something is encrypted.

| Variable | Default | Purpose |
| --- | --- | --- |
| `BUDGESTIFY_SECRET_KEY_FILE` | none | File that holds the key |
| `BUDGESTIFY_SECRET_KEY` | none | The key itself, 32 bytes in base64 (`openssl rand -base64 32`) |
| `BUDGESTIFY_SECRET_PASSPHRASE` | none | Passphrase the key is derived from |
| `BUDGESTIFY_SECRET_KEY_PREVIOUS`, `BUDGESTIFY_SECRET_KEY_PREVIOUS_FILE` | none | Former keys (comma-separated base64, or a file), to change the key: they only open what they encrypted |

## Banks

Off without credentials. See self-hosting for [Plaid](self-hosting.md#banks-with-plaid) and
[Enable Banking](self-hosting.md#banks-with-enable-banking). Both can run together.

| Variable | Default | Purpose |
| --- | --- | --- |
| `PLAID_CLIENT_ID`, `PLAID_SECRET` | none | Your own Plaid credentials |
| `PLAID_ENV` | `sandbox` | `sandbox` or `production` |
| `PLAID_COUNTRY_CODES` | `CA,US` | Countries whose banks Plaid offers, such as `FR,DE`. Your Plaid account must be enabled for each |
| `ENABLE_BANKING_APP_ID` | none | Id of your own Enable Banking application (Europe) |
| `ENABLE_BANKING_KEY_FILE` | none | File that holds the application's private key (the `.pem` you got when registering it) |
| `BUDGESTIFY_CONNECTOR` | none | `fake` invents banks, for development. Never on a real server |

## Prices and exchange rates

| Variable | Default | Purpose |
| --- | --- | --- |
| `BUDGESTIFY_FX_FETCH` | `on` | `off` stops fetching exchange rates (Bank of Canada, ECB); stored and forced rates still apply |
| `BUDGESTIFY_PRICES` | `off` | `yahoo` fetches daily Prices and sends the symbols and ISINs you hold to Yahoo Finance; `off` sends nothing; `fake` invents them, for development |

## Notifications

| Variable | Default | Purpose |
| --- | --- | --- |
| `BUDGESTIFY_VAPID_PUBLIC`, `BUDGESTIFY_VAPID_PRIVATE` | generated | Web Push key pair. Changing it makes every browser subscribe again |
| `BUDGESTIFY_VAPID_SUBJECT` | the project's URL | `mailto:` or `https:` contact given to the push services |
| `BUDGESTIFY_PUSH_HOSTS` | none | More push service hosts to allow, comma-separated; `*` allows any (see ADR 0007 for the risk) |
| `BUDGESTIFY_NTFY_HOSTS` | none | ntfy servers Users may add besides `https://ntfy.sh`, as origins, comma-separated |
| `BUDGESTIFY_OUTBOUND_PRIVATE_HOSTS` | none | Exact origins (host and port) allowed on a private address, such as a ntfy server on the LAN |
| `BUDGESTIFY_PUSH_RELAY_URL`, `BUDGESTIFY_PUSH_RELAY_KEY` | none | Self-hosted push relay for the native apps, both or neither (ADR 0009) |
| `BUDGESTIFY_PUSH_TEXT` | `on` | `off`: alerts on the native apps show a generic text ("A Due item is overdue."). When on, the relay and Apple or Google can read the name of the charge, Category or bank, never an amount |
