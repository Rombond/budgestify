-- What an investment Account fed by a Connector was worth at the end of a day, in its own currency (ADR 0014 addendum,
-- #86): the only part of a past Net worth that cannot be computed again, since its past Positions are not kept. The
-- whole-tree net_worth_snapshots are no longer written, and only read for their investments before this table.
CREATE TABLE account_value_snapshots (
	account_id VARCHAR(191) NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
	date VARCHAR(10) NOT NULL,
	currency VARCHAR(3) NOT NULL,
	value_minor BIGINT NOT NULL,
	created_at BIGINT NOT NULL,
	PRIMARY KEY (account_id, date)
);
