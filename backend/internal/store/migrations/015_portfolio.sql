-- Portfolio and net worth (ADR 0014). Money is minor units (ADR 0001); quantities, prices and ratios are exact
-- decimal text.

-- Securities are shared by every User: a catalogue, not owned data.
CREATE TABLE securities (
	id VARCHAR(191) PRIMARY KEY,
	symbol VARCHAR(32) NOT NULL,
	name VARCHAR(200) NOT NULL,
	currency VARCHAR(3) NOT NULL,
	kind VARCHAR(8) NOT NULL CHECK (kind IN ('stock', 'etf', 'fund', 'crypto', 'cash')),
	created_by VARCHAR(191),
	created_at BIGINT NOT NULL,
	UNIQUE (symbol, currency)
);

-- Operations on an investment Account. security_id is NULL for a contribution, withdrawal or Account-wide
-- fee/interest. quantity: units for buy/sell, the ratio for a split. price: per unit in the Security's currency.
-- amount_minor: the gross amount in currency (>= 0; the direction comes from kind). external_id dedups imports.
CREATE TABLE investment_operations (
	id VARCHAR(191) PRIMARY KEY,
	account_id VARCHAR(191) NOT NULL REFERENCES accounts (id),
	security_id VARCHAR(191) REFERENCES securities (id),
	kind VARCHAR(16) NOT NULL CHECK (kind IN ('buy', 'sell', 'dividend', 'interest', 'fee', 'contribution', 'withdrawal', 'split')),
	date VARCHAR(10) NOT NULL,
	quantity VARCHAR(40),
	price VARCHAR(40),
	amount_minor BIGINT NOT NULL,
	fees_minor BIGINT NOT NULL DEFAULT 0,
	currency VARCHAR(3) NOT NULL,
	external_id VARCHAR(191),
	created_by VARCHAR(191),
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	deleted_at BIGINT
);
CREATE INDEX investment_operations_account ON investment_operations (account_id, date);
CREATE INDEX investment_operations_security ON investment_operations (security_id);
CREATE UNIQUE INDEX investment_operations_external ON investment_operations (account_id, external_id);

-- Positions are recomputed from the Operations (average cost) whenever one changes; only open ones are kept.
CREATE TABLE positions (
	account_id VARCHAR(191) NOT NULL REFERENCES accounts (id),
	security_id VARCHAR(191) NOT NULL REFERENCES securities (id),
	quantity VARCHAR(40) NOT NULL,
	cost_basis_minor BIGINT NOT NULL,
	realized_minor BIGINT NOT NULL,
	currency VARCHAR(3) NOT NULL,
	updated_at BIGINT NOT NULL,
	PRIMARY KEY (account_id, security_id)
);

CREATE TABLE security_prices (
	security_id VARCHAR(191) NOT NULL REFERENCES securities (id),
	date VARCHAR(10) NOT NULL,
	price VARCHAR(40) NOT NULL,
	source VARCHAR(16) NOT NULL,
	PRIMARY KEY (security_id, date)
);

-- Contribution room of a User: the yearly limit is entered by hand, the used part is summed from Operations.
CREATE TABLE contribution_room (
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	subtype VARCHAR(16) NOT NULL CHECK (subtype IN ('tfsa', 'rrsp', 'fhsa')),
	year INTEGER NOT NULL,
	limit_minor BIGINT NOT NULL,
	currency VARCHAR(3) NOT NULL,
	updated_at BIGINT NOT NULL,
	PRIMARY KEY (user_id, subtype, year)
);

-- One Net worth snapshot per scope and day, in the scope's reference currency.
CREATE TABLE net_worth_snapshots (
	scope VARCHAR(9) NOT NULL CHECK (scope IN ('household', 'user')),
	scope_id VARCHAR(191) NOT NULL,
	date VARCHAR(10) NOT NULL,
	currency VARCHAR(3) NOT NULL,
	assets_minor BIGINT NOT NULL,
	investments_minor BIGINT NOT NULL,
	liabilities_minor BIGINT NOT NULL,
	created_at BIGINT NOT NULL,
	PRIMARY KEY (scope, scope_id, date)
);
