-- Accounts get a colour (#RRGGBB) and an icon (a lucide icon name from the list the API accepts), so a
-- Transaction list shows where each line comes from. Existing Accounts get a default by type.
ALTER TABLE accounts ADD COLUMN color VARCHAR(7) NOT NULL DEFAULT '#64748b';
ALTER TABLE accounts ADD COLUMN icon VARCHAR(32) NOT NULL DEFAULT 'landmark';

UPDATE accounts SET
	icon = CASE type
		WHEN 'checking' THEN 'landmark'
		WHEN 'savings' THEN 'piggy-bank'
		WHEN 'credit_card' THEN 'credit-card'
		WHEN 'loan' THEN 'hand-coins'
		WHEN 'line_of_credit' THEN 'banknote'
		WHEN 'investment' THEN 'trending-up'
		WHEN 'cash' THEN 'wallet'
		ELSE 'circle-dollar-sign'
	END,
	color = CASE type
		WHEN 'checking' THEN '#3b82f6'
		WHEN 'savings' THEN '#10b981'
		WHEN 'credit_card' THEN '#f97316'
		WHEN 'loan' THEN '#ef4444'
		WHEN 'line_of_credit' THEN '#eab308'
		WHEN 'investment' THEN '#8b5cf6'
		WHEN 'cash' THEN '#14b8a6'
		ELSE '#64748b'
	END;
