-- Seeded categories follow the UI language until a User renames them (ADR 0004). name_custom is true once the name
-- is the User's own. Back-fill: a seeded row whose name is neither the English nor the French default of its seed
-- was renamed.
ALTER TABLE categories ADD COLUMN name_custom BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE categories SET name_custom = TRUE WHERE seed_key IS NOT NULL AND NOT (
	(seed_key = 'housing' AND name IN ('Housing', 'Logement')) OR
	(seed_key = 'rent' AND name IN ('Rent', 'Loyer')) OR
	(seed_key = 'utilities' AND name IN ('Utilities', 'Énergie et eau')) OR
	(seed_key = 'internet_phone' AND name IN ('Internet and phone', 'Internet et téléphone')) OR
	(seed_key = 'food' AND name IN ('Food', 'Alimentation')) OR
	(seed_key = 'groceries' AND name IN ('Groceries', 'Courses')) OR
	(seed_key = 'restaurants' AND name IN ('Restaurants', 'Restaurants')) OR
	(seed_key = 'transport' AND name IN ('Transport', 'Transport')) OR
	(seed_key = 'fuel' AND name IN ('Fuel', 'Carburant')) OR
	(seed_key = 'public_transport' AND name IN ('Public transport', 'Transports en commun')) OR
	(seed_key = 'health' AND name IN ('Health', 'Santé')) OR
	(seed_key = 'insurance' AND name IN ('Insurance', 'Assurances')) OR
	(seed_key = 'leisure' AND name IN ('Leisure', 'Loisirs')) OR
	(seed_key = 'subscriptions' AND name IN ('Subscriptions', 'Abonnements')) OR
	(seed_key = 'travel' AND name IN ('Travel', 'Voyages')) OR
	(seed_key = 'shopping' AND name IN ('Shopping', 'Achats')) OR
	(seed_key = 'income' AND name IN ('Income', 'Revenus')) OR
	(seed_key = 'salary' AND name IN ('Salary', 'Salaire')) OR
	(seed_key = 'other' AND name IN ('Other', 'Autre'))
);
