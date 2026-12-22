-- Merchants a User ignores in the lines to categorise (ADR 0016): per category set (household_id, '' for the personal
-- one) and sign. Their lines stay uncategorised.
CREATE TABLE review_ignored (
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	household_id VARCHAR(191) NOT NULL DEFAULT '',
	merchant_key VARCHAR(191) NOT NULL,
	sign VARCHAR(3) NOT NULL CHECK (sign IN ('in', 'out')),
	created_at BIGINT NOT NULL,
	PRIMARY KEY (user_id, household_id, merchant_key, sign)
);
