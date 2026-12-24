-- Entries a client may send twice (ADR 0024): the key it gave one, and what was recorded for it. entity_id is a Transaction
-- or a Transfer, by kind; no foreign key, a key outlives what it recorded.
CREATE TABLE idempotency_keys (
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	idem_key VARCHAR(191) NOT NULL,
	kind VARCHAR(20) NOT NULL,
	request_hash VARCHAR(191) NOT NULL,
	entity_id VARCHAR(191) NOT NULL,
	created_at BIGINT NOT NULL,
	PRIMARY KEY (user_id, idem_key)
);
