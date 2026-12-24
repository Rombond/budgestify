# 0001 — Money as integer minor units

**Status:** accepted (2026-11-18)

## Context
The first Budgestify prototype stored amounts as `FLOAT`. The app computes "left to live" by summing many amounts, splits shared costs between members and converts currencies, so float rounding drift compounds silently.

## Decision
Every money amount is a 64-bit integer in the currency's minor unit, paired with an ISO 4217 code. Exchange rates, security quantities and prices are exact decimals (never float). Rounding happens once, at an explicit step, with a documented rule (split remainders go to a deterministic member).

## Alternatives
- `DECIMAL(p,s)` columns: exact, but SQLite has no native decimal type, and Go needs a decimal library anyway.
- Float: rejected.

## Consequences
All arithmetic goes through one money module. Currencies with 0 or 3 minor digits must be handled by that module, not callers.

## Addendum (2026-12-24): a limit on what is written (#209)
An amount a User writes (Transaction, Transfer, Recurring charge, Settlement, opening balance, Cap, Operation) is at most `money.MaxEntry`, 10^15 minor units either way, so thousands of them add up within 64 bits. A Scenario keeps its own, lower limit. An imported line beyond it is skipped (`amount_too_large`) and the rest of the sync goes on; a Bank balance beyond it is ignored.

Lines recorded before the limit, or thousands at the limit, can still overflow. An Account's balance and the Net worth then say they are incomplete, a Household's balances list the line as unresolved, and nothing else in the list fails. SQL never sums amounts with a bare `SUM`, which fails the whole query: see `sumHalves`. Left to live, Caps, Cashflow, the reports and an Account's projection have no such mark and still refuse (400 `bad_request`) until the line is corrected or deleted.
