# 0021 — Automatic sorting, and one bank account seen by two Members

**Status:** accepted (2026-12-23). Amends 0004 (moving an Account), 0008, 0011, 0013 and 0016 (Auto-apply).

## Context
Auto-apply was off by default and, when on, needed a confidence of 90 that only a long history gives; the review lists
recurring Merchants only. In practice a third of the lines stayed uncategorised. On a joint Account, what a Member pays
in or takes back looked like income and spending, since their own account was not followed. The joint Account itself
could not be moved into its Household once a bank connection or a Recurring charge was on it. And a joint bank account
shows in the login of each of its holders: the second one to connect would count everything twice.

## Decision
**Categories.** Auto-apply has three modes, `off`, `high` (≥ 90) and `all`, the default: any category backed by evidence
(`categorise.Automatic`: history, Connector, built-in Merchants) is applied. It covers past lines too: `ledger.Sort` runs
after each sync, at start, after a setting change, a move or a joined Household. Its changes are one Categorisation run
(kind `auto`) that can be undone. New seeded categories (home, personal care, pets, gifts, taxes, bank fees) are added
once to the existing sets; a category of the same name that a User made becomes the seeded one.

**A User's word is final.** A category chosen by a User or given by a rule is never replaced. What a User undoes (a
cleared category, an unlinked Transfer, an undone automatic run) sets `transactions.hands_off`: no automatic pass touches
that line again.

**Transfers.** Banks write the number of the other account in the description of a Transfer. That number, compared with
the masks the bank gives, picks the right Account between equals and rules out the wrong one. On a joint Account a line
naming an account nobody follows is a Transfer on its own (one leg); the other leg joins it when that account is
connected. On a personal Account this happens only for descriptions the User has already marked so.

Going over past lines, a line the Connector gives another category, or a User or a rule categorised, is never taken as
the other leg. In a Household someone has left, Shared lines up to that day are left alone: any change to them would
reopen balances already settled.

**One bank account, two logins.** Two bank accounts of the same provider, institution, mask, type, subtype and currency
are the same one when one of them feeds a joint Account of a Household the other's User belongs to
(`store.SharedTwins`). The later one is ignored, if nothing was decided for it. If it already fed a personal Account,
that Account is deleted (`ledger.AbsorbAccount`, History kept) only when every line of it has its twin on the joint one
(same amount, at most 3 days apart, 3 lines or more) and nothing of the User's holds on to it: a line, a note or a tag is
never lost. Else nothing changes, and the screen tells the User that both are the same bank account.
It is looked for on connecting, on joining and at each sync.

**Moving an Account.** The User's own bank connection keeps feeding it. The Recurring charges planned on it and the rules
naming it follow; those already the Household's stay. Shared lines no longer block when no Member balance moves. Still
refused: anything that would change balances or cut a link (the reasons of the API).

**Reimbursements** (0013): a Transfer between a joint Account and a Member's own, dated before they joined, moves no
balance: they were not sharing yet.

## Consequences
- Some automatic categories are wrong. They are marked as such, one gesture corrects them, and the correction teaches.
- What someone who has not joined pays from their own account is not in the Household's figures, only the Transfers are.
- When the first holder unlinks their bank, the other's bank account can be mapped by hand.
