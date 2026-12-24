-- A Security belongs to one User or one Household (ADR 0014 addendum, #186): the catalogue shared by every User let one of
-- them set the kind and name of what another holds, and told what others hold. It is that of the Accounts it is used in.
-- UNIQUE (symbol, currency) cannot be dropped in place: the table and those that reference it are rebuilt.

-- One row per Security and owner that uses it (an Operation, deleted or not, or a Position), plus whoever typed it. The
-- first holder keeps the id, the others get a copy whose id adds the owner's.
CREATE TABLE security_scopes (
	old_id VARCHAR(191) NOT NULL,
	id VARCHAR(191) NOT NULL,
	owner_user_id VARCHAR(191),
	household_id VARCHAR(191),
	held INTEGER NOT NULL
);
INSERT INTO security_scopes (old_id, id, owner_user_id, household_id, held)
	SELECT o.security_id, '', a.owner_user_id, a.household_id, 1 FROM investment_operations o JOIN accounts a ON a.id = o.account_id
		WHERE o.security_id IS NOT NULL
	UNION
	SELECT p.security_id, '', a.owner_user_id, a.household_id, 1 FROM positions p JOIN accounts a ON a.id = p.account_id;
INSERT INTO security_scopes (old_id, id, owner_user_id, household_id, held)
	SELECT s.id, '', u.id, NULL, 0 FROM securities s JOIN users u ON u.id = s.created_by
		WHERE NOT EXISTS (SELECT 1 FROM security_scopes x WHERE x.old_id = s.id AND x.owner_user_id = u.id)
		AND (s.source = 'user' OR NOT EXISTS (SELECT 1 FROM security_scopes x WHERE x.old_id = s.id));
UPDATE security_scopes SET id = CASE WHEN EXISTS (SELECT 1 FROM security_scopes x WHERE x.old_id = security_scopes.old_id
		AND (x.held > security_scopes.held OR (x.held = security_scopes.held
			AND COALESCE(x.household_id, x.owner_user_id) < COALESCE(security_scopes.household_id, security_scopes.owner_user_id))))
	THEN old_id || '-' || COALESCE(household_id, owner_user_id) ELSE old_id END;

CREATE TABLE securities_new (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	owner_user_id VARCHAR(191) REFERENCES users (id) ON DELETE CASCADE,
	household_id VARCHAR(191) REFERENCES households (id) ON DELETE CASCADE,
	symbol VARCHAR(32) NOT NULL,
	name VARCHAR(200) NOT NULL,
	currency VARCHAR(3) NOT NULL,
	kind VARCHAR(8) NOT NULL CHECK (kind IN ('stock', 'etf', 'fund', 'crypto', 'cash')),
	created_by VARCHAR(191),
	created_at BIGINT NOT NULL,
	isin VARCHAR(12),
	cusip VARCHAR(9),
	source VARCHAR(16) NOT NULL DEFAULT 'user',
	trading_currency VARCHAR(3) NOT NULL DEFAULT '',
	provider_symbol VARCHAR(64) NOT NULL DEFAULT '',
	CHECK ((owner_user_id IS NULL) <> (household_id IS NULL)),
	UNIQUE (owner_user_id, symbol, currency, kind),
	UNIQUE (household_id, symbol, currency, kind)
);
-- who only typed it gets nothing of what the holders' bank or Price provider found out
INSERT INTO securities_new (id, owner_user_id, household_id, symbol, name, currency, kind, created_by, created_at, isin, cusip,
		source, trading_currency, provider_symbol)
	SELECT m.id, m.owner_user_id, m.household_id, s.symbol, s.name, s.currency, s.kind, s.created_by, s.created_at,
		CASE WHEN m.held = 1 THEN s.isin END, CASE WHEN m.held = 1 THEN s.cusip END, s.source,
		CASE WHEN m.held = 1 THEN s.trading_currency ELSE '' END, CASE WHEN m.held = 1 THEN s.provider_symbol ELSE '' END
	FROM security_scopes m JOIN securities s ON s.id = m.old_id;

CREATE TABLE investment_operations_new (
	id VARCHAR(191) PRIMARY KEY,
	account_id VARCHAR(191) NOT NULL REFERENCES accounts (id),
	security_id VARCHAR(191) REFERENCES securities_new (id),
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
INSERT INTO investment_operations_new (id, account_id, security_id, kind, date, quantity, price, amount_minor, fees_minor, currency,
		external_id, created_by, created_at, updated_at, deleted_at)
	SELECT o.id, o.account_id, m.id, o.kind, o.date, o.quantity, o.price, o.amount_minor, o.fees_minor, o.currency,
		o.external_id, o.created_by, o.created_at, o.updated_at, o.deleted_at
	FROM investment_operations o JOIN accounts a ON a.id = o.account_id
	LEFT JOIN security_scopes m ON m.old_id = o.security_id
		AND COALESCE(m.household_id, m.owner_user_id) = COALESCE(a.household_id, a.owner_user_id);

CREATE TABLE positions_new (
	account_id VARCHAR(191) NOT NULL REFERENCES accounts (id),
	security_id VARCHAR(191) NOT NULL REFERENCES securities_new (id),
	quantity VARCHAR(40) NOT NULL,
	cost_basis_minor BIGINT NOT NULL,
	realized_minor BIGINT NOT NULL,
	currency VARCHAR(3) NOT NULL,
	updated_at BIGINT NOT NULL,
	cost_known BOOLEAN NOT NULL DEFAULT TRUE,
	PRIMARY KEY (account_id, security_id)
);
INSERT INTO positions_new (account_id, security_id, quantity, cost_basis_minor, realized_minor, currency, updated_at, cost_known)
	SELECT p.account_id, m.id, p.quantity, p.cost_basis_minor, p.realized_minor, p.currency, p.updated_at, p.cost_known
	FROM positions p JOIN accounts a ON a.id = p.account_id
	JOIN security_scopes m ON m.old_id = p.security_id
		AND COALESCE(m.household_id, m.owner_user_id) = COALESCE(a.household_id, a.owner_user_id);

CREATE TABLE security_prices_new (
	security_id VARCHAR(191) NOT NULL REFERENCES securities_new (id),
	date VARCHAR(10) NOT NULL,
	price VARCHAR(40) NOT NULL,
	source VARCHAR(16) NOT NULL,
	trading_price VARCHAR(40) NOT NULL DEFAULT '',
	PRIMARY KEY (security_id, date)
);
INSERT INTO security_prices_new (security_id, date, price, source, trading_price)
	SELECT m.id, p.date, p.price, p.source, p.trading_price FROM security_prices p JOIN security_scopes m ON m.old_id = p.security_id
	WHERE m.held = 1;

CREATE TABLE security_price_backfills_new (
	security_id VARCHAR(191) NOT NULL REFERENCES securities_new (id),
	provider VARCHAR(16) NOT NULL,
	from_date VARCHAR(10) NOT NULL,
	done_at BIGINT NOT NULL,
	PRIMARY KEY (security_id, provider)
);
INSERT INTO security_price_backfills_new (security_id, provider, from_date, done_at)
	SELECT m.id, b.provider, b.from_date, b.done_at FROM security_price_backfills b JOIN security_scopes m ON m.old_id = b.security_id
	WHERE m.held = 1;

DROP TABLE investment_operations;
DROP TABLE positions;
DROP TABLE security_prices;
DROP TABLE security_price_backfills;
DROP TABLE securities;
DROP TABLE security_scopes;
-- (renaming the referenced table renames it in the REFERENCES of the others)
ALTER TABLE securities_new RENAME TO securities;
ALTER TABLE investment_operations_new RENAME TO investment_operations;
ALTER TABLE positions_new RENAME TO positions;
ALTER TABLE security_prices_new RENAME TO security_prices;
ALTER TABLE security_price_backfills_new RENAME TO security_price_backfills;
CREATE INDEX investment_operations_account ON investment_operations (account_id, date);
CREATE INDEX investment_operations_security ON investment_operations (security_id);
CREATE UNIQUE INDEX investment_operations_external ON investment_operations (account_id, external_id);
