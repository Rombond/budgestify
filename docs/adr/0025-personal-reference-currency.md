# 0025 — The personal budget is in one currency

**Status:** accepted (2026-12-24). Amends 0006, 0010 and 0012.

## Context
A Household converts its budget into its Reference currency (0012). The personal tree had none and converted nothing: a
User with an Account in another currency got one Left to live per currency, a Cashflow in the most used one that left the
rest out, and Caps that ignored it. Users have since been able to choose a currency (`users.currency`, 0020 addendum), which only the
Portfolio and Net worth used.

## Decision
- **The personal Reference currency** is the User's choice, else their oldest home's (never a trip's), else that of most of their own
  Accounts, else CAD. `ledger.PersonalCurrency` is the one place that says so; the Portfolio and Net worth use it too.
- **The personal tree converts like a Household's:** each line at the rate of its date, charges at the rate of the month's
  last day (today's for a later month). A forced rate belongs to a Household and does not apply. A Household's part whose
  Reference currency is another one is converted as a whole, at the rate of the month's last day.
- **One Left to live**, for Households too: an amount with no rate no longer makes an entry of its own. It is in no figure,
  and in `unconverted`. `converted` says what other currencies came to in their own, so clients can show it.
- **Personal Caps** keep the currency they were typed in; the spending is converted into it. Limits never move with a rate.
- **Scenarios** (0010) are converted as well, for both trees: history at the rate of each line's date, typed amounts at that of the
  month's last day. An amount with no rate keeps a row in its own currency there.

## Consequences
- Changing the profile's currency recomputes every past personal figure. Nothing is stored converted.
- `totals` and `together` stay arrays, so apps already installed show the single figure without an update.
- A payment from one's CAD Account to one's EUR one counts as spending and income until it is linked as a Transfer: rules
  only detect Transfers in one currency (0011).
