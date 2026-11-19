-- Recurring charges and the Due items a User acted on (ADR 0005). Due items are computed from the charge's
-- schedule; only a match or a skip is stored, one row per (charge, date).
-- Ownership as transactions: owner_user_id NULL means Shared (owned by household_id).
CREATE TABLE recurring_charges (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	household_id VARCHAR(191) REFERENCES households (id),
	owner_user_id VARCHAR(191) REFERENCES users (id),
	name VARCHAR(191) NOT NULL,
	amount_minor BIGINT NOT NULL,
	currency VARCHAR(3) NOT NULL,
	account_id VARCHAR(191) REFERENCES accounts (id),
	category_id VARCHAR(191) REFERENCES categories (id) ON DELETE SET NULL,
	every_n INTEGER NOT NULL CHECK (every_n BETWEEN 1 AND 1000),
	unit VARCHAR(16) NOT NULL CHECK (unit IN ('day', 'week', 'month', 'year')),
	day_mode VARCHAR(32) NOT NULL CHECK (day_mode IN ('fixed', 'last_day', 'last_business_day')),
	start_date VARCHAR(10) NOT NULL,
	end_date VARCHAR(10),
	occurrence_count INTEGER NOT NULL CHECK (occurrence_count >= 0), -- 0: unlimited
	grace_days INTEGER NOT NULL CHECK (grace_days BETWEEN 0 AND 90),
	archived BOOLEAN NOT NULL,
	created_by VARCHAR(191) REFERENCES users (id) ON DELETE SET NULL,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	deleted_at BIGINT,
	CHECK (household_id IS NOT NULL OR owner_user_id IS NOT NULL)
);
CREATE INDEX recurring_charges_owner ON recurring_charges (owner_user_id);
CREATE INDEX recurring_charges_household ON recurring_charges (household_id, owner_user_id);
CREATE INDEX recurring_charges_category ON recurring_charges (category_id);

-- A Due item someone matched to a Transaction or skipped. One Transaction settles at most one Due item.
CREATE TABLE due_items (
	charge_id VARCHAR(191) NOT NULL REFERENCES recurring_charges (id),
	date VARCHAR(10) NOT NULL,
	transaction_id VARCHAR(191) REFERENCES transactions (id),
	skipped BOOLEAN NOT NULL,
	updated_by VARCHAR(191) REFERENCES users (id) ON DELETE SET NULL,
	updated_at BIGINT NOT NULL,
	PRIMARY KEY (charge_id, date),
	CHECK ((skipped AND transaction_id IS NULL) OR (NOT skipped AND transaction_id IS NOT NULL))
);
CREATE UNIQUE INDEX due_items_transaction ON due_items (transaction_id);
