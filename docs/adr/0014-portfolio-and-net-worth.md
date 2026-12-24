# 0014 — Portfolio, Contribution room and Net worth

**Status:** accepted (2026-11-19)

## Context
Release 1.0, M5: follow investments (Positions of TFSA, RRSP, FHSA, non-registered and crypto Accounts), the yearly
Contribution room of registered Accounts, and the household's Net worth over time. Investment Accounts already exist
(ADR 0004); money is integer minor units (ADR 0001), quantities and prices are decimals (ADR 0002), conversion
goes through `internal/fx` (ADR 0012).

## Decision
**Operations are the truth, Positions are derived.** Operations cannot be recorded, changed or deleted on an archived Account, and every change writes a History row (`audit_log`, entity `operation`) like a ledger line (ADR 0004). Within one day buys count before splits before sales, whatever the order of entry; a split's quantity is kept to 12 decimals. A User records Operations on an investment Account: buy, sell,
dividend, interest, fee, contribution, withdrawal, split (`investment_operations`, soft-deleted). The stored
Positions (`positions`) are rebuilt from all of an Account's Operations in one transaction at every create, edit
or delete (`portfolio.Replay`, pure). A change that would leave a sale uncovered is refused (409 `conflict`):
nothing can be inconsistent in storage.
- **Average cost.** A buy adds its gross amount (quantity × price, rounded half to even to the minor unit; sent by
  no client) and fees to the Cost basis; a sale removes its share (`basis × sold / held`, one rounding) and realises
  proceeds − fees − the share removed; a split multiplies the quantity and leaves the basis; dividend, interest,
  fee, contribution and withdrawal do not move a Position (no reinvestment, no automatic cash balance: cash held at
  a broker is a `cash` Security, or simply not tracked).
- **Currencies.** An Operation on a Security is in the Security's currency (a Security has exactly one); without a
  Security (contribution, withdrawal) in the Account's. Mixed currencies are `currency_mismatch`.
- **Securities** (first a catalogue shared by every User, now each owner's: see the addendum of 2026-12-24) (symbol, name, currency, kind stock/etf/fund/crypto/cash;
  unique per symbol and currency, symbol upper-cased). Search is local (symbol prefix or name substring). No
  provider-side symbol search yet.

