# 0023 — App sessions: a token per device for native apps

**Status:** accepted (2026-12-23). Extends 0003.

## Context
Sessions are cookies made for the web app. A native app has no use for a cookie, stays installed for months, and its OIDC login
happens in the system's browser, from which it must get something back. iOS and Android need the same answer.

## Decision
- An **App session** is a row of `sessions` with a `device_name`. Everything sessions already do holds: ending one from the list,
  ending the others on a password change, disabling a User, dropping the device's notifications with it.
- `/auth/app/login`, `/auth/app/register` and `/auth/app/oidc` answer with the token, once, and set no cookie. The app sends
  `Authorization: Bearer <token>` and keeps it in the Keychain or the Keystore.
- An App session's token only works as a bearer token and a browser's only as a cookie. A request with a bearer token ignores its
  cookies.
- It ends after 90 days without use or a year after login (a browser's: 14 and 30 days): the phone is locked, and the User sees the
  device by name and can end it.
- **OIDC** (RFC 8252): the app opens `/auth/oidc/login?appChallenge=…` in the login browser. The server runs its usual flow, then
  shows a page of its own (`/app-login`) that asks the person to confirm, and only then sends the browser to
  `budgestify://auth?code=…`. The app exchanges the code with its PKCE verifier. The code is stored hashed, works
  once, for two minutes; the login browser gets no session. The address is fixed, so a crafted link cannot send a code elsewhere,
  and another app that registered the same scheme and catches the code has no verifier. The identity provider needs no new redirect URL.

- **Why the page** (2026-12-24, #189): the verifier protects a code that is caught, not a flow that another app starts with its own
  challenge. With a provider that remembers the person, that flow was redirects only and ended in a token for the other app. RFC 8252
  section 8.6 asks for an interaction in that case. The confirmation is a POST with the Origin check, and names the flow by its
  `state`, which must be the one in the browser's cookie: a flow started meanwhile cannot take its place. The page then navigates by
  script: `form-action 'self'` would refuse a form whose answer redirects to `budgestify://`. The apps see no difference.
- What is left: a person who confirms a login they did not ask for. The device then shows in their sessions, where they end it.

## Alternatives
- The cookie, kept by the app's HTTP library: nothing to build for passwords, but no way back from OIDC, and 30 days at most.
- Short access tokens with a refresh token: made for servers that cannot look a session up. This one reads it at each request.
- Universal Links instead of a custom scheme: they need each self-hosted domain declared in the app.

## Consequences
Linking an OIDC identity stays in the web app: it needs the browser's own session (403 with an App session). A stolen token works
until it is ended or expires, as a stolen cookie does. When the server refuses its token, the app
deletes the answers it kept to be read offline, so ending the session of a lost phone also empties it, once that phone is online
again. Entries not sent yet stay (0024).
