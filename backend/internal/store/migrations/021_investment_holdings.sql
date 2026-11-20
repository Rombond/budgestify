-- Plaid Investments (ADR 0017): Holdings snapshots feed the Positions of an investment Account.

-- Securities may carry the identifiers a Connector reports.
ALTER TABLE securities ADD COLUMN isin VARCHAR(12);
ALTER TABLE securities ADD COLUMN cusip VARCHAR(9);
-- source: 'user' (typed, or from an Operation import) or 'connector' (created from a Holdings snapshot). A connector
-- Security with neither ISIN nor CUSIP stays out of the shared catalogue's search (it would show what someone holds).
ALTER TABLE securities ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT 'user';

-- A Position whose cost the Connector did not report has no gain or return (cost_known FALSE, cost_basis_minor 0).
ALTER TABLE positions ADD COLUMN cost_known BOOLEAN NOT NULL DEFAULT TRUE;

-- An Account listed here has its Positions from its Bank connection's latest Holdings snapshot (the Positions
-- source is the Connector); every other investment Account derives them from its Operations. as_of: the latest
-- price date of the snapshot (YYYY-MM-DD); synced_at: when it was taken; fed_since: the day the feed began (the
-- Operations decide Positions before it). The row goes with its connection (a sweep removes any that outlive it).
CREATE TABLE investment_feeds (
	account_id VARCHAR(191) NOT NULL PRIMARY KEY REFERENCES accounts (id),
	connection_id VARCHAR(191) NOT NULL,
	as_of VARCHAR(10) NOT NULL,
	synced_at BIGINT NOT NULL,
	fed_since VARCHAR(10) NOT NULL
);
CREATE INDEX investment_feeds_connection ON investment_feeds (connection_id);

-- Per connection: whether Plaid Investments is consented and working. investments_status: unknown (never
-- tried) | ok | consent_required (the Item lacks the consent: update-mode link) | not_supported (the institution
-- has no investments data) | error (investments_error_code). Never touches the transaction sync's status.
-- investments_enabled: the User opted in (update-mode link with the consent): holdings are never fetched otherwise.
-- holdings_skipped / holdings_skip_reason: holdings the last snapshot left out and their most common reason.
ALTER TABLE bank_connections ADD COLUMN investments_status VARCHAR(20) NOT NULL DEFAULT 'unknown';
ALTER TABLE bank_connections ADD COLUMN investments_error_code VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE bank_connections ADD COLUMN holdings_attempt_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE bank_connections ADD COLUMN holdings_sync_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE bank_connections ADD COLUMN investments_enabled BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE bank_connections ADD COLUMN holdings_skipped INTEGER NOT NULL DEFAULT 0;
ALTER TABLE bank_connections ADD COLUMN holdings_skip_reason VARCHAR(32) NOT NULL DEFAULT '';
