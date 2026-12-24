# 0009 — Notification channels and Push relay

**Status:** accepted (2026-11-19)

## Context
Web Push (ADR 0007) needs a browser and a push service. Users also want alerts on ntfy or Telegram, and the native
apps (later) need a way to receive alerts without Apple/Google credentials inside Budgestify.

## Decision
- **Notification channels** (glossary) per User: `ntfy` (server URL, default https://ntfy.sh, topic, optional access
  token) and `telegram` (bot token, chat id). At most 10 per User; each can be turned off and tested on its own
  (`POST /notifications/channels/{id}/test`, 30 s per channel, 502 `channel_failed` with a short reason).
- **Push relay:** a self-hosted service the Admin configures with `BUDGESTIFY_PUSH_RELAY_URL` and `_KEY` (both or
  neither; plain `http` only when its origin is in `BUDGESTIFY_OUTBOUND_PRIVATE_HOSTS`). The server POSTs
  `{base}/v1/push` with `Authorization: Bearer <key>` and `{platform, token, event, id, lang, title, body}`, plus
  `sandbox: true` for a device registered by an iOS app signed for development (Apple's sandbox push service).
  Only a 200 `{"status":"sent"}` is success; **only `{"status":"invalid_token"}` deletes a device** (a 404 is a
  wrong relay URL, a plain failure). Any other answer is a failure whose short reason keeps the relay's sanitised
  `error` text. Native apps register their token (`POST /notifications/devices`, ios | android, formats of the relay:
  iOS `^[0-9a-fA-F]{64,200}$`, Android `^[A-Za-z0-9:_-]{20,1000}$`; at most 20 per User); without a relay the routes
  answer 503 `relay_unavailable`. A device records the session that registered it (logout deletes it, an expired
  session keeps it, like Web Push); a token of another User moves to the current one and session. Only device-specific
  failures count (a relay 4xx other than 401/403/404/429, such as 400 for a bad token; never transport errors,
  timeouts, 5xx or relay-wide 4xx): after 5 in a row, with no success for 7 days (or never accepted and older than
  7 days), the next sweep deletes the device. A success resets the count. Logging in on a client that holds a session
  replaces it and deletes its devices too. Tokens are stored plain and never
  returned.
- **Relay app configuration (required):** the key must belong to an app (say `budgestify`) with `free_text: true`
  (otherwise `title` and `body`, which carry the localised text, are ignored) and templates for every event this
  server sends: use `deployments/push-relay-budgestify.yaml`. The relay rejects an event with no template. Run `relay check` after editing its config.
- **Who reads the text (#206):** `title` and `body` pass through the relay, then Apple or Google, in clear. They name a
  charge, a Category or a bank, never an amount. `BUDGESTIFY_PUSH_TEXT=off` leaves both out, so the device shows the
  relay's generic template of the event. On by default: a generic alert must be opened to know what it is about. The
  setting is the Admin's, next to the relay's own.
- **Secrets at rest:** the ntfy token and the Telegram bot token are sealed with `internal/secretbox` (ADR 0008),
  bound to the channel id, never returned (`hasSecret`), never logged. The sealing key is now resolved at every
  start (not only with Plaid): a `budgestify.key` is generated next to the database on first start of this version
  (release note: back it up apart from the database), and startup fails closed when encrypted secrets exist and it
  is missing.
- **SSRF:** a ntfy URL must be on an allowed **origin** (scheme://host:port, the default port implied): `https://ntfy.sh`
  plus the Admin's `BUDGESTIFY_NTFY_HOSTS`; no credentials, query or fragment. The client has no proxy, no
  redirects, 5 s phases, and a dialer refusing non-public addresses after DNS (same ranges as ADR 0007) unless the
  exact host and port are in `BUDGESTIFY_OUTBOUND_PRIVATE_HOSTS` (origins; a ntfy server on the LAN needs both
  variables). An entry opens that origin only, never the whole host. The check is repeated before each send, and a
  stored token must be entered again when a channel's server changes. Telegram goes to api.telegram.org through
  the same client. The relay is the Admin's own: plain client, no redirects.
- **Limits per User:** 10 tests per 10 minutes over channels and devices (plus 30 s per channel), 20 channel
  creates or updates per 10 minutes (429 `rate_limited`).
- **Fan-out:** the sweep takes every User with a browser subscription, an enabled channel or a device; each alert is
  recorded once, then sent to browsers, channels and devices concurrently, each on its own (a panic or failure of
  one never blocks the others). Failures are logged with the channel id and a short reason only (`HTTP 401`,
  `network`), kept on the channel (`lastError`), never auto-deleting it.
- **Text:** channels have no service worker, so the server localises the alert (`notify.Text`, en and fr, in the
  channel's language chosen from the UI language at save). Kept in step with `locales/*/web.json` `push.*` by a test.
  Params are names only, never amounts.

## Consequences
- A channel failing silently shows its last error on the settings page only.
- No retry queue, like Web Push. Telegram and ntfy.sh see alert text (charge and category names): the User chose them.
- Moving a device token to another User needs only the token (the holder is the device), and rebinds it to that session.
- Password change and session revocation do not exist yet; when they do, they must delete the session's devices as logout does.
  (Done since, with 0003's addendum of 2026-12-16.)

## Addendum (2026-12-24): channels and ended sessions (#191)
A channel outlived the session that added it, so an intruder's kept receiving alerts after a password change. A channel now
records the session that added or last changed it.
- A password change and "log out everywhere else" turn off every channel but this session's; a reset (link or command line) and
  disabling the User turn off all of them; ending one session turns off that session's. They are turned off, not deleted, and say
  why (`lastError` `sessions ended`); the User turns their own back on.
- That includes the channels whose session is already gone, as for devices: an intruder may have logged out first. The price is
  that a User turns an old channel back on after changing their password; the screens say so.
- Logging out, expiry and a new login on the same browser turn nothing off.
