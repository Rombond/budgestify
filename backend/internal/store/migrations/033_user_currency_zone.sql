-- The personal tree's own Reference currency and time zone (ADR 0014, 0020 addenda, #85). NULL: the User's oldest home
-- Household's, else the server's. Each User keeps what they see today, from their first home by name, never a trip.
ALTER TABLE users ADD COLUMN currency VARCHAR(3);
ALTER TABLE users ADD COLUMN timezone VARCHAR(64);
UPDATE users SET
	currency = (SELECT h.reference_currency FROM households h JOIN members m ON m.household_id = h.id
		WHERE m.user_id = users.id AND h.kind = 'home' ORDER BY h.name, h.id LIMIT 1),
	timezone = (SELECT NULLIF(h.timezone, '') FROM households h JOIN members m ON m.household_id = h.id
		WHERE m.user_id = users.id AND h.kind = 'home' ORDER BY h.name, h.id LIMIT 1);
