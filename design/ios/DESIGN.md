# Budgestify for iOS and iPadOS: design

What the native app looks like and how it behaves. The images in this folder come from the Penpot file **Budgestify**
(pages 10 to 33). All data in them is invented. [`SCREENS.md`](SCREENS.md) lists every screen with its image and the API it uses.

## How to use this folder

- The mockups decide **content, order, hierarchy and wording**. They are not a pixel specification.
- Build with the system components (`TabView`, `NavigationSplitView`, `NavigationStack`, `List`, `Form`, `.sheet`, `Toggle`,
  `Picker`, Swift Charts). They bring Liquid Glass, Dynamic Type, VoiceOver and the iPhone Duo layouts. Do not redraw bars, sheets or lists by hand.
- Start from **iPhone portrait**. The other formats show the same screens adapting to more or less room: about fifty screens to build, not one per image.
- Lay out by **size class and safe area**, never by device, orientation or a fixed width.
- The vocabulary of [`GLOSSARY.md`](../../GLOSSARY.md) is mandatory. User-facing text goes through `locales/` (English is the source); the French in the images shows tone and length.
- When a mockup and the Human Interface Guidelines disagree, the guidelines win.

### Differences between the images and the real app

| In the images | In the app |
|---|---|
| Inter | SF Pro (system font, text styles) |
| Lucide icons | SF Symbols (table below) |
| Translucent white | Liquid Glass from the system bars and buttons |
| A drawn number pad | The system decimal keyboard |

## Navigation

Five tabs: **Accueil, Transactions, Budget, Patrimoine, Foyer**. The tab bar stays visible in pushed screens; only a modal covers it.
Settings open from the avatar, as a modal with its own navigation. "À catégoriser" is a full-screen modal.

| Room | Navigation | Content |
|---|---|---|
| Compact width (iPhone portrait) | Tab bar at the bottom | One column, `.large` titles on root screens |
| Compact height (iPhone landscape) | Tab bar at the bottom, icon beside label | One column inside the safe area, inline titles |
| iPad, sidebar (default) | Sidebar: five tabs, shortcuts, account at the bottom | Landscape: list and detail. Portrait: one column |
| iPad, top bar | Tab bar at the top, avatar on the right | List and detail |
| iPhone Duo closed | The system puts status, toolbar and tabs on the trailing side | One column |
| iPhone Duo open, portrait | Horizontal bars | One column |
| iPhone Duo open, landscape | Vertical bar on the trailing side; the list keeps its own controls above it | List and detail |
| iPhone Duo partly folded | Same | Two equal panes, nothing on the hinge |

**iPad has two navigation modes, in both orientations.** The person switches with the sidebar button; rotating never changes the mode. It is one
system `TabView` with `.tabViewStyle(.sidebarAdaptable)` and `.defaultAdaptableTabBarPlacement(.sidebar)`: never a bar or a sidebar of our own,
nor a `NavigationSplitView` for the tabs. The shortcuts are a `TabSection` shown only in the sidebar; the account row is `.tabViewSidebarBottomBar`.
Every screen must work in the four cases: `ipad-landscape/` and `ipad-portrait-sidebar/` show the sidebar, `ipad-portrait/` and
`ipad-landscape-topbar/` the top bar. Screens before sign-in have no navigation, so they are drawn once per orientation.

**Titles of root screens**: `.toolbarTitleDisplayMode(.large)` on iPhone in portrait, so the title has its own line under the buttons and
shrinks when scrolling; `.inlineLarge` on iPad and iPhone Duo, where it shares the buttons' line; inline in iPhone landscape. Pushed screens
are inline everywhere. Beside buttons a title must never run under them: where "Bonjour, Camille" does not fit, it is "Bonjour".

In a split view the open item stays highlighted in the list. The Duo layouts come from the standard containers: do not hard-code the side or its width.

## Colours

The same values as the web app (`frontend/src/routes/layout.css`). Put them in the asset catalog with light and dark variants.

| Role | Light | Dark |
|---|---|---|
| Background | `#F2F5F3` | `#0D1210` |
| Card, grouped row | `#FFFFFF` | `#161D19` |
| Text | `#16241C` | `#EFF5F1` |
| Secondary text | `#56655C` | `#A3B1A9` |
| Accent | `#1C6B46` | `#6FD6A0` |
| Text on accent | `#FFFFFF` | `#06281A` |
| Tinted background | `#DCEFE3` | `#173F2C` |
| Text on tinted background | `#1A5C3D` | `#8FE5B6` |
| Separator | `#E3E9E5` | `#27322C` |
| Income, gain | `#28704A` | `#93D3A8` |
| Error, destructive, loss | `#A8351D` | `#FFA08A` |

Category hues, as background / icon / solid (bars and charts):

