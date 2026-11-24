-- A Security may be traded in another currency than the one it is held in (ADR 0019 addendum): Plaid can report an
-- Amazon line in CAD while the share trades in USD on Nasdaq. trading_currency is that trading currency
-- ('' when it is the Security's own), and trading_price the provider's close in it; price stays in the Security's
-- currency (converted on the day's rate), so every valuation keeps working on price alone.
ALTER TABLE securities ADD COLUMN trading_currency VARCHAR(3) NOT NULL DEFAULT '';
ALTER TABLE security_prices ADD COLUMN trading_price VARCHAR(40) NOT NULL DEFAULT '';
-- the first Yahoo backfill picked Canadian listings (AMZN.NE, a CDR) for US shares held in CAD: start over
DELETE FROM security_prices WHERE source = 'yahoo';
DELETE FROM security_price_backfills;
