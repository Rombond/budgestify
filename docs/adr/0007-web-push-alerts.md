# 0007 — Web Push alerts

**Status:** accepted (2026-11-19)

## Context
Release 1.0, M2: tell Users, on their phone or desktop, when a Due item becomes due or overdue, a Cap goes over
or a Coherence alert appears, without them opening the app. The PWA already has a service worker; the server is
self-hosted, so no third-party notification service beyond the browsers' own push services.

## Decision
- **Standard Web Push** (RFC 8030, payload encryption RFC 8291, VAPID RFC 8292) through
  `github.com/SherClockHolmes/webpush-go` (MIT, compatible with AGPL-3.0; maintained, one dependency:
  golang-jwt). The library sits behind a one-method `notify.Sender`; tests use a fake.
- **VAPID keys:** `BUDGESTIFY_VAPID_PUBLIC` + `_PRIVATE` (both or neither) and `_SUBJECT` (`mailto:` or `https://`,
  default the project URL). Without configured keys a P-256 pair is generated once and stored in `push_vapid`
  (plain: the database already holds everything it would protect). The pair is checked at startup; keys are
  never logged. Changing keys invalidates every browser subscription (browsers must subscribe again).
- **SSRF:** the server POSTs to browser-supplied URLs, so an endpoint must be https on an **allowlisted push
  service host**: `fcm.googleapis.com`, `updates.push.services.mozilla.com`, `*.push.apple.com`,
  `*.notify.windows.com` by default, extended by `BUDGESTIFY_PUSH_HOSTS` (comma-separated; `*` turns the list
  off, at a risk: a public name resolving to the server's own public address can reach its services through
  hairpin NAT). IP literals, localhost and dotless hosts are always refused. The list is checked at subscribe (400) and
  again before each send (an endpoint no longer allowed is deleted). The push client has its own transport: no
  proxy, a dialer that refuses non-public addresses after DNS resolution (private, loopback, link-local,
  multicast, anything not global unicast, CGNAT 100.64/10, 0/8, 192.0.0/24, 198.18/15, 240/4, 64:ff9b::/96,
  64:ff9b:1::/48, 2001::/32, 2002::/16, fec0::/10; v4-mapped judged as v4),
  5 s dial/TLS/header timeouts, no redirects. The endpoint (a capability URL) is never logged.
- **Subscriptions** are per browser (`push_subscriptions`, identified by the SHA-256 of the endpoint),
  p256dh a valid P-256 point and auth 16 bytes, at most 20 per User (409 `too_many_items`). Each records the
  **session** that last enabled it. Explicit logout deletes that session's subscriptions (the web app also
  unsubscribes the device first); an expired or replaced session leaves them (`session_id` set to NULL), so a
  phone keeps its alerts across re-logins. Password change and session revocation must delete them too when they
  exist. The web app remembers per device which User enabled push (`localStorage` `push:<userId>`, cleared on
  logout) and, at start, re-binds a matching subscription made with the current key to the new session. Moving an endpoint to another User happens only on an
  explicit enable and only when p256dh and auth match the stored ones (same browser), else 409 `conflict`; the
  settings page refreshes with `refreshOnly`, which never creates or moves (404). The service worker's
  `pushsubscriptionchange` carries a replaced subscription over only after a refresh-only POST of the old one
  succeeds. The client resubscribes when the server key changed.
- **Delivery:** each send is bounded by 5 s; one User's part of a sweep by 60 s; a User's browsers are pushed
  4 at a time. 404/410 delete the subscription; other failures (403 included: usually a VAPID or clock problem)
  are counted, except when the sweep itself ran out of time or the server is stopping. A subscription is dropped
  after 5 consecutive failures with no success for 24 h, or, never accepted a push, once older than 7 days. Test notifications: once per 30 s
  per User (429 `rate_limited`). More than 5 new alerts for a User in one sweep become one summary push (all
  marked sent).
