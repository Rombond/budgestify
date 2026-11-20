-- What a Connector knows about an imported Transaction beyond its description (ADR 0016): the merchant it
-- recognised and its category guess (Plaid personal_finance_category). Kept apart from transactions: it is not
-- financial data of the line, has no History, and is replaced on every sync.
CREATE TABLE transaction_details (
	transaction_id VARCHAR(191) NOT NULL PRIMARY KEY REFERENCES transactions (id) ON DELETE CASCADE,
	merchant_name VARCHAR(191) NOT NULL,
	merchant_entity_id VARCHAR(191) NOT NULL,
	category_primary VARCHAR(100) NOT NULL,
	category_detailed VARCHAR(100) NOT NULL,
	category_confidence VARCHAR(16) NOT NULL,
	category_version VARCHAR(16) NOT NULL DEFAULT '',
	updated_at BIGINT NOT NULL
);

-- full re-sync of a connection (POST /connections/{id}/refresh): replayed from the first cursor in bounded steps,
-- resync_cursor is where the next step resumes; the connection's own cursor is never moved by it.
ALTER TABLE bank_connections ADD COLUMN full_resync BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE bank_connections ADD COLUMN resync_cursor TEXT NOT NULL DEFAULT '';
