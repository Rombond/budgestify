-- Bank balance and anchoring (ADR 0018). One row per Account that has ever been linked to a bank account:
-- the balance the Connector last reported and where the Account stands in its anchoring.
-- current_minor is in the Account's sign (a card's debt is negative); available_minor and limit_minor are the
-- provider's own figures (NULL when absent). as_of: when the bank says the figure is from (unix seconds, the
-- sync time when it gives none); 0 = no balance reported yet. The row is only read while the Account still has a
-- live mapping in bank_connection_accounts (connection_id + external_id), so an unlinked Account shows none.
-- anchor_state: pending (never anchored: the first sync with a balance anchors it when its opening balance is 0),
-- anchored, manual (its opening balance was set by hand, or it is a loan: only the explicit action changes it),
-- legacy (linked before ADR 0018: only the explicit action). drift_syncs: consecutive syncs that ended with a non-zero Drift.
CREATE TABLE account_bank_balances (
	account_id VARCHAR(191) NOT NULL PRIMARY KEY REFERENCES accounts (id),
	connection_id VARCHAR(191) NOT NULL DEFAULT '',
	external_id VARCHAR(191) NOT NULL DEFAULT '',
	currency VARCHAR(3) NOT NULL DEFAULT '',
	current_minor BIGINT NOT NULL DEFAULT 0,
	available_minor BIGINT,
	limit_minor BIGINT,
	as_of BIGINT NOT NULL DEFAULT 0,
	observed_at BIGINT NOT NULL DEFAULT 0,
	anchor_state VARCHAR(16) NOT NULL DEFAULT 'pending',
	anchored_at BIGINT NOT NULL DEFAULT 0,
	drift_syncs INTEGER NOT NULL DEFAULT 0,
	-- when the current non-zero Drift was first seen (unix seconds, 0 = none): it is flagged only after a day
	drift_since BIGINT NOT NULL DEFAULT 0,
	-- the opening balance a pending Account would be anchored on at the last sync; anchoring needs the same value
	-- at two consecutive syncs once the provider's history is complete
	candidate_minor BIGINT,
	-- whether the provider's history was complete at the last sync (while not, no Drift is flagged nor align allowed)
	history_complete BOOLEAN NOT NULL DEFAULT TRUE
);

-- Accounts already linked when this ships (the alpha ones), or that ever received a line from a connection, are
-- never rewritten silently: legacy.
INSERT INTO account_bank_balances (account_id, anchor_state)
SELECT u.account_id, 'legacy' FROM (
	SELECT account_id FROM bank_connection_accounts WHERE account_id IS NOT NULL
	UNION
	SELECT account_id FROM transactions WHERE connection_id IS NOT NULL AND connection_id <> ''
) u;