| Hue | Light | Dark |
|---|---|---|
| green | `#E0EFE3` `#235C38` `#4F9468` | `#1F4A33` `#9BE8B8` `#52B980` |
| orange | `#FAE8D8` `#8A430F` `#D9853F` | `#5A3514` `#FFC08A` `#F0954A` |
| blue | `#E1E9F7` `#294F8C` `#5479B8` | `#21406F` `#AACBFF` `#6A9BF0` |
| yellow | `#F8EDCB` `#6B4E00` `#D0A22F` | `#54430C` `#FFDC6B` `#E8BB3C` |
| violet | `#EBE5F6` `#553A8C` `#8268B8` | `#43317A` `#D3C2FF` `#A184EA` |
| teal | `#DBEEEC` `#17595A` `#3B8F8E` | `#124A4A` `#86E6DF` `#40B3AE` |
| pink | `#F8E3EA` `#8C2D52` `#C4638A` | `#5C2745` `#FFB3D2` `#E673A4` |
| red | `#F9E2DD` `#96321C` `#C9573F` | `#602B20` `#FFB29E` `#E96F54` |
| slate | `#E6EAE8` `#4A5850` `#7D8B83` | `#2C3731` `#C2CFC7` `#84948B` |

Colour never carries meaning alone: amounts have a sign, errors have words. One tinted button per screen, the main action; "+" is neutral.

## Text

Text styles only, so Dynamic Type works. Nothing under 11 pt.

| Use | Style |
|---|---|
| Root screen title | Large Title, bold |
| Main amount | Large Title or bigger, bold, `monospacedDigit()` |
| Section title | Title 3, bold |
| Row title, amount in a row, button | Body (medium or semibold) |
| Row subtitle, footnote under a list | Footnote, secondary |
| Tab label, category grid | Caption 2 |

Titles stay under 15 characters. At accessibility sizes, the amount goes under the row title.

## Components

- **Rows** at least 44 pt high (62 with a subtitle): icon tile 40 pt, title and subtitle, amount on the trailing side, chevron only when it opens something.
- **Cards** 16 pt from the edge, corner radius 24 (30 for the main card).
- **Icon tile**: hue background, icon in its ink. Settings use a 30 pt tile with a white icon on the solid colour.
- **Cap**: what is left on the trailing side, the bar, then "spent of cap".
- **Sheets**: close on the leading side, confirm on the trailing side, one main action, parent visible behind.
- **Swipe**: left for category and share, right to confirm an automatic category. Every swipe action is also in the row's menu.
- **Destructive actions** ask for confirmation in an action sheet; the destructive button is red text, never the filled button.

## Behaviour

- **Amounts** are 64-bit integers in minor units plus a currency, never `Double` (ADR 0001). Format with the locale.
- **Automatic category**: shown as such, one tap to accept or change.
- **À catégoriser**: one merchant at a time with four suggestions; "Toujours classer ainsi" creates a rule.
- **Cashflow** is a list of bars on iPhone: the Sankey diagram is unreadable at that width.
- **Privacy**: amounts can be hidden; notifications never contain one; Face ID locks the app.
- **Offline**: last known data stays readable with its time, and what the user enters waits to be sent.

## Needs a decision or server work first

- **Sign-in**: sessions are cookies made for the web app (ADR 0003). Decide how the native app holds one, and how OIDC returns to it.
- **Offline entry**: a queue needs a way to send the same transaction twice without creating it twice.
- **Widgets, app icon choice, hiding amounts**: local to the app, not designed further than the images.
- **Contribution limits and tax wording** (CELI, REER) are Canadian; the app is used elsewhere too.

## SF Symbols

Suggestions, to check in the SF Symbols app.

| Use | Symbol |
|---|---|
| Accueil, Transactions, Budget, Patrimoine, Foyer | `house`, `arrow.left.arrow.right`, `chart.pie`, `building.columns`, `person.2` |
| Add, close, confirm, more | `plus`, `xmark`, `checkmark`, `ellipsis` |
| Search, filters | `magnifyingglass`, `line.3.horizontal.decrease` |
| To categorise, automatic, tag | `tray.full`, `sparkles`, `tag` |
| Coming up, recurring | `calendar`, `repeat` |
| Bank connected, to reconnect | `link`, `exclamationmark.triangle` |
| Groceries, restaurant, transport, housing, health, leisure | `cart`, `fork.knife`, `car`, `house`, `heart`, `ticket` |

## References

- [Human Interface Guidelines](https://developer.apple.com/design/human-interface-guidelines/), above all *Designing for iPhone Duo*, *Tab bars*, *Sidebars*, *Split views*, *Sheets*.
- The web app's screens for the full behaviour of each page: `frontend/src/routes/(app)/`.
