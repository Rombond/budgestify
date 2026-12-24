# Budgestify for iPhone and iPad

This page is the brief for whoever works on the app, person or agent. Where it stands: [Progress](#progress).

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

## Decided with the owner

- **Oldest version**: iOS 27.0, iPhone and iPad.
- **Identifiers**: `com.brebond.budgestify`, widgets `com.brebond.budgestify.widgets`, group `group.com.brebond.budgestify`, team `HB5P3BML86`.
  To sign with your own, create `Config/Local.xcconfig` (ignored by git) with `DEVELOPMENT_TEAM` and `BUNDLE_PREFIX`.
- **Test seams**: Money, session and sign-in, offline entries. No UI tests, nothing speculative elsewhere.
- **Push**: alerts reach the phone through [push-relay](https://github.com/Rombond/push-relay) only (ADR 0009). The app gives its token to its own server,
  with `sandbox: true` when it is signed for development; it never talks to the relay.

## Run it

- Open `Budgestify.xcodeproj`. `Budgestify/`, `Shared/` (app and widgets) and `Widgets/` are synced folders: a new file needs no project change.
- `make generate-ios` after changing `api/openapi.yaml` or `locales/`: client, String Catalog, currency table. Nobody edits those by hand, and CI does not
  check them yet. Texts of the apps are in `locales/<lang>/app.json`, which wins over `web.json`.
- A new language needs no change here: `languages.json` and two files, see "Translations" in `CONTRIBUTING.md`, then `make generate-ios`. No text in
  the Swift code, no sentence built from pieces, `chevron.forward` rather than `chevron.right`: Arabic was tried too.
- `make test-ios`: no simulator needed.
- `python3 ios/Tools/demo/demo.py`: a throwaway server on port 8090 with invented data. A Debug build started with
  `-demoServer 127.0.0.1:8090 -demoScreen budget` signs in and opens that screen; `home/!settings` opens a sheet. The names are in `App/DemoLaunch.swift`.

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
- Watch the owner's five-hour usage limit, the one in the status line, with a threshold at 95 %: start a monitor on it at the beginning of the session. Before reaching it: finish or undo the current step, commit what works, and write under
  "Progress" below what is done, what is next and what is blocked. A new session starts by reading this page.

## Progress

### Done

- Steps 1 to 5: the project, sign-in and lock, the five tabs, writing, settings, notifications, widgets.
- Step 6, looked at in the simulator: iPhone in landscape (tabs, entry form, settings, À catégoriser), iPad Air 11" with the sidebar and with the top
  bar, in both orientations, iPhone Duo closed (tabs, À venir, entry form, settings, À catégoriser).
- iPhone Duo partly folded: two equal panes with nothing on the hinge (`Columns` in `App/MainView.swift`, from the system's reserved region, iOS 27.1).
  Only seen on an iPad with a hinge simulated in the code.
- States: empty (a User with nothing: `-demoLogin sam`), no result, server down, offline entry sent when the server is back.
- Sign-in, wrong password, invitation link and registration, lock with Face ID (refused, cancelled, accepted).
- Calendar, category picker, filters, swipe and long-press actions, split, matching a Due item, rule, category and password forms, invitation link.
- Dark mode on every screen; the largest text size on the tabs, main forms and a dozen other screens.
- Languages: German and Arabic were tried as incomplete languages (English fills in, right-to-left layout), then removed.
- A second pass over every screen (2026-12-24): figures never shown under another month, rights of a plain Member, refunds, exact shares, payments
  linked to a Transaction, roles and departures, Household settings, balance of the bank, history of an Account, a charge, a Cap and a Scenario.
- Operations of an investment Account, suggested rules and subcategories, what a rule matches, the accounts of a bank, savings, planned against actual.
- Siri and Shortcuts (new Transaction, left to live), a control for Control Center, keyboard shortcuts and menus on iPad. The two actions were run in the
  Shortcuts app. Not tried: speaking to Siri, the control itself, the menus and shortcuts (the simulator was driven without a keyboard).
- Flexible matching of Siri phrases is off: Xcode 27.2 then adds Arabic and German folders, and the app would claim these languages.
- Figures that leave amounts out (no exchange rate) say so in reports, Caps, cash flow, room and scenarios. The admins of a Household can force a rate.
- Amounts carry the full currency symbol ("400,00 $ US"), as on the web: the short one wrote the same "$" for two currencies.
- Net worth says that joint Accounts are not in it; hidden and archived Accounts are listed under it. Deleting a category says what changes.
- A review of the older code (2026-12-24): figures are read again when the app comes back after five minutes or on another day; a widget no longer closes
  a form being typed; only admins are offered a Household's Caps; ignored Merchants can be brought back; the room says which inflows may be
  contributions; a Scenario compares each currency.
- The history of the sharing of a Household or a trip. The form kept under a widget's tap was tried with a real widget.
- An accessibility review (2026-12-24): a form asks before losing what was typed; removals ask first; every swipe or long-press action also has a
  visible button; buttons with the same name say what they act on; rows reflow at accessibility sizes; a refresh the server refused says so, with
  "Réessayer"; sign-in results are announced.
- Scenarios of a Household, and the month a Scenario is looked at. A trip's total counts every expense, in each currency.
- The price history of a Security is fetched the first time it is opened (tried with a relay that imitates a price provider).
- Compared with the web app, function by function (2026-12-24). Added and tried in the simulator, amounts checked against the server:
  warnings of the server (short Accounts, stale prices, incomplete balances, incoherent Caps); Personal charges on a joint Account; a Settlement
  the server did not suggest; any recent Transaction for a Due item; Contribution room of other years; several Transactions filed or shared at
  once; a category offered to the lines of the same Merchant; the last categorisation runs, each undone on its own; net worth, portfolio, cash
  flow and Left to live of a Household; every condition of a Categorisation rule; any pace, currency and delay of a Recurring charge.
  Seen only in the code: the row of a stale rate, the row of a stale bank, the message when past lines could not be matched.
- The screens of the second pass in dark mode, at the largest text size, and on iPad in both orientations, in French and English.
- A review of the whole app by three readers (2026-12-24), its findings fixed and tried in the simulator: an entry kept offline that reached the server
  meanwhile says so, entries typed under a former address can be sent to the new one; no widget or shortcut takes away a form; one lock for every
  window; a question points at its row; a Scenario that names a deleted Recurring charge can still be changed; the only Household, once archived, can
  be brought back; a contribution cannot be recorded twice.
- A Cap widget where the Cap is chosen, with a ring for the Lock Screen; invitations in the Household tab, with a badge.
- A Scenario compared by category and income, for any month, and the amount a category comes to in it. There is no image of this screen: it follows the
  others. A typical month entered by hand stays on the web.
- After a restart of the device the app may start before the first unlock: the lock stays closed and the preferences are read again. Covered by a test
  for the session only, never seen on a device.
- On iPad the full keyboard no longer turns the two columns into one, and turning an iPad mini waits for the form to close: both lost what was typed.
  The same rule holds when an iPhone Duo is folded, not seen.
- A server that never answers (away from home, without the VPN): a reading waits 5 seconds, then 1, and shows its last known answer. It was 20 seconds
  for each. A form closes after the same time, its entry kept and still on its way. An answer that comes late and differs is shown; after a write, the
  old answer is not used in a hurry. Tried with a relay that stays silent.
- A change to a Scenario starts from what the server has: if it was changed elsewhere in the meantime, the app says so instead of erasing that change.
- Not seen on a device: narrowing a window on iPad while a form opened from a shortcut of the sidebar is open (the shortcuts now wait for it to close).
- What VoiceOver reads was checked in the accessibility tree of these screens, not by listening.

### Next

- iPhone Duo open and really folded: never seen. `simctl` and `devicectl` cannot unfold it; do it by hand in Device Hub, then capture with
  `simctl io booted screenshot --display=3`. To check there: that the inner display in landscape has a regular height (two columns need it), and that
  the panes move when the device is folded while the app is open.
- VoiceOver on a real device, from sign-in to a new Transaction.

### For the owner

- **Notifications** are set aside (2026-12-23): what is left is in issue #175. Tapping an alert only opens the app for now.
- **Connecting a bank**, or signing in to it again, opens the server's page: Plaid's native SDK is closed source, a licence question for an AGPL app.
  The rest (which accounts, synchronise, disconnect) is in the app.
- A form that is open but not saved is lost if the session ends at that moment; what was submitted is kept.
- With the lock off, the picture in the app switcher shows the amounts.
- No CI job builds the app or checks that its generated code is up to date.

### Differences from the images

Because of the system or its guidelines:

- Switches keep the system's green: iOS 27 ignores a tint on them. Amounts use the system's minus sign.
- iPad in portrait: the system lays the sidebar over the screen, which it dims, instead of beside it; closing it leaves the top bar and two columns.
  `UITabBarController.sidebar.preferredLayout = .tile` changes nothing there. The top bar shows three tabs, then an arrow.
- The User's button is a plain symbol in the same glass as the action beside it, not their initial (asked by the owner). The initial stays in the iPad sidebar.
- Choosing a category: one goes down level by level, as into folders, instead of one flat grid: categories nest to any depth (chosen by the owner,
  Penpot page "40 Proposition · Choisir une catégorie", A1 to A3).
- Cash flow and Reports are in Budget, under "Comprendre", not in Patrimoine, which keeps what is owned and owed (asked by the owner).
- A pending line opens a sheet with its details and what "pending" means; the images have no such screen.
- Transactions: filters and the selection of several lines are buttons of the toolbar; the search field stays in sight.
- Tab icons are the system's filled ones; Budget is a pie chart.
- The lock opens by itself, with a button to try again. Language opens the system's settings. There is one app icon, no choice.

Because the API does not give it:

- "Rejoindre" asks for the invitation link and names neither the inviter nor the Household. The server check shows its version.
- Members are invited by login; a link exists for new Users only, made by a server admin in Utilisateurs.
- An Account's curve is computed from its Transactions over three months. Allocation is by kind of security, without bonds. Reports are for a Household.
- Filters: no "Catégorie automatique", no count of what matches. "Sans catégorie" has no number: the server only counts Merchants that come back,
  the filter lists every line. Tags: names only. Users: login instead of last seen.
- Notifications: no "Cacher les montants". ntfy and Telegram are set in the web app.

Choices to confirm:

- Caps share one card, the Household's under their own title. Holdings are grouped by Account.
- The balance card has no "Trop payé par…" sentence.
- Net worth, above its amount, and the titles of Portfolio, Cash flow and Left to live have a menu: the User or a Household. The images show the User's only.
- A Scenario has a choice of month, and says "Sans ce scénario" instead of "Aujourd'hui": it often starts later than this month.
- The Cap widget shows the Cap closest to its limit, or the one chosen when it is edited; it also exists on the lock screen, as a ring.
