# 0018 — Bank balance, anchoring and Drift

**Status:** accepted (2026-11-20). Amends 0008 (accounts, sync) and 0001 (opening balance).

## Context
Plaid returns about a year of Transactions and a mapped Account starts with an opening balance of 0, so the
Account's balance (opening balance + imported lines) is wrong: a checking account showed -6833.87 while the bank
was positive. Plaid's `balances.current`, `available` and `limit` were decoded and thrown away.

## Decision
- **Bank balance** (glossary): the Connector reports it with the accounts (`connector.Account.Balance`, from
  `/accounts/get`, no extra call or cost). Stored per Account in `account_bank_balances` (migration 022) at every
  sync, in the same write transaction as the lines: current, available, limit, currency, as-of. Decimals are read from
  the JSON text and go through `money.FromDecimal`: exact, never a float, no rounding beyond float noise (1e-9
  minor unit); a figure the currency cannot hold (inexact) is dropped, so no balance. As-of is Plaid's
  `last_updated_datetime` when present, else the sync time. A full re-sync (`DetailsOnly`) never touches balances.
- **Signs.** For Plaid types `credit` and `loan`, `current` is what is owed (positive): the adapter negates it, so
  `Balance.Current` is always in the ledger's sign (a card owing 499.75 is -499.75). `available` and `limit` keep
  Plaid's meaning (a card's available credit and limit). Every other type (depository, other) keeps Plaid's sign.
  `current` is used because pending lines are not imported (0008): ledger and bank both mean "posted".
- **Investment** Accounts (Plaid type `investment`, or ledger type investment) get no Bank balance and are never
  anchored: their value is the Positions' (0014, 0017). Two bank accounts mapped to one Account give no balance either.
- **Anchoring** sets `opening balance = Bank balance - sum(live lines dated up to today)` and records an Account
  History `update` whose after-snapshot carries `source` (`bank_balance_anchor` automatic, actor `system:connector`;
  `bank_balance_align` explicit, actor the User), then marks the Account `anchored`. The sum leaves out lines typed by
  hand (no connection) dated after (bank figure's as-of minus `AdoptWindowDays` = 2 days): the bank may not have posted
  them yet, so they are not baked into the opening balance (the Drift shows them until the bank's own line adopts them).
  States: `pending` (never anchored), `anchored`, `manual`, `legacy`.
  - Automatic, once, for a `pending` Account **whose opening balance is 0** and that is not a loan, and only when
    the provider says the history is complete (`SyncPage.HistoryComplete`: Plaid `transactions_update_status` =
    `HISTORICAL_UPDATE_COMPLETE`; the Fake says complete unless told otherwise) **and** the opening balance computed
    is the same at two consecutive syncs (`candidate_minor`). Until then the balance is stored and the Account stays
    pending: anchoring on a partial history would bake the missing older lines into the opening balance.
  - A non-zero opening balance was set by hand: state `manual`, never rewritten automatically. A loan (ledger type
    loan, or a Plaid `loan` bank account) is `manual` too: its balance includes interest and fees that its lines
    (payments) never carry, so the Drift is expected and is never flagged; only the explicit action applies.
  - Accounts already linked when 022 ships (the alpha ones), or that ever received a line from a connection, are
    `legacy`: only the explicit action changes them.
  - Explicit: `POST /accounts/{id}/align-balance` ("Align with the bank's balance"), for the Account's User or a
    Household admin (403 other Members, 404 not visible), 409 without exactly one live mapping or reported balance,
    400 for an investment Account. Idempotent: nothing is written when the opening balance is already right.
  - The state survives unlinking; relinking never re-anchors silently. Unlinking or remapping hides the balance
    (it is only read through a live mapping); an Account that two bank accounts map to has no bank balance, and a
    mapped bank account that reports none clears the stored one (`as_of` 0), so a stale figure is never shown. The UI
    also flags a figure whose as-of is over 3 days old.
- **Drift** = balance of every live line - Bank balance, on `Account` as `bankBalance`, `bankBalanceAsOf`, `drift`,
  `alignOpeningBalance` (what the action would set, so the UI previews the real figure) and `driftPersistent`, only for
  readers who manage the Account (owner, or Household admin) and only with a live mapping and a balance: other Members
  of a joint Account never see them. A short Drift is timing between the bank's balance (posted) and the lines
  imported or typed, not pending transactions (they are not imported and `current` excludes them). `driftPersistent` =
  non-zero now, non-zero at the end of the last 2 syncs (`drift_syncs`) and first seen over 24 h ago (`drift_since`),
  never for a loan. The UI warns (badge on the list, panel with explanation and the align action on the page) only when
  persistent; a short-lived drift shows quietly on the page.
- **Dev connector** (`BUDGESTIFY_CONNECTOR=fake`) reports balances for its chequing and card accounts, so the feature
  can be tried without Plaid.

## Consequences
- The balance is as fresh as Plaid's cached `/accounts/get` (not the billed real-time `/accounts/balance/get`);
  a stale figure can leave a small drift that the next sync clears.
- A line typed by hand in the last 2 days that the bank has already posted, but whose bank line is not imported yet, is
  left out of an anchoring although the bank's balance counts it: once the bank's line arrives and adopts it, a Drift of
  that amount shows (flagged after a day) and one align fixes it. Narrow, and visible rather than silent.
- While the provider still loads the history (`history_complete` false at the last sync) no Drift is flagged and align is
  refused (409); the UI says the bank is still loading the history.
- Aligning on a drift caused by a missing line hides it in the opening balance; the History keeps the old value.

## Addendum (2026-12-28): card payments
Paying a card flagged a Drift, for three reasons:
- **A payment typed by hand was imported again.** Adoption (0008) wants a similar description, and a bank never words a
  payment as its User did ("PAYMENT THANK YOU"). A Transfer leg typed by hand is now adopted on its amount alone, up to
  `PaymentDays` = 5 days away, unless the Connector says the line is something else than a move of money. A line worded alike
  still comes first.
- **The bank counts a payment before posting it.** Contrary to what is said above, some banks' `current` includes pending
  lines. When the Bank balance differs from the Account's lines by exactly its pending lines (all, those going one way, or
  one; lines typed in the last 2 days aside), that amount is in the Account's balance and in today's Net worth, so there is
  no Drift (`ledger.CountedPending`). It is derived at each read, never stored: once the line is posted it counts as any
  other. The pending lines stay out of spending, budgets and past balances (0008). A bank whose balance leaves pending
  lines out changes nothing.
- **One side is posted days before the other.** When a card is one of the two Accounts, a Drift equal to a payment posted on
  the other Account only is not flagged for `PaymentDays`; nor is a typed Transfer leg the bank has not posted.

While a payment explains the Drift, aligning writes nothing: the payment baked into the opening balance would make the
opposite Drift the day its line comes. The figure still shows on the Account's page. The comparison is on the exact amount,
so a payment on top of another difference is still flagged. Lines already imported twice are not repaired: delete the typed
Transfer, then align if the opening balance was aligned meanwhile.

## Addendum (2026-12-30): balances of a closed day
Some European banks only give the balance at the close of the day before, while today's lines are already told. Such a balance
carries its day (`connector.Balance.ClosedOn`, `closed_on`, migration 065): anchoring, aligning and the Drift then compare it
with the lines up to that day, not today's, and no pending line is looked for in it. Empty for every other balance (Plaid's
included), for which nothing changes.
