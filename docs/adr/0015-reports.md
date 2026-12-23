# 0015 — Reports

**Status:** accepted (2026-11-19)

## Context
M5 adds reports over a range of months: spending by category, planned against actual, Savings per Member and the
Savings rate. They reuse the Household's visibility (ADR 0004), Spending rule, Transfer exclusion (ADR 0011),
conversion (ADR 0012), sharing (ADR 0013) and plan (ADR 0005, 0006). Net worth is built in parallel in
`internal/portfolio` (ADR 0014) and is not part of this decision.

## Decision
- **Computed on read, no migration.** Every report is a query over Transactions, Recurring charges, Caps and Split
  rules; nothing is stored, so a corrected line or a changed rate is reflected at once.
- **Pure package.** `internal/reports` takes the lines the viewer may see (`Input`), a `Converter` into the Reference
  currency and the Members, and returns the reports. It converts each line at the rate of its own date, one rounding
  per line (ADR 0012), drops Transfers, applies the Spending rule per category and month, rolls categories up and
  attributes Shared lines to Members with `money.Split`. The ledger (`ledger/reports.go`) decides visibility,
  gathers the data and maps errors; handlers stay thin. Net worth stays in `internal/portfolio`; investment
  performance may later be added here as further functions over the same `Input` and `Converter`; none exists.
- **Scope and visibility.** A report is about one Household (`householdId` is required, `from`..`to` are months, at
  most 60). Any Member may read it; anyone else gets 404. The Household's numbers are its **Shared** lines only, as in
  ADR 0006. Private lines are never in them, and no Member's private lines are ever disclosed to another Member, even
  as totals: the other Members' rows hold their share of Shared lines only. The caller's own private lines of that
  Household appear in the caller's own `personal` flow and `total`, nowhere else.
- **Spending rule.** An expense category nets its lines and counts a positive net only (refunds lower it, never
  below zero: since 2026-12-23 what is refunded beyond the spending is income, so no money is lost); an income category counts a positive net; uncategorised outflows are spending and uncategorised
  inflows income, gross (ADR 0004, same as Cashflow). Each category amount is also given rolled up with its
  subtree. A line with no rate is listed in `unconverted` (per month, category and currency) and counted nowhere.
- **Plan details.** A Recurring charge is planned as income or expense by its category's kind (by its sign when uncategorised). A Cap in another currency than the Reference currency is converted at the month's last day, or listed in `unconverted` with no rate.
- **Planned vs actual.** Planned income and expenses are the Due items of the active (not archived) Recurring charges
  that fall in each month (the cash view, not Monthly-equivalent amounts), per category, converted at the rate of the
  month's last day. A category's plan is its own charges plus its subcategories' plans and, where it has a Cap, at
  least the Cap (a Cap covers the whole subtree; coherent Caps never lower it). Caps have no history, so the current
  Caps apply to every month of the range. Actual is the Spending rule over Shared lines, whether or not they settle
  a Due item.
- **Savings.** The Household's Savings is income minus spending over its Shared lines. A Member's `shared` Savings is
  their share of each Shared line, income and refunds included: the shares are those of the line's Split rule as
  ADR 0013 resolves it for balances (own override, then the charge's, then the default in force on the line's date,
  among the Members of that date), computed in the line's own currency, then the converted amount is divided by the
  same weights. A Personal charge belongs to the charged Member alone. It is attributed by who bears the cost, not by
  who paid. A Shared line whose rule cannot be resolved counts for the Household but for no Member and is listed in
  `unattributed`. The Spending rule is applied at each level (Household, a Member's shared share, the caller's private
  lines) and the levels are added, so the sum of the Members' `shared` figures can differ from the Household's by
  netting and rounding of refunds.
- **Savings rate** is savings over income to four decimals (half away from zero), negative when spending is higher,
  absent when income is zero. It is given for the Household and for each Member's total.

## Consequences
- Reports read every Shared line in the range; the range cap (60 months) bounds the work. Pre-aggregation would
  need a migration (016) if it ever matters.
- A personal (no Household) report is not offered: a personal tree has no Reference currency to aggregate in.
- Because Members are counted from the day they join (ADR 0013), back-dated Shared lines before a Member's arrival
  are attributed to the Members present then.

## Addendum (2026-12-16): the caller's private lines (#80)
The caller's own row of Savings counts **all** their private lines except those recorded in another Household, with their
personal categories. It used to keep only those recorded in this Household, so a salary on a personal Account, which
belongs to none, never counted. A User in two Households sees the same private lines in both reports. Other Members still
see only the Shared part.