- **Preferences** per User: three kinds (Due items, Cap over, Coherence alerts), on by default, plus muted
  Households (their Shared charges and Caps never alert). Personal trees cannot be muted except by kind. Muted
  ids that are not the User's Households are dropped on write and filtered on read; leaving a Household deletes
  its mute row.
- **Engine:** every 15 minutes (the loop is cancelled with the server, also when listening fails, and awaited before the store closes; a panic in a sweep is
  logged, not fatal) `notify.Service.Sweep` takes each User with a subscription and reads, **as that
  User**, through the ledger's public methods (`DueItems`, `Households`, `CapStatus`, `Categories`): visibility
  stays the ledger's (ADR 0004). The pure `notify.Compute(snapshot, prefs, sent)` decides what to alert:
  - a Due item in state due (date at most 7 days ago) or overdue (grace period ended at most 7 days ago), so a new
    subscriber is not flooded with history;
  - a capped category over its Cap in the current month (personal tree and each unmuted Household);
  - a Coherence alert, keyed by its Cap and children's Caps so a changed configuration alerts again.
  Each alert has a key `kind|tree-or-charge|entity|period`; `sent_alerts` records it **before** sending, so an
  alert is sent at most once (a failed send is not retried). Sent keys are forgotten after 400 days.
- **Locale:** a subscription keeps the language the page sent; a POST without one (the service worker's
  re-subscription) keeps the stored one.
- **Payload:** `{kind, tag, params, url, lang}`; params are only names the User already sees (charge or category
  name, date, month), never amounts. The service worker localises it from the bundled catalogs in the browser's
  subscribed `lang`, and opens `url` on click.
- `POST /notifications/test` pushes a test alert to the User's browsers and returns how many accepted it.

## Consequences
- Months and "today" follow each tree's time zone (0020).
- Alerts are computed only between 08:00 and 21:00 on the wall clock of the tree they concern (2026-12-16, #78): a
  Due item becomes due at midnight, and nobody wants to be woken by it. Nothing is queued: alerts derive from the
  state, so the first sweep of the morning finds them. During the day they arrive up to 15 minutes late. Test
  notifications ignore the hours.
- A User with no subscription costs nothing; the sweep is sequential, fine for a household server.
- No retry queue: a push service outage loses those alerts (they stay visible in the app).


## Addendum (2026-12-16): a bank that stopped (#83)
A fourth kind, `connection_attention`, tells the User of a Bank connection that it needs them: a new login, an account to
map, or no successful sync for 48 hours. Once per incident (connection, cause, day of the last success), with the
institution's name only, and its own preference. The push relay needs a template for it (0009). The home page shows the
same as a banner, and whoever sees an Account fed by a bank sees the date of its last sync once it is two days old, not
which connection nor whose.

## Addendum (2026-12-16): a Cap at 80 %, and where an alert leads (#102)
- Kind `cap_near`: a Cap at 80 % or more and not over, once per Cap and month, with its own preference. Not in the last two
  days of the month, nor for a Cap the month's planned charges fill to that point by themselves (a rent under a housing
  Cap). It says how many days are left, no amount. The push relay needs a template for it (0009).
- An alert opens what it is about: a Cap, the Transactions of its category and month; a Due item, its Recurring charge; a
  Coherence alert, the budget. The link names its Household (`household=`), which the web app picks before showing it.

## Addendum (2026-12-17): an account to map alerts on its own (#142)
A Bank connection goes on syncing while an account waits to be mapped (0008), so the day of its last success moves every
day. That cause now has its own kind, `connection_attention_map`, with its own text and the same preference, once per
connection and set of waiting accounts. A new login and a stopped sync keep `connection_attention` and the day. The push
relay needs a template for the new kind (0009): without one it rejects the alert.

## Addendum (2026-12-22): a steady bill is not to watch
A Cap is not near either when its category cost the same, within 5 %, in each of the three months before: a bill paid
from a personal Account while its Recurring charge is planned in the Household has no planned charge in that tree. The
home page and the `cap_near` alert share the rule. A Cap that is over is always said.
