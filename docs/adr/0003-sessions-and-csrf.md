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
  100 000 keys are tracked (new keys are rate limited when full). argon2 runs at most NumCPU at a time. The client IP is the TCP peer, or the rightmost `X-Forwarded-For` entry when `BUDGESTIFY_TRUST_PROXY`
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
