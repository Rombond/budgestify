-- Merchant key (ADR 0016): the normalised counterparty of a Transaction, derived from its description by
-- internal/merchant. '' until computed. derived_versions records which version of a normaliser produced the
-- stored values, so a change of its rules re-keys past lines in the background.
ALTER TABLE transactions ADD COLUMN merchant_key VARCHAR(191) NOT NULL DEFAULT '';
CREATE INDEX transactions_merchant_owner ON transactions (owner_user_id, merchant_key);
CREATE INDEX transactions_merchant_household ON transactions (household_id, merchant_key);

-- a Categorisation rule may match a Merchant exactly ('' = no such condition); used by a later slice
ALTER TABLE categorisation_rules ADD COLUMN merchant_key VARCHAR(191) NOT NULL DEFAULT '';

CREATE TABLE derived_versions (
	name VARCHAR(191) NOT NULL PRIMARY KEY,
	version INTEGER NOT NULL,
	updated_at BIGINT NOT NULL
);
