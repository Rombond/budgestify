# 0019 — Holding detail, Price history and Canadian symbols

**Status:** accepted (2026-11-24). Extends 0014 (Prices, Yahoo adapter) and 0017 (Holdings snapshots). Issue #53.

## Context
After linking a broker through Plaid Investments (0017) a User saw Positions but nothing behind them: no price,
no day change, no history, no chart, unlike a broker's app or TradingView. Prices were only fetched from five years back
for a Security with no stored Price at all, so a Security whose only Price was a Plaid snapshot never got a history.

## Decision
- **Holding.** A *Holding* detail is one Security across the investment Accounts of a scope (`GET /holdings/{securityId}`):
  one Account (`accountId`), else the personal tree or a Household's joint Accounts (same visibility and currency rules
  as the Portfolio, 0014). It carries the totals (quantity, Cost basis, average cost per unit = Cost basis / quantity,
  value, Unrealised gain and simple return, in the Security's currency and in the Reference currency), the last Price
  with its date and source, the day change, the weight, each Account's Position and the Operations on that Security.
  Cost and gain count only Positions whose cost is known (0017); a Connector's cash never counts in the cost.
- **Day change** = quantity × (last Price − the previous provider or Connector Price), shown with its ratio; Prices
  that come from an Operation or cash never make one. It is also on every `PositionValue` of the Portfolio and Account
  valuations (not in Net worth history, which replays many dates). **Weight** = Reference value / the Account's value
  (on a Position), or / the scope's value (on a Holding).
- **History is stored Prices.** `security_prices` already holds every day known from any source: provider (`yahoo`),
  Connector snapshot (`connector`) and Operation. The chart draws that and nothing else; without
  `BUDGESTIFY_PRICES=yahoo` it shows the Connector and Operation Prices only. No new Price table.
- **Backfill.** Migration 026 `security_price_backfills(security_id, provider)` records that a provider fetched the
  five-year window. A held Security the running provider has not backfilled is fetched for the whole window (by the
  6-hour job or on demand), whatever other Prices exist; afterwards only the days since the newest Price minus 7 are
  fetched. On demand: `POST /securities/{id}/prices/backfill`, called when a detail page opens (POST because it changes
  stored data, 0003); it waits up to 45 s, uses the same per-Security backoff as the job (so reopening the page never
  hammers Yahoo), one fetch per Security at a time shared with the job and at most two on-demand fetches on the server
  (else `pending`), detached from the request (leaving the page neither wastes the fetch nor counts as a failure), and
  answers `disabled | ready | pending | unavailable`.
  Same visibility as the Price history (a Security held in no visible Account is 404). The oldest Price returned is
  still never older than the five-year window (0014).
- **Symbol mapping** (`yahoo.Candidates`, pure). Plaid and brokers give bare tickers, Yahoo wants an exchange.
  In order: crypto without a pair → `BTC-CAD`; a symbol with a known exchange suffix (`.TO`, `.V`, `.NE`, `.CN`, `.L`…)
  is kept; a dotted share class becomes a dash (`BRK.B` → `BRK-B`, `REI.UN` → `REI-UN`); a USD line of a TSX fund
  (`XUS.U`) → `XUS-U.TO`; a Canadian-dollar stock, ETF or fund without exchange is tried as `.TO`, `.V`, `.NE` (NEO,
  where Canadian Depositary Receipts like AAPL.NE trade) then `.CN`; anything else is asked as it is. The first
  candidate Yahoo knows **in the Security's currency** answers (a 404 or a currency mismatch moves on to the next; a
  network error, 429 or 5xx stops) and is remembered in memory and asked first next time. Nothing is stored: the
  symbol the user sees is never rewritten. Canadian mutual fund codes Yahoo does not carry stay unknown (skipped 24 h)
  and keep their Plaid Prices. Tests use a saved chart sample and a local server standing in for Yahoo, never Yahoo.
- **Returns.** Per holding and per Account: Unrealised gain and simple return (0014). For a range of the chart the page
  computes the **period return** from the first and last Price of the range (price move over the first Price; it
  ignores quantity changes and dividends). Time-weighted return is not done (follow-up).

## Consequences
- Migration 026. Two endpoints and `PositionValue` gains `previousPrice`, `dayChange`, `dayChangeRatio`, `weight`.
- Operation prices stay out of history lines' day change; only provider and Connector Prices make one.
- The Plaid holdings snapshot itself is not kept (a new one replaces the last, 0017): its Prices are history, its
  quantities are not. Later: keep dated snapshots, time-weighted return, dividends in the period return.

