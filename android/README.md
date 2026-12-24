# Budgestify for Android

The app covers every screen of the brief below; "Progress" says what is left. This page is for whoever works on it, person or agent.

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
| "+" in the title bar | Action in the top app bar: the owner chose it over a floating button, which hid amounts |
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

## Build and check

`make test-android`, `make lint-android` and `make build-android` from the root; `.github/workflows/android.yml` runs the same three on a pull request
that touches the app. `client/` holds money, the API client (generated from `openapi.yaml` at build time), the session and the offline queue, with their
tests; `app/` holds the rest. Texts come from `../locales/*/web.json` and `mobile.json` (key `m.home.hello` is `R.string.m_home_hello`).
A new language needs no change here ([how to translate](../locales/README.md)). Inside a sentence, write a date with `dateInside` and never change the
case of a text: other languages have other capitals. `tools/seed.py` fills a test server with invented data, `tools/symbols.sh` downloads an icon.

A signed release needs `android/keystore.properties` (`storeFile`, `storePassword`, `keyAlias`, `keyPassword`), never committed; without it the APK is unsigned.

### Notifications

The server sends them to the owner's [push-relay](https://github.com/Rombond/push-relay), which forwards them to Firebase ([ADR 0009](../docs/adr/0009-notification-channels.md)).
Everything about Firebase is in `app/src/push/`, compiled only when `app/google-services.json` exists (never committed); without it the app builds from
`app/src/nopush/` and says that it has no notifications, which is what F-Droid needs. To turn them on:

1. In a Firebase project, add the Android apps `com.brebond.budgestify` and `com.brebond.budgestify.debug`; put `google-services.json` in `android/app/`.
2. On the relay, add the app `budgestify` with the project's service account and [`push-relay-budgestify.yaml`](../deployments/push-relay-budgestify.yaml), then create a key.
3. On the server, set `BUDGESTIFY_PUSH_RELAY_URL` and `BUDGESTIFY_PUSH_RELAY_KEY`.

## Decided with the owner

- **Mockups**: none, built straight from the iOS images and the table above.
- **Android 12 (API 31)** and later, application id `com.brebond.budgestify`. A signed APK on GitHub releases; F-Droid later, so nothing proprietary outside `app/src/push/`.
- **Test seams**: money, the offline queue, the API client with its session. No screenshot tests.
- **Dynamic colour**: a switch in Apparence, off by default. The hues of the categories never change.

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

Branch `feat/android-app`. The six steps of "Order of work" are done and were looked at in the emulator (phone, tablet, foldable) against a local server.
The whole branch was reviewed for bugs three times and corrected, the last time against the server's rules and the web app; every form was looked at in dark with the largest text, and on Android 12 (forms, lock, a widget).
Sign-in, the five destinations and a new Transaction were tried on Android 13, 14 and 15 too, and the lock on 13. OIDC was tried with a throwaway provider, registration with
an invitation. The shrunken build (R8) ran against the server: reading, an entry made offline, the app killed in the middle of a form.
Killed while it saves, then saved again from the form it finds back, an entry is recorded once; so is one typed on a connection that died, or before a session ended elsewhere.
Also tried: a month that changes while the app is open, a transfer to a new phone (nothing is handed over), a hardware keyboard, and the largest display size (320 dp).
A release signed with a throwaway key installs and starts. It only speaks HTTPS, and trusts the authorities installed on the device; the first screen says when that is what is missing.
The app is in English and French; throwaway languages (accented, `pt-BR`, right to left) showed no text written in the code.
To add a language or correct one, see [`locales/README.md`](../locales/README.md).

The iOS app was then compared with this one, screen by screen, and what only it had was added: several Transactions at once, similar lines and undoing a run, rules made from
a Transaction, a page per Recurring charge, Scenarios by category, planned against actual, savings, the lines behind each figure, a holding within one Account, past and projected
balances, the settings of a Household, exchange rates, detailed histories, a Cap widget on a chosen Cap. The new screens were looked at on the phone and the tablet, and some of them
in dark with the largest text, in English and in the shrunken build.

**Left to do**

- Written but not tried on a screen: a Transfer between two currencies, a Personal charge, moving an Account, selling a holding, placing the Accounts of a new bank, joining by a link,
  choosing the Cap while placing its widget, today across two time zones.
