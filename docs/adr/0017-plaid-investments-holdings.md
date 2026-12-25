# 0017 — Plaid Investments: Holdings snapshots

**Status:** accepted (2026-11-20). The Operations import left for later is 0027. Amends 0014 ("Plaid Investments: pending") and 0008 (link products, sync).

## Context
The owner consented (2026-11-20) to the Plaid Investments product. The goal is that an investment Account linked
through Plaid (one already linked for transactions) shows its Positions in the Portfolio. Operations
stay the truth for hand-kept Accounts (0014); a Connector can only say what an Account holds now.

## Decision
- **Opt-in per connection.** Holdings are fetched only for a connection whose User opted in
  (`bank_connections.investments_enabled`): they click "Add investments", the update-mode link with the consent
  finishes, and the web app calls `POST /connections/{id}/investments`, which records the opt-in, resets the
  Investments state to `unknown` and takes a first snapshot. Without it nothing is fetched and no Account is taken over,
  however the Item is consented.
- **Holdings snapshot, not Operations, first.** `/investments/holdings/get` gives quantities, a price and its date,
  and a cost. Each sync of an opted-in connection's bank account of Plaid type `investment` that is mapped to an investment Account
  replaces that Account's Positions by the snapshot (`portfolio.ApplyHoldings`, one transaction per Account).
  Operations import (`/investments/transactions/get` through `ImportOperations`) is left for later: with a snapshot as
  the Positions source, imported buys and sales would only be history, and `InvestmentFeed` stays unused.
- **Positions source** (glossary). An Account listed in `investment_feeds` has its Positions "from the Connector";
  every other one derives them from Operations. Never both, so nothing is counted twice:
  - the Connector takes over without deleting anything: existing Operations stay listed, still count for
    Contribution room, dividends and so on, but are ignored for Positions;
  - while the feed lasts a buy, sale or split is refused (409 `conflict`, `ErrConnectorPositions`), by hand and by
    `ImportOperations` alike; dividend, interest, fee, contribution and withdrawal are recorded as usual and never
    recompute Positions;
  - unlinking the connection releases the Accounts in the same transaction as its deletion (the feed goes and
    Positions are rebuilt from the Operations: none if there are none or they no longer add up); ignoring or remapping
    the bank account does the same at the next sync. Unlinking takes the connection's lock (409 `sync_in_progress`
    while it syncs), a snapshot is applied only if, in its own write transaction, the connection still exists and
    still maps the Account (`ErrConnectionGone`: nothing written), and a sweep at each periodic tick releases feeds
    whose connection is gone. The refusal has its own code, 409 `positions_from_connector`; the web form hides
    buy, sale and split on such an Account.
- **Securities.** Created or found by (symbol, currency), outside the 20/hour creation limit (a first snapshot may
  hold many). Symbol: the ticker, else ISIN, else CUSIP, as long as it fits the symbol pattern. Only a security of
  Plaid type `cash` (or ticker `CUR:*`) is cash: `CASH-<currency>`, kind `cash`, worth 1, cost = its quantity; a
  negative cash balance is kept as a negative position (a liability) and no other holding may be negative.
  `is_cash_equivalent` alone (a money market fund) stays an ordinary security with its price. Kind: equity/derivative/other → stock, etf → etf, mutual fund and fixed
  income → fund, cryptocurrency → crypto. A holding without usable symbol, quantity or ISO currency (a crypto
  with only an unofficial code) is counted as skipped, never guessed: the count and the most common reason
  (`no_currency`, `no_symbol`, `bad_quantity`) are stored on the connection, logged and shown. More than 500
  holdings in one Account fails the import (`TOO_MANY_HOLDINGS`). `securities` gains `isin` and `cusip`, filled
  when empty and never overwritten. Same-security holdings in one Account are summed. A Security created from a
  snapshot (`securities.source = 'connector'`) with neither ISIN nor CUSIP stays out of the shared search, which would
  otherwise tell what someone holds. A User who then creates that symbol in that currency adopts it (source becomes
  `user`, the name they typed is kept) instead of meeting a 409 that would reveal someone holds it.
- **Prices.** The holding's `institution_price` on `institution_price_as_of` (else the security's `close_price` on
  `close_price_as_of`, else today when no date) is stored as a Price with source `connector` on that date, never in
  the future. A provider or Operation Price of the same day is never replaced; only an earlier connector one is.
  Valuation uses the usual latest-on-or-before rule, so a Yahoo Price (if enabled) and Plaid's compete by date only.
  `security_prices` is shared, but price history stays visible only for a Security held in an Account the User sees
  (now counting fed Positions).