## Addendum (2026-11-24): trading currency

**Context.** Plaid can report an Amazon line held in a CAD account as a CAD Security. The
first symbol mapping looked for a CAD listing and found `AMZN.NE`, the NEO CDR (about a fifth of the share), so
the price, value, gain and weight were all wrong. Plaid's own price for such a line is not reliably in the labelled
currency either.

**Decision.**
- Candidates for a CAD stock or ETF without an exchange: `.TO`, then the **US listing** (bare symbol), then `.V`,
  `.NE`, `.CN`. A fund stays on Canadian exchanges. A Security that already has a trading currency, or a US ISIN,
  asks its US listing first: once its Connector Prices are dropped nothing else would refuse a TSX homonym after a
  restart forgets the symbol that answered.
- A candidate quoted in another major currency is converted into the Security's currency with Yahoo's daily rate
  (`USDCAD=X`, the latest earlier rate on a day without one); the close is kept as the **trading price**
  (`security_prices.trading_price`) and the Security gets a **trading currency** (`securities.trading_currency`,
  `''` when it trades in its own). `price` stays in the Security's currency, so every valuation is unchanged.
- A candidate whose latest Price is more than 2.5× away (either way) from the Security's latest Connector Price is
  taken for another security (a CDR, a homonym) and the next candidate is tried.
- Once a Security has a trading currency its Connector Prices are dropped and no longer stored (Prices come from
  the provider only). When the listing that answers changes trading currency, the provider's stored Prices of the
  Security are dropped with its backfill mark, so two listings never join and the whole window is fetched again.
- Migration 027 deletes the Yahoo Prices and backfill marks stored by the first mapping: everything is fetched again.
- The web reads such a Security in its trading currency (price, average cost, value, gain, day change, chart,
  period return), with the held-currency figure below. The conversion is display only (the rate of the latest
  Price); stored amounts stay exact in the held currency. The day change is read from the trading prices of the
  two Prices (else converted), so the exchange rate's move does not show as the share's.

## Addendum (2026-12-16): every market (#63)

**Context.** Only a CAD Security had local exchanges to try. A ticker is also ambiguous between exchanges: `SAN` is
Sanofi in Paris and Santander in Madrid.

**Decision.**
- A Security with an ISIN (reported by the Connector, or typed as its symbol) is resolved through Yahoo's search by
  ISIN first, once per server run. Listings in the Security's currency go first. A share whose ISIN is from the
  currency's own country but that Yahoo files under its US listing (`SHOP`) is tried on the local main exchange first.
- The ticker candidates follow: the main exchanges of the Security's currency, the US listing, then the currency's
  other exchanges (`yahoo/exchanges.go`). Canadian behaviour is unchanged.
- A failed search (throttled, offline) falls back to the ticker for that fetch only; the symbol found is not
  remembered, so the ISIN is asked again. The plausibility check applies to every candidate.
- An ISIN tells Yahoo which security is held, as a ticker already did; prices stay opt-in (`BUDGESTIFY_PRICES=yahoo`).
- Without an ISIN or a Connector Price, a homonym on an earlier exchange of the same currency can still answer: type
  the symbol with its suffix (`SAN.MC`).

## Addendum (2026-12-16): the listing is remembered (#92)
The stored history was dropped only when the trading currency changed, so two listings in one currency could join. The
symbol that answered is stored (`securities.provider_symbol`, migration 038). When another one answers, or none is known
yet, its whole five-year window replaces the stored one in the same refresh. A symbol found without its ISIN search (it
failed) is tentative: its Prices are kept, not its name nor the backfill mark, so the next refresh asks again. The ISIN
search is no longer repeated after each restart.

## Addendum (2026-12-25): the cost is in the trading currency too

**Context.** For a US share, Plaid can send the US-dollar price **and** the US-dollar cost, both labelled with the account's CAD.
The price was already ignored; the cost was read as CAD and compared with a value in CAD, so a loss could show as a gain.

**Decision.**
- When a Security has a trading currency and the Connector's price is nearer to the trading price than to the converted one, the
  cost of that snapshot is in the trading currency: `positions.currency` says so. A price that agrees with its label leaves the
  cost as labelled.
- The first snapshot comes before the trading currency is known: the price refresh that finds it relabels the stored cost.
- Valuation converts such a cost at the rate the Price itself was converted with. The return is therefore the one in the trading
  currency; the API still gives the cost and gain in the Security's currency. The exchange rate's effect since the purchase is not
  known. With no rate the cost is unknown.
