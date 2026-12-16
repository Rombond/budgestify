-- Noticing that a regular bill changed price (ADR 0005 addendum, #103). amount_varies: the amount is an estimate (hydro,
-- groceries), never flagged. ignored_price_minor: the real price its User chose to ignore, NULL for none.
ALTER TABLE recurring_charges ADD COLUMN amount_varies BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE recurring_charges ADD COLUMN ignored_price_minor BIGINT;
