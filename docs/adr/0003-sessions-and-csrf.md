# 0003 — Server-side sessions, Origin-checked CSRF defence

**Status:** accepted (2026-11-18)

## Context
The web app is a same-origin SPA served by the Go binary; native apps come later. Users log in with a password
(argon2id) or OIDC.

## Decision
- **Sessions** are rows in `sessions` keyed by the SHA-256 of a random 256-bit token; the token lives only in the
  `budgestify_session` cookie (HttpOnly, SameSite=Lax, Path=/; over TLS, directly or through a trusted proxy,
  it is Secure and named `__Host-budgestify_session`). A session ends 14 days after last use (idle) or 30 days after login (absolute).
  Login, registration and OIDC callbacks always start a new session and delete the one sent along (rotation).
- **CSRF**: SameSite=Lax plus an Origin check. A state-changing request (not GET/HEAD/OPTIONS) whose `Origin`,
  or failing that `Referer`, differs from the request's scheme and host (default ports ignored) is refused
  with 403 `csrf`. The reverse proxy must keep the public `Host`. A request with neither passes:
  browsers always send `Origin` on cross-origin POST/PUT/PATCH/DELETE, and non-browser clients carry no ambient
  credentials. GET handlers must therefore never change state.
- **Registration is closed**: the first User becomes admin; others need a single-use invitation (stored hashed,
  with expiry). OIDC auto-create (`BUDGESTIFY_OIDC_AUTO_CREATE=true`) skips the invitation.
- **Rate limiting**: in memory, 5 attempts per login (keyed by its SHA-256) and 20 per client IP in a sliding
  15-minute window. An attempt is reserved before the password check, under one lock with the limit check, and
  released on success, so parallel requests cannot overrun it. Entries are swept every minute and at most
  100 000 keys are tracked (when full, those with the fewest attempts make room, see the addendum of 2026-12-24).
  argon2 runs at most NumCPU at a time. The client IP is the TCP peer, or the rightmost `X-Forwarded-For` entry when `BUDGESTIFY_TRUST_PROXY`
  is set.
- **OIDC**: authorization code flow with PKCE (S256), state and nonce. The state is bound to the browser by a
  short-lived cookie scoped to the callback path; nonce and verifier are kept server-side (`oidc_flows`, single
  use, 10 minutes). Subjects are linked to Users in `identities`; linking is an explicit, Origin-checked
  `POST /auth/oidc/link` that returns the provider URL; a plain `GET /auth/oidc/login` never links. Provider
  calls (discovery, token, keys) time out after 10 s; discovery is shared (singleflight) and retried on the next
  login after a failure, which redirects to `/login?error=oidc_unavailable`.
- **Housekeeping**: expired sessions and OIDC flows, and invitations expired or revoked over 30 days ago, are
  purged at startup and hourly.

## Alternatives
- Double-submit CSRF token: works without trusting Origin, but every client must read a cookie and echo a header;
  Origin checking is enough for a same-origin SPA with SameSite cookies.
- Signed stateless tokens (JWT) for sessions: no server-side revocation; rejected.

## Consequences
Rate-limit state is lost on restart and per instance (acceptable for a single self-hosted instance). Sessions
cost one read per request and at most one write per minute per session.

## Addendum (2026-12-16): passwords, sessions and disabled Users (#77)
- Changing a password needs the current one (5 wrong tries per 15 minutes) and ends every other session of the User with
  their push subscriptions and devices, as 0007 and 0009 ask. A User without password sets a first one only from a
  session opened less than 15 minutes ago.
- A User lists and ends their sessions. Their public id is derived from the stored hash, which is never shown.
- An Admin makes a single-use reset link valid 24 hours (stored hashed) and disables a User: sessions end, every login
  is refused as a wrong password would be (OIDC included), no alert is sent. Nothing is deleted, so Shared lines and
  History keep their author, and their bank connections keep feeding the Accounts. An Admin cannot disable themselves.
- `budgestify reset-password LOGIN`, run on the server, is the way back in of a locked-out Admin.
- Not done: unlinking an OIDC identity (done since, see below).

## Addendum (2026-12-24): limits that cannot be turned against everyone (#192)
- An IPv6 client is counted by its /64; an IPv4-mapped address as the IPv4 one.
- At most 16 password checks per core wait for argon2. Past that the answer is 503 `server_busy`, and a request whose
  client left stops waiting. Neither counts as an attempt, since nothing was checked.
- A full table refuses nobody: it forgets the keys with the fewest attempts, then the oldest. Forgetting the oldest
  first would let someone wipe the counter of the login they are guessing with a flood of invented logins; this way the
  flood must spend, on each of the 100 000 keys, as many password checks as the counter it wants gone.
- Requests that cost no password check (reset links, OIDC logins) are counted in a table of their own, so they cannot
  fill the one of the logins.

OIDC logins (#193): one client starts at most 30 in 15 minutes (a redirect to `/login?error=rate_limited` past that) and
one User at most 10 links. At most 10 000 logins in progress are kept, the oldest being forgotten rather than the new one
refused: a full table never stops a login. Links in progress, which need a session, are not among them.

## Addendum (2026-12-24): the banks of a disabled User (#196)
Supersedes "their bank connections keep feeding the Accounts" above.
- Only the bank accounts mapped to joint Accounts are still imported, since other Members rely on them. The personal ones
  wait; a connection that feeds no joint Account does not call the bank at all. When the User is enabled again the
  personal Accounts catch up, through the connection's own cursor or, when a joint Account moved it, a full re-sync
  (`import_history`, ADR 0008).
- An Admin may unlink all the banks of a disabled User (`DELETE /users/{id}/connections`), without being told which or how
  many. For a User who is not disabled it is refused: that choice is theirs.
- Not done: deleting a User and what belongs only to them.

## Addendum (2026-12-24): Linked identities and logins in flight (#188, #190)
- An identity is a way to log in as strong as the password, so linking one asks for what changing the password does: the
  current password, or a session opened less than 15 minutes ago for a User who has none.
- The User sees their Linked identities (name, provider, date) under Security and removes them. The last way to log in is never
  removed: without a password, one identity of the configured provider stays. Removing one ends no session: "log out everywhere
  else" does.
- A password change and an Admin's reset link keep the identities, since many Users log in with them every day; the screens ask to
  check them. `budgestify reset-password` removes them all: it is for someone who lost control of the User. With auto-create on,
  such an identity makes a new User if it logs in before being linked again.
- A session is stored only if the User is still enabled and, for a password login, if the password is still the one that was
  checked, in the same transaction. A login in flight during a password change is refused.
