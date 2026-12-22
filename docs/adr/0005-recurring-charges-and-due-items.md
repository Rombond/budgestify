# 0005 — Recurring charges and Due items

**Status:** accepted (2026-11-19), revised the same day after review (matches re-checked at read time, bounds)

## Context
Release 1.0, M2: Recurring charges (rent, salary, subscriptions) produce Due items that a Transaction settles
(a Match) or that a Member skips. A charge can run for years, its schedule can change, and the states
"due" and "overdue" move with today's date.

## Decision
- **Recurring charges live in `internal/ledger`** and reuse its scope: owned like a Transaction (a User's own,
  or Shared with a Household; always Shared on a joint Account), same 404/400/403 rules (ADR 0004). Any Member
  may edit a Shared charge; changing `shared`, the Household or the Account needs the owner (or, for a Shared
  charge, its creator). Omitted `graceDays` and `archived` keep their values on update. Deletes are soft;
  creates, updates, deletes and every match, unmatch, skip and unskip write an audit row on the charge
  (`entity_type = recurring_charge`), with snapshots carrying the charge's owner and Household as they were
  when the row was written, so History filters them like Transaction history. Deleting a category
  uncategorises its live charges, each audited.
- **Due items are computed, not materialised.** For a requested window (at most 400 days) the occurrences come
  from `schedule.Occurrences`; a Due item is listed when its date or its grace period meets the window. Only
  the Due items someone acted on are stored, in `due_items`, keyed `(charge_id, date)` with either a
  `transaction_id` or `skipped`. A Due item is addressed by its charge and date, so it needs no id. The listing
  reads the charges and every stored row (joined with its Transaction) in one read transaction, two queries.
- **One matchability rule**, `matchable(transaction, charge)`: the line exists, is not deleted, is not a Transfer
  leg, is in the charge's currency, has its sign and is owned like it (a Shared charge: a Shared line of the
  same Household; a private charge: its owner's own line, whatever its Household). It is checked when matching
  and again at every read: a stored link failing it counts as no match (state computed from the date, no
  `transactionId` exposed, unmatch is 409, a new match or skip replaces it, and the Transaction can settle
  another Due item). Matching a Transaction whose stale link sits on another charge deletes that link
  silently, without an audit row: the actor may not see that charge, and its History must not carry their
  name for a link that had already stopped counting. So whoever sees the charge sees its matched Transaction, and moving or deleting a line
  never leaks it.
- **States** are derived at read time against today's civil date in UTC: skipped; matched; upcoming (date after
  today); due (today is within date … date + grace period); overdue otherwise.
- **Match rules:** one Transaction settles one Due item (unique index on `transaction_id`, a violation is 409),
  one Due item has one Transaction; a skipped Due item takes no match and a matched one cannot be skipped (409).
  The date must be an occurrence (404 otherwise).
- **Charge changes** drop stored Due items whose date is no longer an occurrence, and matches no longer
  matchable (owner, Household, currency or sign changed), each audited as unmatch or unskip. Deleting a charge
  releases all of them, each audited.
- **Suggestions** are filtered in SQL (owner or Household, currency, sign, date window, no Transfer leg, not
  settling a Due item through a link that still counts) and ranked by the pure `internal/matching.Score` (0 to
  100): points for amount closeness (50, linear to 0 at a 100% difference), date proximity within the grace
  period either side (30), same Account (10), same category (10). The score is a heuristic: it uses a float
  ratio and never feeds money arithmetic.
- **Bounds:** schedule dates and Due item windows lie in 1900–2200 (`schedule.Validate`, spec `ScheduleDate`);
  monthly and yearly series skip straight to the window like daily and weekly ones; a User, or a Household for
  its Shared charges, holds at most 1000 live charges (409); one Due item listing returns at most 5000 items
  (400 `too_many_items`). Suggestion candidates also carry the actor's visibility predicate and are cut at
  1000, closest date to the Due item first (`julianday`, SQLite; PostgreSQL will need its date difference).
  The database checks the enums and ranges too.
- **Provision start** (`provisionFrom`, migration 010): an optional date (1900–2200, not after the first Due item,
  a 400 otherwise) on a charge. It only moves the Monthly-equivalent smoothing of a finite charge: its first Due
  item is provisioned evenly from that date's month to its own (`money.Split`, so the totals stay exact), where
  the period rule alone would start one period earlier, or at the charge's start, whichever is later. Later
  items keep the period rule; the cash view and open-ended charges ignore it. A PUT without it clears it; Scenario
  lines replacing a charge do not carry it.
- **Defaults:** grace period 3 days (0 to 90); archived charges leave the lists unless asked for (by id for Due
  items, `includeArchived` for charges).

## Consequences
- "Today" is UTC; a per-Household time zone can replace it later.
- A cache or materialised table can come later without changing the API.
- A Monthly-equivalent amount and Left to live (M2 part B) read the same charges through `schedule.PerMonth`.

## Addendum (2026-12-16): amounts over time (#89)
Editing the amount of a charge used to rewrite every past month: plans, and the shares of lines already settled under
an income-proportional rule (0013). A charge now keeps its amounts by date (`recurring_charge_amounts`, migration 030;
no row while the amount never changed, so nothing moves on upgrade).
- A changed amount applies from `amountFrom`, today by default. A date not after the start of the schedule means it was
  wrong from the beginning: the history goes and the past is deliberately recomputed. A change of currency or of
  direction does the same.
- A Due item, its match suggestions, the cash view and Planned vs actual use the amount in force on its date. The
  smoothed view uses the one in force at the end of the month. Income weights use the one in force on the **first** day
  of the month, so a raise in the middle of a month never moves the lines already split that month.
- Not versioned: the schedule, archiving and deletion. The form says so for an income: end it to keep the past.

## Addendum (2026-12-16): a bill that changes price (#103)
A charge says what it now really costs (`priceChange`, computed on read) when its last two matched payments agree within
1 % and differ from the plan by more than 2 %, or at once when the last one differs by more than 15 %. Updating the plan
applies the amount from the first Due item at that price. Ignoring remembers that price (`ignored_price_minor`, migration
043); another one is said again. A charge whose amount is an estimate (`amount_varies`) is never flagged.

## Addendum (2026-12-22): an amount planned for later (#144)
`amount` stays the last planned amount, the one a PUT replaces; `currentAmount` is the one in force today in the
charge's Household, and is what the list shows. A price change compares the payments with the amount of today, and is
silent when they were what was planned on their date or are an amount planned for later. Accepting it is
`POST /recurring-charges/{id}/price-change`: the new price applies from the first Due item at that price, and the amounts
planned for after today stay.
