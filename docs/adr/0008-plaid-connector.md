# 0008 — Plaid connector and Bank connections

**Status:** accepted (2026-11-19)

## Context
Release 1.0, M3: import Transactions automatically from Canadian banks. Plaid is the only aggregator covering them;
its Trial plan allows 10 Items for life (removing one frees nothing), so development and tests never touch the
real API. Webhooks would need a public URL; `/transactions/sync` with a cursor is enough.

## Decision
- **Seam:** `internal/connector.Connector`, five methods (link token, public token exchange, accounts, cursor
  sync, remove). Adapters convert to the ledger's conventions: Plaid's positive amount (money out) becomes a
  negative ledger amount, the currency is `iso_currency_code`, amounts are parsed from the JSON number's text
  (`decimal`, then `money.FromDecimal`, exact: never a float). A transaction without an ISO currency (crypto) is
  passed on as unsupported (`no_currency`, `inexact_amount`) and only counted as skipped. Errors: `ErrLoginRequired` (ITEM_LOGIN_REQUIRED, PENDING_EXPIRATION,
  ACCESS_NOT_GRANTED), `ErrRateLimited` (429, RATE_LIMIT_EXCEEDED), `ErrCursorReset`
  (TRANSACTIONS_SYNC_MUTATION_DURING_PAGINATION), `ErrItemGone`, `ErrBadPublicToken`, else `*Error{Code}`; Plaid's
  messages are dropped. `connector.Fake` (in memory) drives every test.
- **Plaid adapter over net/http**, not plaid-go (MIT, but a large generated client for five calls). Plaid-Version
  2020-09-14, 30 s timeout, redirects never followed (the body carries the credentials). Stored error codes are
  reduced to `[A-Z0-9_]`, 64 characters at most. Link: products `transactions`, 730 days requested, countries CA and US, language en.
  Env: `PLAID_CLIENT_ID`, `PLAID_SECRET`, `PLAID_ENV` = sandbox (default) | production; never logged.
- **Secrets at rest:** the access token is sealed with AES-256-GCM (`internal/secretbox`, random 96-bit nonce,
  bound to the connection id as additional data), stored as `v1.<key id>.<data>` (key id: 8 hex digits of a
  SHA-256 of the key). The key comes from exactly one of (two set: startup error):
  1. `BUDGESTIFY_SECRET_KEY_FILE`: a file of 32 raw bytes or their base64;
  2. `BUDGESTIFY_SECRET_KEY`: 32 bytes, base64;
  3. `BUDGESTIFY_SECRET_PASSPHRASE`: argon2id (3 passes, 64 MiB, 4 lanes, 32 bytes) with a random 16-byte salt
     generated once and kept in the database (`server_secrets`): the database alone does not open the tokens;
  4. none: a key file `budgestify.key` (32 random bytes, 0600) is generated next to the database on first start
     and its path is logged (never the key). Back it up apart from the database. When bank connections exist
     and the file is missing (a volume not mounted), startup fails instead of generating a new key: fail-closed,
     because a new key would make every stored token unreadable. To recover, restore `budgestify.key` from
     backup (or fix the mount), or point `BUDGESTIFY_SECRET_KEY_FILE` at it. If the key is truly lost, either
     unlink every Bank connection (their Plaid logins must then be removed from the Plaid dashboard) or move
     `budgestify.key` aside to let a new one be generated, then re-link each bank (its lines are adopted).
  Rotation: `BUDGESTIFY_SECRET_KEY_PREVIOUS` (comma-separated base64) and `_PREVIOUS_FILE` only open; a token
  opened with a previous key is re-sealed with the current one at its next use. A passphrase has no previous
  variant: to change it, move to a key file first. Moving from the generated key to a configured one needs
  `BUDGESTIFY_SECRET_KEY_PREVIOUS_FILE=<path>/budgestify.key`. A token no key opens marks the
  connection `error` / `TOKEN_UNREADABLE` (409 `relink_required`; the periodic sync retries it once a day, in
  case the key comes back; otherwise the User re-links); unlinking it deletes
  the connection here and logs that the Item could not be revoked. Without Plaid credentials every
  `/connections` route answers 503 `connector_unavailable`.
