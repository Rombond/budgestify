# Budgestify for Android

Nothing is built yet. This page is the brief for whoever starts, person or agent.

## The task

Build the native app in Kotlin and Jetpack Compose, for phones, tablets and foldables. It is a client of an existing Budgestify server that
the User hosts: the app holds no business rule the API already answers, and never talks to a bank.

## Read first

1. [`../CLAUDE.md`](../CLAUDE.md): rules of the repository. [`../GLOSSARY.md`](../GLOSSARY.md): the words to use in code and UI.
2. [`../design/ios/SCREENS.md`](../design/ios/SCREENS.md): every screen, its images, its API operations.
3. [`../design/ios/DESIGN.md`](../design/ios/DESIGN.md): the colours, the wording and the behaviour hold for Android too. Its navigation, components and symbols are Apple's.
4. [`../api/openapi.yaml`](../api/openapi.yaml): the API. If something is missing, change it there first, never work around it in the app.

## The images

**There are no Android mockups yet.** The images in `design/ios/` give what each screen holds, in which order and with which words.
Its look and gestures must be Android's, with Material 3:

| In the iOS images | On Android |
|---|---|
| Floating tab bar, sidebar | Navigation bar on phones, navigation rail on wider windows (`NavigationSuiteScaffold`) |
| List and detail on iPad and Duo | List-detail pane scaffold, by window size class |
| Sheet with ✕ and ✓ | Bottom sheet for a choice, full-screen dialog for a form |
| "+" in the title bar | Floating action button for a new Transaction |
| Back button in the title bar | Top app bar arrow and the system's predictive back |
| Confirmation at the bottom | Alert dialog |
| Face ID | `BiometricPrompt` |
| SF Symbols, SF Pro | Material Symbols, Roboto |
| Fixed greens | The Budgestify palette by default; dynamic colour is a choice to make with the owner |

All names and amounts in the images are invented: keep it so in previews and tests.

## How close to the images

In this order:

1. **Android's design guidelines and Material 3** come first: navigation, components, gestures, text sizes, accessibility. An app that breaks them feels wrong, however close to the image.
2. **The images and Penpot** come next, as closely as the guidelines allow: what each screen holds, its order, its words, its colours, its character.

Aim between the two: an app at home on Android that is still clearly the one designed. Where they disagree, follow the guidelines, change only what
they require, and note the difference under "Progress". Looking different from iOS because Android is different is expected; looking like another app is not.

## Tools

| Tool | For | Setup |
|---|---|---|
| `android` CLI | SDK, emulator, project creation, Android documentation | See the `android-cli` skill |
| Penpot MCP | An exact size or colour, or drawing the Android mockups | Optional. `claude mcp add --transport http penpot "<your Penpot MCP URL>"`; that URL holds a personal key, never commit it. The file **Budgestify** must be open in a visible browser tab with the plugin connected |
| Skills | How to write it | `adaptive`, `edge-to-edge`, `navigation-3`, `jetpack-compose-performance`, `testing-setup`, and `ios-to-android` if the iOS app exists by then |

The skills are in `android/.claude/skills/`, copied from [android/skills](https://github.com/android/skills) (Google, Apache-2.0).

## Decided: sign-in and offline entries

- **Sign-in** ([ADR 0023](../docs/adr/0023-app-sessions.md)): `appLogin`, `appRegister`, `appOidcLogin` give a token for this device. Send it as
  `Authorization: Bearer`, keep it in the Keystore, never in preferences or logs. On 401, go back to sign-in without losing unsent entries.
  OIDC: Custom Tabs on `/auth/oidc/login?appChallenge=…`, back on `budgestify://auth`.
- **Entries without network** ([ADR 0024](../docs/adr/0024-entries-sent-twice.md)): give each new Transaction or Transfer an `Idempotency-Key` (UUID) when it is
  typed, store both, and send until an answer comes. Only new entries work offline; the rest shows the last known data.

## A server to test with

Run one on your machine with `make dev-backend` (Go needed; http://10.0.2.2:8080 from the emulator). The first User registered is its Admin; fill it with invented
data. The owner's own server holds a real budget: use it only to check a connection, never to create, change or delete anything.
Android blocks clear-text HTTP: allow it for local addresses in the debug build only.

## Decide with the owner before coding

- **Mockups**: draw the main screens in Material 3 first, or build straight from the table above.
- **Oldest Android version**, application id, and how it is distributed (Play Store, F-Droid, APK).
- **Test seams**: see the TDD rule in `CLAUDE.md`.

## Order of work

1. Gradle project here in `android/`, API client generated from `openapi.yaml` (never hand-edited), Material theme from the palette, texts from `../locales/`.
2. Server address, sign-in, biometric lock.
3. The five destinations on a phone, reading only: Accueil, Transactions, Budget, Patrimoine, Foyer.
4. Writing: new Transaction, category, sharing, "À catégoriser", Caps, Recurring charges, settling up.
5. Settings, notifications (`registerPushDevice`), widgets.
6. Tablets and foldables. Use window size classes from the first screen, so this step is checking, not rewriting.

## A screen is done when

- it follows Android's guidelines and stays as close to its image as they allow: same content, order and words, in light and dark;
- it works with the largest font size, TalkBack, and the empty, loading, error and offline states;
- it draws edge to edge and survives rotation, folding and process death;
- amounts are `Long` in minor units with their currency, never `Double`;
- every text is translated in English and French;
- it was looked at in the emulator, not only compiled.

## Working with an agent

- The main session runs on Opus with high effort. It may start subagents on Opus with low effort for well-defined pieces of work.
- The main session reads everything a subagent wrote (the diff, not its summary) before committing it. Building and running the checks does not replace that reading.
- **Never more than one emulator running**, all agents together. Only the main session starts and drives it; stop it before starting another device.
- Watch the context limit, with a threshold at 75 %. Before reaching it: finish or undo the current step, commit what works, and write under
  "Progress" below what is done, what is next and what is blocked. A new session starts by reading this page.

## Progress

Nothing started.
