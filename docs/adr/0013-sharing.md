# 0013 — Sharing: Split rules, Member balances, Settlements, Trips

**Status:** accepted (2026-11-19)

## Context
`internal/split` already turns a Split rule into Shares and a list of Shared expenses into balances and greedy
Settlements (issues #11, #13). M4 connects it to the ledger: which lines move a Member balance, who may change a
rule, how Settlements are recorded and confirmed, and Households for a trip with people who have no account.

## Decision
**Split rule levels.** One default per Household (equal across all Members until an admin sets another), a
per-Recurring-charge override (Shared charges only) and a per-Transaction override (Shared lines only). A line
follows its own override, then the charge whose Due item it settles, then the default. Admins set the default;
whoever may edit a Shared charge or line sets its override. `equal` and `income_proportional` may name some of the
Members (`memberIds`); `fixed_shares` and `exact_amounts` name theirs in `shares`. `exact_amounts` exists on
Transactions only (it depends on a total) and must sum to the line when set. Overrides are versioned JSON
(`split_rules`). A Personal charge takes neither override nor payer: the Household default, restricted to the other
Members, always applies.

**The default is versioned** (`household_split_versions`, `effective_from`). A PUT applies from today, or from a
date the admin gives (a past one deliberately rewrites the balances since); a line follows the latest version not
after its date, equal across everyone when there is none. A new default therefore never changes lines already dated:
**settled balances do not drift**.

**Membership history** (`member_periods`, Users and Guests): "all Members" for a line means the people who were
Members on the line's date (joined on or before it, left after it). The Household creator and Members that existed
before migration 014 count from the beginning; a later Member counts from the day they join, so a back-dated line
never charges someone who was not there yet (name them in an override if they should share it). Rules and Settlements
keep working across departures:
- someone who left counts for a line only if the line was created and last edited (amount, date, own override)
  before they left: a line recorded or edited afterwards never charges them, whatever its date;
- a rule that names someone who was **not a Member for that line** (not yet joined, already gone, or the line
  changed after they left) leaves it **unresolved** (`invalid_rule`);
- a default rule cannot take effect earlier than the latest departure of any Member or Guest (409
  `rule_before_departure`): a backdated version would reopen a former Member's balance;
- a Member or Guest cannot leave, or be removed, while their balance is not zero, while a line or Settlement
  that may concern them is left out of the balances (not any such line of the Household), or while the default rule (now or later) or a live Shared charge's override
  names them: 409 `balance_not_settled` or `named_in_rule`;
- Settlements may involve Guests and former Members (a Household admin acts for them) only to **reduce** their
  balance: a former Member or Guest who owes may pay up to what they owe, one who is owed may be paid up to what
  they are owed (400 otherwise), so no one can create a debt towards someone who cannot answer. An admin never
  proxies the other side of a Settlement they are a party to (they cannot confirm their own payment to a Guest or
  former Member); they are listed in the
  balances (`former`) while their balance is not zero, which a later edit of an old line can cause.

**Income-proportional.** A Member's weight is their planned monthly income **in the month of the line**: the
Monthly-equivalent amounts of their own non-archived positive Recurring charges active that month (the forecast
code, `forecast.Evaluate`), each converted into the Reference currency at the rate of the month's last day (today's
at most), at the amount in force on the first day of that month (0005 addendum). A Guest has none. Archiving a charge removes it from every month: end it instead to keep the past. If a
charge has no rate (`no_rate`) or every income is zero (`no_income`) the line is **unresolved**, never split with a
wrong ratio. The shares reveal the ratio of two Members' incomes to the Household; that is the accepted cost.

