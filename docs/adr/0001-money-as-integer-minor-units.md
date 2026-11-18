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
