# Budgestify for iPhone and iPad

Nothing is built yet. This page is the brief for whoever starts, person or agent.

## The task

Build the native app in SwiftUI, for iPhone (iPhone Duo included) and iPad. It is a client of an existing Budgestify server that the
User hosts: the app holds no business rule the API already answers, and never talks to a bank.

## Read first

1. [`../CLAUDE.md`](../CLAUDE.md): rules of the repository. [`../GLOSSARY.md`](../GLOSSARY.md): the words to use in code and UI.
2. [`../design/ios/DESIGN.md`](../design/ios/DESIGN.md): navigation, colours, text, components, behaviour.
3. [`../design/ios/SCREENS.md`](../design/ios/SCREENS.md): every screen, its images, its API operations.
4. [`../api/openapi.yaml`](../api/openapi.yaml): the API. If something is missing, change it there first, never work around it in the app.

## The images

`design/ios/<format>/<screen>.png`, at twice the size in points. Start from `iphone-portrait/`, check the dark one in `iphone-portrait-dark/`,
then see how the same screen adapts in `iphone-landscape/`, the `ipad-*` and the `iphone-duo-*` folders.
iPad has two navigation modes, sidebar and top bar, in both orientations: see "Navigation" in `DESIGN.md`.

They show content, order and wording. Bars, lists, sheets and switches are the system's: do not copy them pixel by pixel. Dark mode is drawn
for iPhone only; the colours in `DESIGN.md` cover the rest. All names and amounts in them are invented: keep it so in previews and tests.

## How close to the images

In this order:

1. **Apple's Human Interface Guidelines** come first: navigation, components, gestures, text sizes, accessibility. An app that breaks them feels wrong, however close to the image.
2. **The images and Penpot** come next, as closely as the guidelines allow: what each screen holds, its order, its words, its colours, its character.

Aim between the two: an app at home on iPhone and iPad that is still clearly the one designed. Where they disagree, follow the guidelines, change only what
they require, and note the difference under "Progress".

## Tools

| Tool | For | Setup |
|---|---|---|
| Xcode MCP | Build, test, previews, Apple documentation | Allow external agents in Xcode's Intelligence settings, then `claude mcp add --transport stdio xcode -- xcrun mcpbridge`. Xcode must be open with the project |
| Penpot MCP | An exact size, colour or spacing the image does not give | Optional. `claude mcp add --transport http penpot "<your Penpot MCP URL>"`; that URL holds a personal key, never commit it. The file **Budgestify** (pages 10 to 33) must be open in a visible browser tab with the plugin connected |
| Skills | How to write it | `swiftui-specialist`, `app-resizability` (iPad, Duo), `swiftui-whats-new-27`, `device-interaction` (check in the simulator), `modernize-tests`, `app-intents-specialist` (widgets, Siri) |

The Human Interface Guidelines can be read as JSON:
`https://developer.apple.com/tutorials/data/design/human-interface-guidelines/<page>.json` (for example `designing-for-iphone-duo`, `tab-bars`, `sheets`).

## Decided: sign-in and offline entries

- **Sign-in** ([ADR 0023](../docs/adr/0023-app-sessions.md)): `appLogin`, `appRegister`, `appOidcLogin` give a token for this device. Send it as
  `Authorization: Bearer`, keep it in the Keychain, never in preferences or logs. On 401, go back to sign-in without losing unsent entries.
  OIDC: `ASWebAuthenticationSession` on `/auth/oidc/login?appChallenge=…`, back on `budgestify://auth`.
- **Entries without network** ([ADR 0024](../docs/adr/0024-entries-sent-twice.md)): give each new Transaction or Transfer an `Idempotency-Key` (UUID) when it is
  typed, store both, and send until an answer comes. Only new entries work offline; the rest shows the last known data.

## A server to test with

Run one on your machine with `make dev-backend` (Go needed; http://127.0.0.1:8080 from the simulator). The first User registered is its Admin; fill it with invented
data. The owner's own server holds a real budget: use it only to check a connection, never to create, change or delete anything.
App Transport Security blocks plain HTTP: allow local networking only, never every load.

## Decide with the owner before coding

- **Oldest iOS version**, bundle identifier, signing team.
- **Test seams**: see the TDD rule in `CLAUDE.md`.

## Order of work

1. Xcode project here in `ios/`, API client generated from `openapi.yaml` (never hand-edited), colours in the asset catalog, texts from `../locales/`.
2. Server address, sign-in, Face ID lock.
3. The five tabs in iPhone portrait, reading only: Accueil, Transactions, Budget, Patrimoine, Foyer.
4. Writing: new Transaction, category, sharing, "À catégoriser", Caps, Recurring charges, settling up.
5. Settings, notifications (`registerPushDevice`), widgets.
6. iPad, landscape and Duo. Use size classes from the first screen, so this step is checking, not rewriting.

## A screen is done when

- it follows the Human Interface Guidelines and matches its image as closely as they allow, in light and dark;
- on iPad, it works with the sidebar and with the top bar, in both orientations;
- it works with the largest text size, VoiceOver, and the empty, loading, error and offline states;
- amounts are integers in minor units with their currency, never `Double`;
- every text is translated in English and French;
- it was looked at in the simulator, not only compiled.

## Working with an agent

- The main session runs on Opus with high effort. It may start subagents on Opus with low effort for well-defined pieces of work.
- The main session reads everything a subagent wrote (the diff, not its summary) before committing it. Building and running the checks does not replace that reading.
- **Never more than one simulator running**, all agents together. Only the main session starts and drives it; shut it down before booting another device.
- Watch the context limit, with a threshold at 75 %. Before reaching it: finish or undo the current step, commit what works, and write under
  "Progress" below what is done, what is next and what is blocked. A new session starts by reading this page.

## Progress

Nothing started.
