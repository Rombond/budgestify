# 0020 — Household time zone

**Status:** accepted (2026-12-16). Issue #66.

## Context
A date in the ledger is a civil date without a time. "Today" was the UTC date, so in Canada the day changed in the
evening: Due items became due, tomorrow's lines counted in balances and the month turned a few hours early.

## Decision
- A Household has an IANA time zone (`households.timezone`, migration 028; `timezone` in the API, always the one in
  force). Admins change it; the web app sends the browser's when it creates a Household. Empty means the server's
  default, `BUDGESTIFY_TIMEZONE` (default UTC), so existing Households follow that until one is chosen.
- The personal tree has no setting: it follows the User's first Household by name, like its default currency (0014),
  else the server's default.
- `ledger.clock` is the one place that turns an instant into a civil date (`scope.clock.in(householdID)`,
  `Service.Today`). It decides: Due item states, balances and bank Drift, the current month of Scenarios, default
  dates and "not in the future" checks of Settlements, Split rules and Operations, valuations, Net worth and its
  snapshots, alerts, the day a Member or Guest joined or left (#72). An Account's day is its Household's.
- Still UTC: timestamps, market data (Prices, exchange rates), whose dates are those of their markets.
- The web app uses the picked Household's zone for its default dates and current month, the browser's otherwise.

## Consequences
- A list that mixes Households computes each item on its own day.
- The zone database is embedded in the binary. Net worth snapshots already stored keep their UTC day.
- Changing the zone rewrites nothing.

## Addendum (2026-12-16): personal time zone (#85)
The personal time zone was the first Household's by name: creating or joining a trip called "Barcelona" changed every personal figure.
A User now chooses it in their profile (`users.currency`, `users.timezone`, migration 033). While unset it is that of their
**oldest home** Household, never a trip's, else the server's default. The migration froze what each User saw.
