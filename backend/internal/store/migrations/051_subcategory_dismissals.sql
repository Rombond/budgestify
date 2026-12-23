-- Suggested subcategories a User declined (ADR 0022): per category set (household_id, '' for the personal one).
CREATE TABLE subcategory_dismissals (
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	household_id VARCHAR(191) NOT NULL DEFAULT '',
	seed_key VARCHAR(64) NOT NULL,
	created_at BIGINT NOT NULL,
	PRIMARY KEY (user_id, household_id, seed_key)
);
