# 0006 — Caps, Left to live and Scenarios

**Status:** accepted (2026-11-19)

## Context
Release 1.0, M2 part B: expose the pure `internal/caps` and `internal/forecast` through the API, with Caps and
Scenarios stored. Both need the ledger's scope (who sees which categories, charges and lines), its Spending rule
and its matchability rule.

## Decision
- **The service lives in `internal/ledger` (`budget.go`)**, not in a new package. A separate `internal/budget`
  would need the ledger to export its scope, `matchable` and the Spending netting, i.e. leak the visibility rules
  ADR 0004 keeps in one place. The ledger stays the only package deciding visibility; `caps` and `forecast` stay
  pure and do the arithmetic. The SQL is in `store/budget.go` (migration 006).
- **One tree per request:** a Household (its categories, its Shared charges and its Shared lines, so every
  Member reads the same numbers), or, without `householdId`, the actor's personal tree (personal categories,
  their own charges and their own lines, whatever their Household). A Member's own line in a Household never
  counts for that Household.
- **Caps:** one per category (addressed by the category id, `PUT/DELETE /budget/caps/{categoryId}`), covering
  its subtree, amount ≥ 0. Household Caps are set by Household admins (403 for Members, 404 outside) in the
  Reference currency; personal Caps by their owner, all in one currency (the first Cap's; there is no User
  currency yet). Income categories take no Cap (400). Every Member reads. Audited as `entity_type = cap`
  (entity id = category id). The Reference currency cannot change while the Household has Caps (409
  `caps_exist`). Deleting a capped Household category, or changing the kind of one whose subtree holds a Cap,
  needs the Household admin role (403); the Cap goes with the category, audited.
- **Cap status:** `caps.Check` over the tree with the month's Spending per category (same rule as Spending:
  netted per category, income and Transfers excluded). Lines in a category outside the tree are dropped first; only spending in the tree's currency rolls in;
  uncategorised spending never does; spending in any other currency is returned in `unconverted` and counts
  nowhere until conversion (M3).
