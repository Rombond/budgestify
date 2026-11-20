-- Recurring charge suggestions a User dealt with (ADR 0016). kind 'dismissed': hidden for that User for good;
-- 'accepted': the Recurring charge charge_id was created from it (the suggestion stays hidden while that charge is
-- live). A suggestion is identified by its scope (the category set and ownership of its lines, opaque), Merchant key,
-- sign and Account. Account and charge ids carry no foreign key: they must not block a delete.
CREATE TABLE charge_suggestion_dismissals (
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	kind VARCHAR(10) NOT NULL CHECK (kind IN ('dismissed', 'accepted')),
	scope VARCHAR(191) NOT NULL,
	merchant_key VARCHAR(191) NOT NULL,
	sign VARCHAR(3) NOT NULL CHECK (sign IN ('in', 'out')),
	account_id VARCHAR(191) NOT NULL,
	charge_id VARCHAR(191) NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL,
	PRIMARY KEY (user_id, kind, scope, merchant_key, sign, account_id)
);

-- a run that only matched past lines to the Due items of a new charge (its mode stays 'groups')
ALTER TABLE categorisation_runs ADD COLUMN kind VARCHAR(16) NOT NULL DEFAULT '';
