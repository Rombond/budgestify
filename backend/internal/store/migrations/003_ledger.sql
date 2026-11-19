-- The ledger: Households and their Members, Accounts, Categories, Transactions (Transfers are two linked
-- Transactions) and the audit trail of financial rows. Money is BIGINT minor units + currency (ADR 0001).
CREATE TABLE households (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	name VARCHAR(191) NOT NULL,
	reference_currency VARCHAR(3) NOT NULL,
	created_by VARCHAR(191) REFERENCES users (id) ON DELETE SET NULL,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL
);

CREATE TABLE members (
	household_id VARCHAR(191) NOT NULL REFERENCES households (id) ON DELETE CASCADE,
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	role VARCHAR(16) NOT NULL, -- admin | member
	created_at BIGINT NOT NULL,
	PRIMARY KEY (household_id, user_id)
);
CREATE INDEX members_user ON members (user_id);

-- Owned by exactly one of a User (personal) or a Household (joint).
CREATE TABLE accounts (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	owner_user_id VARCHAR(191) REFERENCES users (id) ON DELETE CASCADE,
	household_id VARCHAR(191) REFERENCES households (id) ON DELETE CASCADE,
	name VARCHAR(191) NOT NULL,
	type VARCHAR(32) NOT NULL,
	investment_subtype VARCHAR(32), -- only for type investment
	currency VARCHAR(3) NOT NULL,
	opening_balance_minor BIGINT NOT NULL,
	hidden BOOLEAN NOT NULL,
	archived BOOLEAN NOT NULL,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	deleted_at BIGINT, -- soft delete: the History stays reachable
	CHECK ((owner_user_id IS NULL) <> (household_id IS NULL))
);
CREATE INDEX accounts_user ON accounts (owner_user_id);
CREATE INDEX accounts_household ON accounts (household_id);

-- A Household's categories, or a User's personal ones (exactly one owner). Unlimited depth through parent_id.
-- seed_key is the stable key of a seeded default (NULL for user-made ones); name is what the User edits.
CREATE TABLE categories (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	household_id VARCHAR(191) REFERENCES households (id) ON DELETE CASCADE,
	owner_user_id VARCHAR(191) REFERENCES users (id) ON DELETE CASCADE,
	parent_id VARCHAR(191) REFERENCES categories (id),
	seed_key VARCHAR(64),
	name VARCHAR(191) NOT NULL,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	CHECK ((owner_user_id IS NULL) <> (household_id IS NULL))
);
CREATE INDEX categories_household ON categories (household_id);
CREATE INDEX categories_user ON categories (owner_user_id);
CREATE INDEX categories_parent ON categories (parent_id);

-- A Household admin's offer to a User to become a Member; the User accepts or declines it.
CREATE TABLE household_invitations (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	household_id VARCHAR(191) NOT NULL REFERENCES households (id) ON DELETE CASCADE,
	invitee_user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	role VARCHAR(16) NOT NULL,
	invited_by VARCHAR(191) REFERENCES users (id) ON DELETE SET NULL,
	status VARCHAR(16) NOT NULL, -- pending | accepted | declined
	created_at BIGINT NOT NULL,
	responded_at BIGINT
);
CREATE INDEX household_invitations_invitee ON household_invitations (invitee_user_id, status);

-- owner_user_id NULL means Shared (owned by the Household); a line with no Household always has an owner. Lines on
-- a joint Account are always Shared; charged_user_id marks one as a Personal charge of that Member.
-- A Transfer is two rows sharing transfer_id; rate is the exact decimal used between their currencies, if any.
CREATE TABLE transactions (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	account_id VARCHAR(191) NOT NULL REFERENCES accounts (id),
	amount_minor BIGINT NOT NULL,
	currency VARCHAR(3) NOT NULL,
	date VARCHAR(10) NOT NULL, -- civil date YYYY-MM-DD
	description VARCHAR(500) NOT NULL,
	household_id VARCHAR(191) REFERENCES households (id),
	owner_user_id VARCHAR(191) REFERENCES users (id),
	charged_user_id VARCHAR(191) REFERENCES users (id),
	category_id VARCHAR(191) REFERENCES categories (id) ON DELETE SET NULL,
	note TEXT NOT NULL,
	tags TEXT NOT NULL, -- JSON array of strings
	transfer_id VARCHAR(191),
	rate VARCHAR(64),
	created_by VARCHAR(191) REFERENCES users (id) ON DELETE SET NULL,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	deleted_at BIGINT,
	CHECK (household_id IS NOT NULL OR owner_user_id IS NOT NULL)
);
CREATE INDEX transactions_account_date ON transactions (account_id, date);
-- the list's visibility predicate: owner_user_id = ? OR (owner_user_id IS NULL AND household_id IN (...))
CREATE INDEX transactions_household_date ON transactions (household_id, date);
CREATE INDEX transactions_household_owner_date ON transactions (household_id, owner_user_id, date, id);
CREATE INDEX transactions_owner_date ON transactions (owner_user_id, date, id);
CREATE INDEX transactions_category ON transactions (category_id);
CREATE INDEX transactions_transfer ON transactions (transfer_id);

-- One row per create, update or delete of a financial row (Accounts, Transactions). before/after are versioned
-- JSON snapshots of the row: before is NULL on create; a delete keeps the deleted row as after.
CREATE TABLE audit_log (
	id VARCHAR(191) NOT NULL PRIMARY KEY, -- UUIDv7: time-ordered
	entity_type VARCHAR(32) NOT NULL,
	entity_id VARCHAR(191) NOT NULL,
	action VARCHAR(16) NOT NULL, -- create | update | delete
	actor_id VARCHAR(191),
	at BIGINT NOT NULL,
	before_json TEXT,
	after_json TEXT
);
CREATE INDEX audit_log_entity ON audit_log (entity_type, entity_id, at);