**Balance sources** (Reference currency, each line converted at its own date, one rounding per line, the shares of
the converted total follow the weights of the shares in the line's currency):
1. a Shared line on a Member's personal Account: that Member paid, is credited the amount, each member of the split
   debited its share;
2. a Personal charge on a joint Account: the charged Member owes it, credited to the other Members by the
   Household default rule restricted to them (`split.Restrict`: equal, incomes of those left, fixed shares rebased
   to 10000 basis points);
3. a Shared line on a joint Account: none, except in a trip with a payer (below).
A positive amount (refund) reverses signs (`split.Movement.Reversed`); Transfers (but see the addendum on Reimbursements) and zero amounts are excluded.
`split.Net` sums `Movement`s and Settlements (a generalisation of `Balances`, which cannot take refunds or several
creditors). `GET /households/{id}/balances` lists, apart, **unconverted** lines (no rate) and **unresolved** ones
(rule cannot be computed); neither is counted and `complete` is false. A Member whose `paid` Settlements exceed what
they owed is flagged `overpaid`; nothing is capped.

**Settlements.** `paid` by the debtor (a Guest or former debtor: a Household admin), `confirmed` by the creditor
(Guest or former: admin), `cancelled` by either party while `paid`; the creditor may also reopen (cancel) a
`confirmed` one. A creditor may **forgive** a debt by recording a Settlement from the debtor to themselves: it is
`confirmed` at once. Paid and confirmed count in balances; cancelled does not. The amount is in any currency,
converted at the Settlement's date (default today, never in the future). A Transaction proves the payment, and
confirms it at once, only when it is **the creditor's own line** (not Shared, which the balances already count as a
refund, nor another User's) on one of their personal Accounts, outside any Household or in this one, an inflow of
exactly the amount and currency, within 5 days of the Settlement's date, and linked to no other Settlement
(unique). In practice only the creditor can see such a line, so only they can confirm this way. Given at creation
or through `PUT /settlements/{id}/match`.

**Trips and Guests.** `kind` is `home` (default) or `trip`, fixed at creation. A Guest (`household_guests`) has a
display name and no User account; admins add and remove them (soft delete: old lines still name them). A Guest
may be payer and member of a split. Removal follows the leaving rules above.
**Payer without an Account:** a trip has no account-less lines. A cash expense is a Shared line on a **joint
Account** of the trip (e.g. "Cash") with `paidByMemberId` set (`transaction_payers`), which makes a joint-account
line move a balance. Only trips accept it, only on joint Account lines (never on a Member's personal Account, whose
User always paid), and only the line's recorder or a Household admin sets or clears it, so a Member cannot charge
others for a line of someone else. Overrides and payers are dropped when a line moves to another Household or
Account, stops being Shared or becomes a Personal charge. Linking a Guest to a real User through the Household
invitation flow is **not** done.

**History.** Changes of the default rule, of a line's override or payer, and every Settlement event are audit rows
of entity type `household_sharing` (id: the Household), read with `GET /households/{id}/sharing-history`.

**Visibility** follows ADR 0004: an unseen id is 404, a visible row the actor may not change 403; balances,
Settlements and rules are visible to all Members; only Members of the Household see them.

## Consequences
- Migration 014: `households.kind`, `split_rules`, `household_split_versions`, `member_periods`, `household_guests`,
  `transaction_payers`, `settlements`, with CHECK constraints on kind, scope, status and from <> to.
- Editing a line after setting an `exact_amounts` override can make it unresolved (`invalid_rule`) until fixed.
- A back-dated line before a Member joined does not include them by default.

## Addendum (2026-12-16): Personal charges in the budget figures (#82)
A Personal charge on a joint Account is its Member's expense, owed back to the others. It no longer counts in the
Household's Caps, Left to live, Cashflow, Scenarios and reports; the Cashflow shows the month's total apart so the figures
still reconcile with the bank. It counts in the charged Member's personal tree, under the Household category it has.

## Addendum (2026-12-16): the lines that paid a Settlement (#81)
A Settlement moves money between two Members. The creditor's line that received it and, now, the debtor's that paid it
(`paid_transaction_id`, migration 032) are linked to it and are neither income nor spending, like Transfer legs, while it
is not cancelled. Each side links only their own line; the debtor's changes no status. A Settlement already confirmed
can still receive the creditor's line.

## Addendum (2026-12-16): people of a trip count from its beginning (#73)
A Guest was counted from the day they were added to the app, so an expense entered, or paid, before that was silently
left to the payer alone. In a trip, a new Guest or invited User now counts from the beginning, or from the date the
admin gives for someone who arrives later (`from`). If someone has already left, a newcomer counts from that day at
the earliest: their arrival never reopens a former Member's balance. Someone who comes back counts from now. A home
keeps the first rule: a later Member never shares lines from before they joined. Migration 029 applies this to
existing trips without departure nor Settlement.

## Addendum (2026-12-22): the date of an invited User (#149)
The invitation carries the date (`joins_from`, migration 047), used when it is accepted; if someone left after that date
in the meantime, the newcomer counts from that departure. A date the admin gives also applies to someone who comes back.
The web says, before a Guest or a User is added to a trip, that settled balances will change when a Settlement that is
not cancelled is dated on or after the day they start to share.

## Addendum (2026-12-22): Reimbursements from the joint Account
Members who fund a joint Account and pay with their own cards take the money back from it. The Shared line said the
others owe the payer; the Transfer back said nothing, so the debt stayed. A Transfer from a joint Account to a Member's
personal Account is now a **Reimbursement**: the reverse of a Shared expense of that amount paid by that Member, under the
default rule in force at its date (the joint money belongs to the Members in that proportion). Not a Personal charge,
which would make them owe the whole amount, their own part included. It stays a Transfer: neither income nor spending.
- Transfers **into** the joint Account move no balance: they are each Member's part, assumed to follow the default rule.
- A line with its own override, taken back under the default, leaves the difference as a balance.
- Not in a trip, whose joint Accounts have payers. Only a linked Transfer counts: an unlinked line is spending.
- An Account does not change owner (`reimbursements`) when that would change the balances.

## Addendum (2026-12-23)
See 0021: a Transfer dated before a Member joined reimburses nothing.