- **Bank connection** (glossary) per User: Item id, sealed token, institution name, status `ok` | `login_required`
  | `error` (+ the provider's error code), cursor, last sync. Only its User sees or changes it (404 otherwise), at
  most 20 per User.
- **Account mapping:** each bank account is mapped to an existing Account (same currency, one the User may
  manage: their own or a joint one of a Household they administer, not archived), to a new one created through
  the ledger (opening balance 0, type derived from Plaid's type/subtype, default name "name ··mask"), or ignored.
  A mapping call is one transaction: checks, new Accounts and mappings, all or nothing. An Account takes the
  lines of one live connection only (409 `account_already_linked`): two would import every line twice. A sync is
  refused (409 `conflict`) while any account is undecided; new accounts at the bank are added undecided at each
  sync, so nothing is silently dropped when the cursor advances. A changed mapping affects later syncs only.
- **Sync:** pages until `has_more` is false, then applies everything and stores the new cursor in one ledger
  write transaction (Plaid's recommendation; a crash never moves the cursor past unapplied lines). In that
  transaction every target Account is checked again as the connection's User (ADR 0004 rules: still theirs, or
  joint in a Household they still administer; neither deleted nor archived): any failure writes nothing and
  makes that bank account unmapped again (409 `conflict`), so the next sync after re-mapping imports what was
  missed. A mutation during pagination restarts from the first cursor (3 times
  at most); 200 pages at most. Imports are idempotent by `transactions.external_id` (`plaid:<transaction_id>`,
  unique): added or modified → insert or update amount, date and description (category, note, tags stay the
  User's); removed → soft delete. Pending transactions are skipped; their posted version arrives under its own id
  and the pending id's removal is a no-op. A line a User deleted is never revived. A new line belongs to its
  Account's owner (Shared on a joint Account). History actor: `system:connector`. Skipped lines (another
  currency, deleted by the User…) are counted on the connection with their most common reason.
- **Re-linking changes nothing:** each imported line records its connection (`transactions.connection_id`). An
  incoming line with an unknown id first looks, on its Account, for a line with no live link (typed by hand, or
  imported by a connection since unlinked, deleted lines included): same amount, dated at most 2 days away, a
  similar description (same words, one's words within the other's, or at least half shared). The nearest date
  wins, then the equal description, then the oldest line. That line is adopted: it only gets the new id and
  connection, nothing else changes (a deleted one stays deleted). Lines are processed by date then id and each
  adopts at most one line, so twin purchases stay two lines; lines of a live connection are never adopted.
- **Removed lines** are soft-deleted even when a User edited them or they settle a Due item: the bank says the
  movement did not happen (a deleted line no longer settles anything); its History keeps it.
- A known line that now sits on an Account which is no longer one of the connection's targets (remapped) is
  neither updated nor removed (skipped as `foreign_account`).
- **When:** `POST /connections/{id}/sync` and periodically: a loop (cancelled with the server, awaited before the
  store closes, a panic logged) runs a minute after start then every 15 minutes, and syncs each connection whose
  last attempt is 6 hours old, skipping `login_required` and undecided ones. A periodic sync is bounded by 2
  minutes, a manual one by 50 s (under the HTTP server's 60 s write timeout); a manual sync out of time applies
  nothing, records no attempt (so the next periodic tick takes it up) and answers 503 `sync_timeout`. One sync per connection at a time (409 `sync_in_progress`). Per User: 6 manual syncs and
  10 link tokens per 10 minutes (429 `rate_limited`).
- **Errors:** login required → status `login_required`, 409 `login_required`; the User gets an update-mode link
  token (`POST /connections/{id}/link-token`) and syncs again (success sets `ok`). Rate limited → 429
  `rate_limited`, status unchanged, retried by the next periodic sync. Other provider errors → status `error`
  with the code, 502 `connector_failed`.
- **Unlink:** `DELETE /connections/{id}` removes the Item at Plaid (an Item Plaid no longer knows is fine), then
  the connection and its mappings; imported Transactions stay. If Plaid fails (or the token cannot be
  decrypted) the connection is deleted here anyway, with a log line that its Plaid login was not revoked, so its
  Accounts are never kept blocked by `account_already_linked`.

- **Web app and Plaid Link:** the screens live under Settings > Bank connections. Plaid Link's script is loaded
  only when a User clicks "Connect a bank". The CSP allows exactly `https://cdn.plaid.com/link/v2/stable/link-initialize.js`
  as script, `https://cdn.plaid.com` as frame (plus `'self'`) and `https://production.plaid.com` /
  `https://sandbox.plaid.com` for connect. Trade-off: that script runs with the app's origin, so a compromise of
  Plaid's CDN could act as the User in the app; Plaid's loader is not versioned by hash, so no SRI is possible.
  Accepted because Link is the only supported way to log in to a bank; the allowance is one URL, not the host.
  The link-token response tells which connector runs (`connector`: `plaid` | `fake`): with `fake` the UI asks for a
  public token instead of opening Link.
- **Development connector:** `BUDGESTIFY_CONNECTOR=fake` (the only accepted value, otherwise startup fails)
  replaces Plaid with the in-memory `connector.Fake` and five invented banks (public tokens `fake-1` … `fake-5`,
  one use each per start). Connections get provider `fake`. A warning is logged at startup. Startup fails when it is set
  with `PLAID_CLIENT_ID`/`PLAID_SECRET`. A connection made by one connector is never touched by the other
  (409 `connector_mismatch` on sync, delete, link token and mapping; the periodic sync skips it), so switching
  never breaks or orphans real Items. The CSP's connect-src names only the Plaid host of `PLAID_ENV` (none with
  the fake connector).
- **Known limit, OAuth banks:** banks that authenticate by redirect (OAuth) need a `redirect_uri` registered at
  Plaid and sent when the link token is created, and Link to be re-initialised on return. Neither is done yet, so
  those institutions cannot be linked from the web app until a later release.

## Consequences
- No webhooks: new transactions appear within 6 hours or on demand.
- Re-linking the same bank gives new Plaid transaction ids; its lines are adopted (see above), so nothing is
  imported twice. A line whose description or date the bank changed beyond the matching rule imports again.
- Plaid's categories and merchant data are not stored yet (Categorisation rules come later).
- Each self-hosted instance needs its own Plaid keys.

## Amendment (2026-11-20, ADR 0016)
- "Plaid's categories and merchant data are not stored yet" is superseded: ADR 0016 stores the merchant name and
  category details per Transaction, and allows one full re-sync of existing connections (owner decision e).
- ADR 0017 adds `additional_consented_products: [investments]` to link tokens (new links, and update mode via `addInvestments`) and a daily Holdings sync that never changes the connection's transaction status.

## Addendum (2026-12-16): a bank update never discards what a User typed (#87)
- The last description the Connector gave is kept (`transactions.connector_description`, migration 035). An update from the
  bank replaces the line's description only while it still is that one; amount and date stay the bank's. Lines imported
  before this column follow the bank until its next word about them.
- A provider may replace a posted line: the old id removed, a new one added, in one sync. A line about to be removed is now
  a candidate for adoption by a new line of its Account under the usual rules (exact amount, 2 days, similar wording,
  compared with what the bank said). It takes the new id and keeps its category, note, tags, sharing and match.

## Addendum (2026-12-16): the past of an account mapped later (#88)
The connection's cursor is already past the lines of a bank account that was ignored, or appeared, and is mapped later. Such
an account is marked (`import_history`, migration 036) and a full re-sync is scheduled: it replays the history from the first
cursor, imports that account's lines with the ordinary rules and only completes the details of the others. The Account is
not anchored until it is done.


## Addendum (2026-12-16): an account that waits does not stop the others (#83)
A new account at the bank used to stop the whole connection until it was mapped, because the cursor would go past its
lines. Since its past can be imported later (#88), a connection that has synced once and has a mapped account goes on; only
the undecided account waits. A first mapping still has to be complete.

## Addendum (2026-12-16): pending purchases (#96)
Pending lines are kept apart (`pending_lines`, migration 044), updated by each sync with what the bank announces, posts and
removes, and dropped after 10 days. They are not Transactions: no History, edit, match nor balance, and no figure counts
them, since their amount may change when posted. They show at the top of the lists, with the category a rule would give, and
their total beside Left to live. Visibility is the Account's.

## Addendum (2026-12-23)
See 0021: a joint bank account another Member already feeds is ignored.
