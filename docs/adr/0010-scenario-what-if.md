# 0010 — Scenario what-if comparison

**Status:** accepted (2026-11-19)

## Context
A Scenario was only evaluated as Left to live against the real plan of a month. We want a what-if by category and
income, for a past, the current or a future month.

## Decision
- **Cash-based**, unlike Left to live which smooths: figures are what is paid or falls due in the month.
- **Baseline** (glossary) = spending outside Recurring charges (Spending rule per category; income = net per income
  category floored at 0, plus uncategorised inflows; Transfers excluded) + per charge what it contributed that month.
  Actuals (a month up to the current one): the charge's matched payments (`DueItemsSettledBetween`, as Left to
  live), plus in the current month its unsettled Due items at their planned amount. Later month: the median per
  category of the outside-charges part over the last N complete months (zero-filled, even counts rounded down;
  default 6, at most 24) plus each charge's planned Due items in that month; or numbers entered by hand (`manual`,
  one per category, kind and currency; blank is zero), taken as totals: a removed charge then comes off its row,
  never below zero.
- **Adjustments**: removing or replacing a charge takes out exactly its contribution; replacing and new lines add
  their planned Due items (a new line has no category: the uncategorised row); then **category overrides** set their
  category's whole subtree (its descendants' rows go to zero, parents applied before children). Pure code in
  `internal/forecast` (`MedianBaseline`, `Compare`), reads in `ledger.CompareScenario`.
- **Storage:** category overrides are an optional `categories` array in the Scenario's overrides JSON (version stays 1,
  absent reads as none): no migration. (Number 012 stays free for a table if one is ever needed; 011 belongs to a
  parallel branch.)
- **API:** `POST /budget/scenarios/{id}/compare` (POST only to carry manual numbers; it reads). The existing
  `GET .../evaluate` (Left to live) is unchanged.
- No currency conversion: rows and totals are per currency, like Left to live.

## Consequences
- An annual charge removed in a month it is not due changes nothing there.
- Manual numbers are entered in one currency (the Household's Reference currency in the UI).