**Prices.** `security_prices(security, date, price, source)`, exact decimal text. Valuation uses the latest Price on
or before the date; without one, the price of the latest buy or sale in the same Accounts (source `operation`:
works for a fund no provider knows, and never leaks another User's trades); without that, a `cash` Security is
worth 1; else the Position is returned without a value and counted `incomplete`, never guessed.
- **Seam** `portfolio.PriceProvider` (`Name`, `History(security, since)`). `FakePrices` serves tests (series set by
  hand, failures injected) and, as `DevPrices`, development: `BUDGESTIFY_PRICES=fake` gives every symbol a
  deterministic invented price. `BUDGESTIFY_PRICES` = `off` (default) | `yahoo` | `fake`. **Off by default, opt-in**: the adapter sends every held symbol to a
  third party, which a self-hosted app must not do unasked; off, Positions are valued from the Operations' own prices.
- **Real adapter: Yahoo Finance's public chart endpoint** (`portfolio/yahoo`), chosen because it needs no key or
  account, covers North American and European stocks, ETFs, mutual funds and crypto in one format, and returns
  daily history in one call. Alternatives rejected: Stooq (its CSV download now asks for a key obtained through a
  captcha), Alpha Vantage / Twelve Data / Finnhub (key and tight free quotas), CoinGecko (crypto only). Cost: the
  endpoint is unofficial and may change or throttle, so it is isolated in one package (a failure is logged, the
  previous Prices stay, Operation prices still value Positions) and its parser is tested on samples only; the
  quoted currency must equal the Security's or the series is refused (a `.TO` symbol is CAD). Crypto symbols
  without a pair get the Security's currency (`BTC` in CAD asks `BTC-CAD`). Fetched with `notify.Outbound`'s client. A quote in a subunit (`GBp`, `GBX`, `ZAc`, `ILA`) is divided by 100 into
  its major unit; the currency comparison is case-sensitive.
- **Failures.** A permanent failure (4xx other than 429, a currency mismatch, an unknown symbol) skips that Security for
  24 h and is logged, and does not fail the refresh; only network errors, 429 and 5xx fail it and bring the job's 15
  minute retry. Prices keep 10 significant digits and are bounded like an entered price (at most 12 decimals, below
  1e15; anything else is dropped, at parse and again on storage). A transient failure backs that Security off on its
  own (15 min, doubling to 6 h, reset by a success); the job is only reported, and retried after 15 minutes, when the
  provider failed for every Security it was asked about. At most 200 Securities are asked per run (the longest
  unasked first, so none starves) and a User may create 20 Securities an hour.
- **Refresh.** A background job (a minute after start, then every 6 h, retry after 15 min on failure, panics
  contained) asks the provider for each *held* Security (one with a live Operation; never cash) from its newest stored
  Price minus 7 days, or from a fixed five-year window (never from anyone's Operations, which would leak how long
  someone has held it); Prices dated in the future or not positive are dropped. Known
  limit: providers adjust history for splits, our quantity changes at the split's Operation, so a valuation dated
  before a split is off by the ratio.

**Valuation.** `Value = quantity × Price` in the Security's currency, converted with `fx.Resolve` at the rate of the
valuation date (a Household's forced rate applies; a later date is today) into the Reference currency in a single
rounding; the Cost basis is converted at the same rate, so `gain = value − cost` holds in both currencies. Simple
return = gain / Cost basis, a decimal ratio rounded to 4 places (absent for a zero basis). Valuing in the past
replays the Operations up to that date. No rate: the Position is shown in its own currency and left out of totals
(`incomplete`).

**Visibility (ADR 0004).** Everything is the ledger's: an Account the actor cannot see is 404 for Operations,
Portfolio and Net worth; Members record on a joint Account, only its User on a personal one (invisible to others).
A **personal tree** is the User's own personal Accounts, a **Household tree** the joint Accounts only, never its
Members' personal ones, in its Reference currency (another `currency` is 400). A personal tree's currency is the
`currency` parameter, else the Reference currency of the User's first Household by name, else CAD. Securities
are a shared catalogue, but their Prices reveal holdings, so `GET /securities/{id}/prices` answers only for a Security
with an Operation in an Account the User can see (404 otherwise); a Security carries no creation date, and the oldest Price returned is never older than the five-year fetch
 window, so it does not reveal when anyone first held it. Residual: the catalogue is shared, so a symbol's existence
 (search, a 409 on create) says that some User added it. (No longer: see the addendum of 2026-12-24.)

**Contribution room.** Per User, Account kind (TFSA, RRSP, FHSA) and year: the limit is entered by hand
(`contribution_room`, never derived from the CRA), `used` is the sum of the year's contribution Operations on the
User's own personal Accounts of that kind, each converted to the limit's currency at its date (no rate: counted in
`unconverted`). Status `unset | ok | full | over`; `remaining` can be negative. Withdrawals do not give room back
(the rule differs per kind and the limit is typed in anyway).

**Net worth** = assets + investments − liabilities of a tree on a date, in its currency, from the ledger as it is:
an Account's balance is its opening balance plus its live Transactions up to the date. Credit card, loan and line of
credit Accounts with a negative balance are liabilities (shown positive, subtracted); with a positive balance they
are assets; every other non-investment Account is an asset (an overdraft reduces assets). An investment Account is
its valued Positions as soon as it has a buy, sale or split, else its balance (an Account only fed by an
aggregator keeps working). Archived Accounts are left out of Net worth (but their contributions still count toward Contribution room, deleted
Accounts' too); hidden ones are not. An Account with no rate or no Price
is listed in `incompleteAccountIds`.
- **Snapshots.** `net_worth_snapshots(scope household|user, id, date, currency, assets, investments, liabilities)`,
  one per day, written by the same background job right after the Prices (so Prices come first), replacing the day's
  row; the first run of a day also fills the missing day before. A tree that fails is logged and does not stop the others. Household snapshots use the joint Accounts and its Reference currency; User snapshots the personal Accounts
  and the default currency above.
- **History.** On demand, one point per day or per month end (plus the last day), at most 92 points (day) or 120 (month); the Operations and Prices are loaded once and replayed in memory. A past day with a
  snapshot in that currency returns it; any other day, and today, is computed from the ledger as it is now, so a
  gap or a first run needs no backfill, and a snapshot preserves what was true on the day even if a Transaction was
  edited since.

**Plaid Investments: pending.** `portfolio.InvestmentFeed` (the Operations of one external account since a date)
with `FakeFeed`, and `Service.ImportOperations` (creates unknown Securities, skips an external id already imported,
deleted ones included) are the hook. Nothing calls Plaid: the Investments product would add to the Items of the
Trial plan (ADR 0008), which needs the owner's consent first. Importing holdings snapshots rather than Operations
is a later decision.

## Consequences
- Migration 015: `securities`, `investment_operations`, `positions`, `security_prices`, `contribution_room`,
  `net_worth_snapshots`.
- Cash balances of investment Accounts, dividends reinvested, realised-gain reports and tax lots are out of scope.
- Net worth history for a Household counts only joint Accounts; a User wanting a whole-family figure reads both.

## Amendment (2026-11-20, ADR 0017)
- "Plaid Investments: pending" is superseded: the owner consented, and ADR 0017 imports Holdings snapshots as the Positions source of Connector-fed Accounts (Operations buy/sell/split are then refused on them). `InvestmentFeed` stays the unused Operations hook.

## Addendum (2026-12-16): personal Reference currency (#85)
The personal Reference currency was the first Household's by name: creating or joining a trip called "Barcelona" changed every personal figure.
A User now chooses it in their profile (`users.currency`, `users.timezone`, migration 033). While unset it is that of their
**oldest home** Household, never a trip's, else the server's default. The migration froze what each User saw.

## Addendum (2026-12-16): one reading of the past (#86)
The Net worth history mixed stored snapshots with days computed from today's ledger, so linking a bank, anchoring an
opening balance or a late line made the curve fall and jump. Every day is now computed from the ledger as it is. The one
exception is an investment Account fed by a Connector, whose past Positions are not kept (0017): the job stores its value
each day (`account_value_snapshots`, migration 034). Days before that table take the investments of the old whole-tree
snapshot, when every fed Account was already fed. Correcting an old line changes the history, like the Cashflow and reports.

## Addendum (2026-12-16): possible contributions (#104)
Contribution room counts contribution Operations only, which no bank reports. The year's inflows of the User's own Accounts
of a kind that no contribution covers (same Account and amount, within 3 days) are now proposed, with what would be used if
they all were contributions. They are never counted alone: a move between two such Accounts or interest is not one.

## Addendum (2026-12-24): what cannot be valued (#187)
Two typed splits made a quantity whose value does not fit 64 bits, and every list holding that Account failed. A split's
ratio is now at most 1,000,000 for one either way, an amount or fee at most 10^15 minor units, and a buy, sale or split that
leaves a Position beyond that (or 10^15 units) is refused. A Position already beyond it is returned without a value and
counted `incomplete`, like one without a Price: it never fails its Account, the Portfolio or Net worth. Deleting an
Operation is never refused for that reason.

## Addendum (2026-12-24): a Security belongs to its Accounts' owner (#186)
The shared catalogue let any User falsify another's holdings (a ticker typed as `cash` before a bank reported it) and guess
them (search, the kind, id or 409 a creation answered). A Security now belongs to one User or one Household, unique per
symbol, currency and kind there (migration 056).
- **Seen**: a User's own and their Households'. Typing a symbol somebody else holds creates one's own, whatever they hold.
- **Used**: a personal Account uses its User's, a joint Account its Household's. An Operation recorded on a joint Account with a
  Security of the User's own is stored on the Household's one of the same symbol, currency and kind, created then without
  Prices, so Members share it. `MoveAccount` does the same to a whole Account, which keeps its Prices.
- **A bank's word wins**: a snapshot reuses the owner's Security but corrects a typed kind, and a name another Member typed (0017).
- **A wrong kind** on a hand-kept Account is corrected by adding the symbol with the right kind and editing the Operations.
- **Migration**: each owner that uses a Security, deleted Operations included, gets its own row with every Price; whoever only
  typed it keeps an empty one. The first holder keeps the id, a copy's is `<id>-<owner id>`.
- **Cost**: Prices of a symbol two owners hold are fetched and stored twice. Accepted: a self-hosted server has few Users, and
  one stored history would tell each when the other's bank reported it.
