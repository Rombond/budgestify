-- Caps and Scenarios (ADR 0006). A Cap is a monthly limit on one category (its whole subtree), in its tree's
-- currency: the Household's Reference currency, or one currency shared by a User's personal Caps. One Cap per
-- category, so the cap is addressed by its category; deleting the category deletes its Cap (audited first).
CREATE TABLE caps (
	category_id VARCHAR(191) NOT NULL PRIMARY KEY REFERENCES categories (id) ON DELETE CASCADE,
	household_id VARCHAR(191) REFERENCES households (id) ON DELETE CASCADE,
	owner_user_id VARCHAR(191) REFERENCES users (id) ON DELETE CASCADE,
	amount_minor BIGINT NOT NULL CHECK (amount_minor >= 0),
	currency VARCHAR(3) NOT NULL,
	updated_by VARCHAR(191) REFERENCES users (id) ON DELETE SET NULL,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	CHECK ((household_id IS NULL) <> (owner_user_id IS NULL))
);
CREATE INDEX caps_household ON caps (household_id);
CREATE INDEX caps_owner ON caps (owner_user_id);

-- A Scenario: a named copy of a Household's (or a User's personal) plan with changed assumptions. Its
-- overrides (charges removed, lines set) are a versioned JSON document; it never touches real data.
CREATE TABLE scenarios (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	household_id VARCHAR(191) REFERENCES households (id) ON DELETE CASCADE,
	owner_user_id VARCHAR(191) REFERENCES users (id) ON DELETE CASCADE,
	name VARCHAR(191) NOT NULL,
	overrides_json TEXT NOT NULL,
	created_by VARCHAR(191) REFERENCES users (id) ON DELETE SET NULL,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	deleted_at BIGINT,
	CHECK ((household_id IS NULL) <> (owner_user_id IS NULL))
);
CREATE INDEX scenarios_household ON scenarios (household_id);
CREATE INDEX scenarios_owner ON scenarios (owner_user_id);