- Notifications are set aside by the owner ([#174](https://github.com/Rombond/budgestify/issues/174)): never received for real, the code only compiles with a dummy file.
- Never tried: the bank's own page (Plaid) in the browser, a real fingerprint (the device's PIN was), TalkBack by ear (names and sizes of touch targets were
  checked by script on the main screens), a real phone, the workflow `android.yml`.
- No release yet: the signing key is the owner's to create.

**Differences from the images**

Because Android does it differently:

- A large top bar that shrinks, with a person icon for the settings, like the actions beside it (the owner's choice over the avatar); "+" next to it, as the owner chose over a floating button; a navigation bar, or a rail instead of the sidebar and its shortcuts; a back arrow.
- Wide windows show a list with its detail; forms are full screen on a phone and a window on a tablet.
- Roboto and Material Symbols. The system's keyboard, not a drawn one. The system's own sheet for fingerprint or code, and its settings for the language.
- One swipe action per direction, the others on a long press.
- A themed icon and dynamic colour instead of a choice of icons. A long press on the icon offers a new Transaction and Upcoming. Widgets: Left to live, the Cap closest to its limit, Upcoming; they hide amounts when the app does or is locked.
- "Continuer" waits for the server to be found; the invitation is a field of the registration form.

Because the API has no such thing (nothing was added to it):

- No "Catégorie automatique" filter nor number of matches; "Revenus" and "Tout" instead. Tags have no count and no "+". A trip does not say "ta part".
- Sharing has a start date, a save button and a history, not "Partager tout seul". Invite by login, plus a link to open an account for the server's admins, not a link with a role.
- Notifications are chosen per Household; no "Cacher les montants", they never say one.

Because it was clearer or missing in the images:

- Hidden amounts are "••••". The parts of Left to live go under the house when there are more than two or the text is large. Dates have their own row.
- Caps are grouped, yours then each Household's. A pencil instead of "…". "Le montant varie" is a switch. Suggested charges are accepted, ignored, or changed first.
- A category is chosen by going down level by level, whatever the depth (Penpot, page 40, A1 to A3), not from the flat grid of the images. A row opens when it has
  others under it, and the open category can be chosen itself or get a new one inside. The system's back goes up a level. A search goes through every level: names that match first, then what is inside them.
- A pending line opens a sheet, read only: what is known of it, and why nothing can be changed yet.
- "À catégoriser" can ignore a Merchant, offers up to four categories, and warns of a possible Transfer.
- Settling up shows who pays whom, with the action in the top bar. A trip can add guests and be ended; someone new shares since its start or from a chosen day.
- The portfolio is broken down by kind; it and cash flow choose between you and the Household; reports are per Household, exported as CSV. Scenarios have a list.
- "Today" is the User's, in their time zone or their oldest home's; a Settlement's is its Household's. The phone's is used only until they are known.
- A Member opens their role, "Retirer" or "Quitter". An investment Account lists its Operations: one can be added or corrected there, and only read once the Account is archived.
- Said where the server says it: a balance that drifted from the bank's, Accounts without a Price, contributions the bank does not report, how many lines a rule would catch,
  and from when a new amount of a Recurring charge holds.
- Cash flow and Reports are in Budget, under "Comprendre"; "Patrimoine" keeps the portfolio and the contribution room, under "Placements".
- "Patrimoine" chooses between your Accounts and the joint ones of a Household when there are some: the server never adds the two. A filter shows the categories of every Household.
- "Relever le solde" on an Account. Rules can be turned off, ordered and suggested. "Empreinte et code" opens Sécurité. Users: reset a password, disable.
- Invitations received show on Home too: someone new has no Household to open. Pages with nothing to show say what to do first.
- "Sans catégorie" counts the lines its filter shows (up to "50+"); "À catégoriser" on Home leaves out Merchants seen once, as the server does.
- A lock whose device code was removed asks to sign in again.

**Changed outside `android/`**: the `off` of `autoApply` is quoted in `openapi.yaml` (YAML read it as false), the texts in `locales/`, their check, the Makefile, and the relay's texts in `deployments/`.
