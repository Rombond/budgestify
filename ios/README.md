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
then see how the same screen adapts in `iphone-landscape/`, `ipad-portrait/`, `ipad-landscape/` and the `iphone-duo-*` folders.

They show content, order and wording. Bars, lists, sheets and switches are the system's: do not copy them pixel by pixel. Dark mode is drawn
for iPhone only; the colours in `DESIGN.md` cover the rest. All names and amounts in them are invented: keep it so in previews and tests.

## Tools

| Tool | For | Setup |
|---|---|---|
| Xcode MCP | Build, test, previews, Apple documentation | Allow external agents in Xcode's Intelligence settings, then `claude mcp add --transport stdio xcode -- xcrun mcpbridge`. Xcode must be open with the project |
| Penpot MCP | An exact size, colour or spacing the image does not give | Optional. `claude mcp add --transport http penpot "<your Penpot MCP URL>"`; that URL holds a personal key, never commit it. The file **Budgestify** (pages 10 to 33) must be open in a visible browser tab with the plugin connected |
| Skills | How to write it | `swiftui-specialist`, `app-resizability` (iPad, Duo), `swiftui-whats-new-27`, `device-interaction` (check in the simulator), `modernize-tests`, `app-intents-specialist` (widgets, Siri) |

The Human Interface Guidelines can be read as JSON:
`https://developer.apple.com/tutorials/data/design/human-interface-guidelines/<page>.json` (for example `designing-for-iphone-duo`, `tab-bars`, `sheets`).

## Decide with the owner before coding

- **Sign-in**: sessions are cookies made for the web app ([ADR 0003](../docs/adr/0003-sessions-and-csrf.md)). How the app keeps one, and how OIDC returns to it. Needs an ADR.
- **Entry while offline**: sending the same Transaction twice must not create it twice. Needs server work.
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

- it matches its image in content and order, in light and dark;
- it works with the largest text size, VoiceOver, and the empty, loading, error and offline states;
- amounts are integers in minor units with their currency, never `Double`;
- every text is translated in English and French;
- it was looked at in the simulator, not only compiled.

## Long sessions with an agent

Watch the context limit, with a threshold at 95 %. Before reaching it: finish or undo the current step, commit what works, and write under
"Progress" below what is done, what is next and what is blocked. A new session starts by reading this page.

## Progress

Nothing started.
