-- Card purchases a bank announced and has not posted yet (ADR 0008 addendum, #96). Not Transactions: no History, match,
-- balance nor category edit. A line goes when the bank removes or posts it, or after some days.
CREATE TABLE pending_lines (
	external_id VARCHAR(191) NOT NULL PRIMARY KEY,
	connection_id VARCHAR(191) NOT NULL REFERENCES bank_connections (id) ON DELETE CASCADE,
	account_id VARCHAR(191) NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
	amount_minor BIGINT NOT NULL,
	currency VARCHAR(3) NOT NULL,
	date VARCHAR(10) NOT NULL,
	description VARCHAR(500) NOT NULL,
	category_id VARCHAR(191) REFERENCES categories (id) ON DELETE SET NULL
);
CREATE INDEX pending_lines_account ON pending_lines (account_id, date);
