# 0026 — The gain over time starts when its cost is kept

**Status:** accepted (2026-12-24). Completes 0014 and 0017. Completed by 0027: the past of a fed Account is known as far as its bank tells its movements.

## Context
The owner wants a curve of the unrealized gain of a Portfolio. An Account with Operations has its whole past: Positions are
replayed and valued at the Prices of each day. An Account fed by a Connector does not: only its Positions of today are known,
and only its value was stored each day (`account_value_snapshots`), without the cost.

## Decision
- The daily snapshot also stores the cost and the gain (migration 059). Days stored before keep them empty.
- `GET /portfolio/gain-history` gives at most 120 points, for a tree or one Account, ending today with what the Portfolio says.
- A day on which one Account cannot be told in full has **no point**. A partial sum would draw a loss or a gain that never was.
- The past is not estimated from today's quantities at past Prices: it would show gains made before the purchase.

## Consequences
- The curve of a fed Account starts on the day the server is updated and gains a point a day; clients say so when it is short.
- A Portfolio that mixes both kinds starts with the fed Account's first stored gain, from the day its feed began.
