# 0012 — Exchange rates and conversion into the Reference currency

**Status:** accepted (2026-11-19). The personal tree and Left to live's missing rates are superseded by 0025.

## Context
Cashflow, Left to live and Caps (ADR 0006) counted only the Household's Reference currency and listed every other
line as `unconverted`. Households with a foreign card or income need those lines converted.

## Decision
- **Sources:** Bank of Canada Valet (`FX_RATES_DAILY` group: every currency against CAD) and the ECB reference
  rates (every currency against EUR), fetched in the background at start and every 12 h from the latest stored date
  minus 7 days (first run: from 2017-01-01). `BUDGESTIFY_FX_FETCH=off` disables it. Fixed endpoints, fetched with
  `notify.Outbound`'s client (no proxy, no redirects, public addresses only). Tests use `fx.Fake`; the real services
  are never called in tests.
- **CAD pairs belong to the Bank of Canada:** both providers publish EUR/CAD, and the table keys on date and pair, so
  the fetch drops the ECB's CAD pairs and the two never overwrite each other.
- **Forced rates** are bounded (0.000001 to 1000000) and deleted when the Household's Reference currency changes.
  The listing covers the currencies of joint Accounts, Shared lines and Recurring charges, and an admin may force any
  currency. A conversion that overflows leaves the line unconverted.
- **Fetch failures** are retried after 15 minutes instead of 12 h; the backfill is stored 5000 rows per transaction.
- **Storage** (migration 013): `fx_rate(date, from_currency, to_currency, rate, source)`, the rate as the exact
  decimal text published, history kept (a re-fetch replaces the same date and pair); `household_fx_rate`: the
  **forced rate** of a Household for one currency into its Reference currency.
- **`fx.Resolve(household, from, to, date)`:** same currency is 1; else the Household's forced rate (either
  direction, any date); else the stored rate of the pair (or the inverse) on the date or the latest earlier one
  within 10 days (weekends, holidays); else a **cross rate** through CAD, then EUR, the product of two legs (each
  with its own fallback). An inverse is 1/rate rounded to 16 decimals, the only rounding of a rate; a cross
  product is exact. No rate: `ErrNoRate`.
- **Conversion:** `money.Amount.Convert` (ADR 0002): exact product, one rounding half to even to the minor unit.
  Each line is converted at its own date (a future date uses today's) and rounded on its own, then summed. Recurring
  charges are converted at the rate of the month's last day (today's for a later month).
- **Where:** a Household's budget numbers (Caps, Cashflow, Left to live) convert into its Reference currency. A line
  or charge with no rate stays as before: `unconverted` for Caps and Cashflow, its own currency entry in Left to
  live. A personal tree has no Reference currency and converts nothing. The what-if comparison (ADR 0010) keeps its
  per-currency rows except for the plan it shares with Left to live.
- **API:** `GET /households/{id}/fx-rates` (Members: today's rate per currency used by the joint Accounts),
  `PUT|DELETE /households/{id}/fx-rates/{currency}` (admins: force or clear).

## Consequences
- Migration numbers: 012 belongs to the rules branch; migrations must be contiguous, so this one only runs once 012
  is merged.
- No per-Transaction rate yet (a Transaction's `rate` is a Transfer's); the Household's forced rate is the escape
  hatch. Rates older than the first fetch (2017) are unavailable.
- Rounding per line means the sum of converted lines can differ by a minor unit from converting the sum.
