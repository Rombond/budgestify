# 0027 — What a bank reports of an investment Account's past

**Status:** accepted (2026-12-24). Completes 0017 (its Operations import) and 0026.

## Context
The gain curve of an Account fed by a Connector started on the day the server began to keep its cost (0026). Plaid also tells
what happened in the Account, up to 24 months back (`/investments/transactions/get`). A bank may tell less: no purchase older than
its own limit, so these movements alone do not build the Positions.

## Decision
- After each successful Holdings snapshot, the movements are fetched and kept as **Reported Operations**: Operations with an
  external id. They are listed with the others, can only be read, and **never count for Positions**, which still come from the
  snapshot. Deposits and withdrawals are left out: they would touch the Contribution room, which the User keeps.
- The past is worked out backwards. From today's Positions, the movements since a day are undone, the last one first: a buy gives
  back its amount and its units, a sale puts back its units at the average cost, which it does not change.
- It goes back to the **first movement reported** (`investment_feeds.known_from`), and no further: before it nothing proves that
  the list is whole. It stops earlier after a movement that cannot be read (a transfer, a merger) or when the units do not add up.
  Something sold out since stops it too: its cost is gone. A day stored by the server (0026) always wins.
- An institution forgets its oldest movements; those already kept stay. Within what it still tells, its list replaces ours.
- The currency a movement is labelled with cannot be trusted for a Security quoted in another one (0019): a trade's price tells
  which it is, by the Price of that day it is nearest to.
- Unlinking deletes the Reported Operations: linked again, the bank reports them under other ids.
- A failure is logged and changes nothing else. The next Holdings sync asks again.

## Consequences
- **Cost.** The first call adds Plaid's *Investments Transactions* subscription to the Item, billed monthly on a paid plan (nothing on
  the Trial plan) until the Item is removed. It is asked for every connection whose User opted in to Investments (0017).
- Migration 060. The unused `InvestmentFeed` hook of 0014 is gone.
- The value of a day worked out backwards leaves cash out: its past is not known.