- **Left to live:** `forecast.Evaluate` with the tree's active (non-archived, non-deleted) Recurring charges, a
  positive amount being a planned income and a negative one a charge, and SpentOutsideCharges = the month's
  Spending without the Transactions that settle a Due item of an **active** charge through a match that counts
  (`matchable`): a payment of an archived charge is no longer planned, so it counts as spending. The settled
  Transactions are read by their own date in the month (one query joining due_items, charges and
  transactions), so a Due item settled in another month counts in the month of its payment. Per currency,
  smoothed and cash; forecast refusals (an overflowing sum) are 400. No conversion.
  **What really happened replaces the plan** (2026-12-16, #71, decision of 2026-11-18): a settled Due item counts for
  what was paid, in the month of the payment. Cash view: its planned amount leaves its own month and the payment
  enters the Transaction's. Smoothed: the Monthly-equivalent amount stays and the difference between paid and planned
  is added in the Transaction's month. A skipped Due item gives its planned amount back in its own month, in both
  views (so charges can be negative in a month where a yearly bill is skipped), is no longer "still to come" in a
  Scenario comparison and leaves Planned vs actual. A payment with no exchange rate stays at the planned amount.
- **My part** (2026-12-16, #79): the personal Left to live comes with the User's part of each Household (`parts`) and both
  together, which the home card shows. With personal salaries and Shared costs, the usual setup, neither tree alone said
  what is left for someone. A Shared charge is divided by its override, else by the default rule in force at the end of
  the month (today at most); a Shared line outside charges by its own rule, as the balances and Savings do. It counts by
  who bears it, not by who paid. What has no computable rule or rate is counted apart, never guessed. The Household's
  figure with everyone's income is not shown: it would reveal incomes.
- **Provision start:** the plan's Lines carry the charge's `provisionFrom` (ADR 0005) into `forecast.Line`, so
  Left to live smooths the first Due item of a finite charge from that month; Scenario lines that replace a
  charge are rebuilt from the Scenario and do not carry it.
- **Scenarios:** named, per Household (any Member creates, edits and deletes) or personal (owner only). Overrides
  are stored as versioned JSON: charge ids removed and lines set (a line with `chargeId` replaces that charge and
  keeps its id; a new line gets a generated id). Referenced charges must be visible (404) and of the Scenario's
  tree (400), each once; a line amount is positive and at most 10^13 minor units. The tree never changes
  (another `householdId` on update is 400). Soft delete, audited as `entity_type = scenario`. At most 100 live
  per tree and 1000 including deleted ones (409), 200 lines. Stored overrides of an unknown version are a
  server error, never silently read.
  Evaluation is `forecast.EvaluateScenario` against the same base plan as Left to live; overrides naming a charge
  no longer in the plan (deleted, archived or moved since) are left out and listed in `ignoredChargeIds`.
- **Months** are `YYYY-MM` in 1900–2200.
- **Cashflow** (`GET /budget/cashflow`, `ledger/cashflow.go`): same tree, Spending rule and no conversion as
  above. Spending per category is `netByCategory`; income per category is its counterpart `netIncomeByCategory`
  (positive net of each income category, floored at zero, plus uncategorised inflows, which Spending ignores
  because they may be income: the Cashflow counts them and the UI says so). Any other view of a month's income
  must reuse that helper. Lines roll up to their root category (a personal tree reads the categories of its
  Households too), the top 8 of each side are named, the rest is "other"; income above spending flows to savings,
  spending above income is drawn from a deficit. Sums use `money`; an overflow is a 400. A personal tree uses
  the currency most of its lines are in. Foreign-currency lines are listed in `unconverted`.
  With `subcategories=true` (2026-12-16, #65; the Cashflow screen) every level of the tree is a node and nothing is
  grouped: the diagram has as many columns as the month has category levels. The home card keeps the top-level form.

## Consequences
- "Exactly one Scenario is active" (glossary) is not modelled yet: the base plan is the real plan, and a
  Scenario is only evaluated against it.
- When conversion arrives, `unconverted` empties and Left to live can add a Reference-currency total without
  changing the per-currency results.

## Addendum (2026-12-22): a charge is spread only when set aside
The owner does not want charges spread over the months by default, but some common ones are saved up for in the joint
Account bit by bit. So it is a choice per Recurring charge (`setAside`, false by default): set aside, it counts for its
Monthly-equivalent amount in Left to live; otherwise it counts whole in the month it falls due. A charge with a
Provision start is set aside too. A Scenario line keeps the choice of the charge it replaces, a new one is not set
aside. The web shows this one figure and the smoothed/cash switch is gone; the API keeps the cash figures. The
income-proportional split still uses Monthly-equivalent incomes (0013).

## Addendum (2026-12-23): money received counts, and payments settle their charge on their own
Checked against seven real months. Income only came from Recurring charges: whoever had not planned their salary saw their
spending with a minus sign, and a bonus never showed. Now what came in outside the plan counts too (the Cashflow's income
rule, without the lines that settle a Due item). A planned charge also counted twice, as planned and as spent, until someone
matched its payment by hand. An automatic pass (`ledger/settle_due.go`, after each sync, a new line or a changed charge, 400
days back) now settles a Due item when its payment is unmistakable (`matching.Settles`): within the grace period, and
either on a line that carries its whole name or comes from a Merchant that settled it before (30 % apart at most), or the same amount (2 %)
on the expected Account or category. A line that could pay two charges is left to the User, and so is one they unmatched.

A spending category that took in more than it spent in the month (cash paid in, a late refund) used to vanish, floored at zero.
The surplus is now income, here, in the Cashflow, in the what-if comparison and in the savings report: income minus
spending is always the sum of the lines.

On the 15th of these months, with the charges planned, the figure is now within 100 of what the month then left, one
month excepted (money nobody could foresee); it was 4 200 to 10 400 off. The personal Budget page shows the same figure as
the home page, the User's part of Shared costs included.

Not covered: what someone who is not a Member pays into the joint Account (a Transfer, 0021), and a Shared charge paid from
private lines, which cannot settle it.
