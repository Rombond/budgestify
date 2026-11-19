-- Sharing (ADR 0013): Household kind, Split rules, trip Guests, membership history, who paid a Shared line in a
-- trip, and Settlements. Member ids in these tables are User ids or guest ids (UUIDs of different namespaces).
ALTER TABLE households ADD COLUMN kind VARCHAR(8) NOT NULL DEFAULT 'home' CHECK (kind IN ('home', 'trip'));

-- A Split rule override as JSON, for a Shared Recurring charge ('charge') or a Shared Transaction
-- ('transaction'). No row: the next level applies.
CREATE TABLE split_rules (
	scope VARCHAR(16) NOT NULL CHECK (scope IN ('charge', 'transaction')),
	scope_id VARCHAR(191) NOT NULL,
	household_id VARCHAR(191) NOT NULL REFERENCES households (id) ON DELETE CASCADE,
	rule_json TEXT NOT NULL,
	updated_by VARCHAR(191),
	updated_at BIGINT NOT NULL,
	PRIMARY KEY (scope, scope_id)
);
CREATE INDEX split_rules_household ON split_rules (household_id);

-- The Household default Split rule, versioned: a line follows the latest version whose effective_from (a civil
-- date) is not after the line's date. No version: equal across the Members of the line's date.
CREATE TABLE household_split_versions (
	household_id VARCHAR(191) NOT NULL REFERENCES households (id) ON DELETE CASCADE,
	effective_from VARCHAR(10) NOT NULL,
	rule_json TEXT NOT NULL,
	updated_by VARCHAR(191),
	updated_at BIGINT NOT NULL,
	PRIMARY KEY (household_id, effective_from)
);

-- Who was a Member of a Household when: one row per stay, User or Guest. left_at NULL: still a Member. Existing
-- Members count from the beginning (joined_at 0), so past balances do not change.
CREATE TABLE member_periods (
	household_id VARCHAR(191) NOT NULL REFERENCES households (id) ON DELETE CASCADE,
	member_id VARCHAR(191) NOT NULL,
	joined_at BIGINT NOT NULL,
	left_at BIGINT
);
CREATE INDEX member_periods_household ON member_periods (household_id, member_id);
INSERT INTO member_periods (household_id, member_id, joined_at, left_at) SELECT household_id, user_id, 0, NULL FROM members;

-- Members of a trip Household without a User account. Soft-deleted: past lines still name them.
CREATE TABLE household_guests (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	household_id VARCHAR(191) NOT NULL REFERENCES households (id) ON DELETE CASCADE,
	name VARCHAR(100) NOT NULL,
	created_by VARCHAR(191),
	created_at BIGINT NOT NULL,
	deleted_at BIGINT
);
CREATE INDEX household_guests_household ON household_guests (household_id);

-- Who paid a Shared line, when that is not its Account's User (a joint Account line of a trip Household).
CREATE TABLE transaction_payers (
	transaction_id VARCHAR(191) NOT NULL PRIMARY KEY REFERENCES transactions (id),
	household_id VARCHAR(191) NOT NULL REFERENCES households (id) ON DELETE CASCADE,
	member_id VARCHAR(191) NOT NULL
);

-- A payment between two Members. amount_minor > 0, in currency, converted at the rate of date.
CREATE TABLE settlements (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	household_id VARCHAR(191) NOT NULL REFERENCES households (id) ON DELETE CASCADE,
	from_member_id VARCHAR(191) NOT NULL,
	to_member_id VARCHAR(191) NOT NULL,
	amount_minor BIGINT NOT NULL CHECK (amount_minor > 0),
	currency VARCHAR(3) NOT NULL,
	date VARCHAR(10) NOT NULL,
	status VARCHAR(16) NOT NULL CHECK (status IN ('paid', 'confirmed', 'cancelled')),
	transaction_id VARCHAR(191) REFERENCES transactions (id),
	created_by VARCHAR(191),
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	CHECK (from_member_id <> to_member_id)
);
CREATE INDEX settlements_household ON settlements (household_id, created_at);
-- one Transaction confirms at most one Settlement
CREATE UNIQUE INDEX settlements_transaction ON settlements (transaction_id);
