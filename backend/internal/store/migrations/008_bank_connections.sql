-- Bank connections (ADR 0008): a User's link to one bank login through an aggregator Connector (Plaid).
-- access_token is sealed (AES-256-GCM, "v1.<key id>.<data>", bound to the row id); never stored plain.
-- status: ok | login_required | error (error_code: the last failure's code, [A-Z0-9_], '' when none).
-- cursor: the provider's sync cursor ('' before the first sync). last_sync_at: last success, last_attempt_at:
-- last try (0: never). skipped / skip_reason: lines the last successful sync left out, and the most common reason.
CREATE TABLE bank_connections (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	provider VARCHAR(32) NOT NULL,
	item_id VARCHAR(191) NOT NULL,
	access_token TEXT NOT NULL,
	institution_name VARCHAR(191) NOT NULL,
	status VARCHAR(32) NOT NULL CHECK (status IN ('ok', 'login_required', 'error')),
	error_code VARCHAR(64) NOT NULL,
	cursor TEXT NOT NULL,
	last_sync_at BIGINT NOT NULL,
	last_attempt_at BIGINT NOT NULL,
	skipped INTEGER NOT NULL,
	skip_reason VARCHAR(32) NOT NULL,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	UNIQUE (provider, item_id)
);
CREATE INDEX bank_connections_user ON bank_connections (user_id);

-- The provider's accounts of a connection and where their transactions go: account_id (a Budgestify Account),
-- or ignored; neither = not decided yet (sync waits until every account is decided).
CREATE TABLE bank_connection_accounts (
	connection_id VARCHAR(191) NOT NULL REFERENCES bank_connections (id) ON DELETE CASCADE,
	external_id VARCHAR(191) NOT NULL,
	name VARCHAR(191) NOT NULL,
	mask VARCHAR(32) NOT NULL,
	type VARCHAR(32) NOT NULL,
	subtype VARCHAR(64) NOT NULL,
	currency VARCHAR(3) NOT NULL, -- '' when the provider gives none
	account_id VARCHAR(191) REFERENCES accounts (id),
	ignored BOOLEAN NOT NULL,
	PRIMARY KEY (connection_id, external_id),
	CHECK (NOT ignored OR account_id IS NULL)
);

-- An imported Transaction's provider id ("plaid:<transaction_id>", unique: imports are idempotent) and the
-- connection that imported or adopted it. A connection_id with no bank_connections row (unlinked) is no live
-- link: a re-linked bank adopts such lines instead of importing them twice. NULL for lines typed by a User.
ALTER TABLE transactions ADD COLUMN external_id VARCHAR(191);
ALTER TABLE transactions ADD COLUMN connection_id VARCHAR(191);
CREATE UNIQUE INDEX transactions_external ON transactions (external_id);
CREATE INDEX transactions_account_amount ON transactions (account_id, amount_minor, date);

-- Server-wide secrets that are not keys: the salt BUDGESTIFY_SECRET_PASSPHRASE is derived with (argon2id).
CREATE TABLE server_secrets (
	id INTEGER NOT NULL PRIMARY KEY CHECK (id = 1),
	kdf_salt VARCHAR(64) NOT NULL,
	created_at BIGINT NOT NULL
);
