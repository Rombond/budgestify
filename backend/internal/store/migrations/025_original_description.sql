-- The bank's own wording of an imported Transaction (Plaid original_description), where the bank's note often
-- survives while the normalised description does not. A detail like merchant_name: no History, replaced on sync.
ALTER TABLE transaction_details ADD COLUMN original_description VARCHAR(500) NOT NULL DEFAULT '';