- **Cost.** Plaid's total `cost_basis`, rounded half to even to the minor unit, becomes the Cost basis. When Plaid gives none the Position is stored with
  `cost_known = false` and basis 0: it counts in the value, never in the cost or gain, and shows no gain or return
  (`costUnknown` in the API). Realised gain is not known (0).
- **History.** The snapshot is the only holdings known: an Account's Positions come from it from the day the feed
  began (`investment_feeds.fed_since`) and from its Operations before that day, in valuations and in Net worth
  history alike. A snapshot older than 7 days is flagged stale in the web app and its Account is listed in Net worth's
  `incompleteAccountIds` for today.
- **Currency.** A holding's currency is its ISO code (else the security's) and becomes the Security's; mixed
  currencies in one Account are fine (valuation converts, 0012).
- **Account type.** Plaid investment subtype tfsa/rrsp/fhsa/crypto exchange already map to the Account's kind
  (0008); other subtypes make a plain investment Account. A joint Account cannot be registered (0004): the mapping
  of a registered account to a joint one is refused by the ledger, so only personal Accounts hold TFSA/RRSP/FHSA.
- **Linking.** New links do **not** ask for Investments (a Plaid client without the product would get
  INVALID_PRODUCT and no bank could be linked). Only the update-mode token of "Add investments"
  (`POST /connections/{id}/link-token` with `{addInvestments: true}`) sends `additional_consented_products:
  ["investments"]`, on the same Item: no new Item is created or consumed (0008's 10 lifetime Items are untouched).
  INVALID_PRODUCT means "Investments unavailable" only on the Holdings and Investments link-token calls (never
  globally); it is recorded as `INVALID_PRODUCT` on the connection. If Plaid answers it the error is 409 `investments_unavailable` ("not enabled for this Plaid client")
  and nothing else changes.
- **Investments state** per connection (`bank_connections.investments_status`): `unknown`, `ok`,
  `consent_required` (ADDITIONAL_CONSENT_REQUIRED), `not_supported` (PRODUCTS_NOT_SUPPORTED and the like), `error`
  (+ code). It is independent of the transaction `status`: a holdings failure never changes it, the last sync
  time, the attempt time or the cursor. `PRODUCT_NOT_READY`, rate limits and timeouts change nothing and retry at
  the next tick. Without a mapped investment account Plaid is not called.
- **When.** After the opt-in, after every successful manual sync, and in the periodic loop at most once per 24 h
  per connection (`HoldingsInterval`), never for `login_required`, undecided or unreadable-token connections, nor
  for `not_supported` ones (a manual sync tries again). `consent_required` is retried once a day too, in case the
  consent was given since. On an INVALID_ACCOUNT_ID answer the adapter asks again for every account and keeps the ones
  wanted.
- **Startup.** When the connection service is not running (no Plaid credentials) or runs another connector (the
  development one), every Account fed by a connection that is not a live one of the running provider is released at
  start (logged), so no Account stays locked against buys, sales and splits; a snapshot restores it when the
  connector is back and the connection still opted in.
- **Web.** The Bank connections list shows the Investments state of connections with a mapped investment account
  (not enabled / consent needed / imported / error, with the skipped count) and an "Add investments" button while
  the opt-in is missing or the consent is. Positions tables show a "From your bank" badge, the price date, a stale
  badge, and a footnote when some costs are unknown (totals leave those out).
- Tests never call Plaid: the adapter is tested on a JSON fixture shaped like Plaid's response, the rest on
  `connector.Fake`.

## Consequences
- Migration 021 (`investment_feeds`, `bank_connections.investments_*`, `positions.cost_known`, `securities.isin/cusip/source`). `connector.Connector` gains `Holdings` and `LinkToken` takes `LinkOptions`.
- Plaid bills Investments by Item subscription once holdings are first fetched: only connections with a mapped
  investment account ever call it.
- Cash balance of the Account itself is the `CASH-` Position when Plaid lists one; otherwise not tracked (0014).
- Later: Operations import for contribution room, a Connector-fed history of Positions.

## Addendum (2026-12-24): Securities are each owner's (#186)
Supersedes "Securities" above for sharing: a snapshot finds or creates the Security among those of the Account's User or
Household (0014 addendum), so nothing is hidden from search or adopted any more. `source = 'connector'` now says that its name
and kind come from a bank, which a later snapshot leaves alone; a typed one whose kind differs, or that another Member typed,
takes the bank's.
