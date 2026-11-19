-- Categorisation rules (ADR 0011): a condition on a Transaction that sets its category and may settle a Due item.
-- Owned like a Category: by a Household (shared by its Members) or by one User (personal). position orders the
-- rules of one owner: the first matching rule wins. A rule whose category is deleted is deleted with it.
-- A condition left empty ('' / 'any' / NULL) does not constrain; at least one must be set (checked by the ledger).
-- min_minor / max_minor bound the absolute amount, in amount_currency.
CREATE TABLE categorisation_rules (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	household_id VARCHAR(191) REFERENCES households (id) ON DELETE CASCADE,
	owner_user_id VARCHAR(191) REFERENCES users (id) ON DELETE CASCADE,
	name VARCHAR(191) NOT NULL,
	position INTEGER NOT NULL,
	contains VARCHAR(191) NOT NULL,
	starts_with VARCHAR(191) NOT NULL,
	account_id VARCHAR(191) REFERENCES accounts (id) ON DELETE CASCADE,
	sign VARCHAR(8) NOT NULL CHECK (sign IN ('any', 'in', 'out')),
	amount_currency VARCHAR(3) NOT NULL,
	min_minor BIGINT,
	max_minor BIGINT,
	category_id VARCHAR(191) NOT NULL REFERENCES categories (id) ON DELETE CASCADE,
	charge_id VARCHAR(191) REFERENCES recurring_charges (id) ON DELETE SET NULL,
	created_by VARCHAR(191) REFERENCES users (id) ON DELETE SET NULL,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	CHECK ((owner_user_id IS NULL) <> (household_id IS NULL))
);
CREATE INDEX categorisation_rules_owner ON categorisation_rules (owner_user_id, position);
CREATE INDEX categorisation_rules_household ON categorisation_rules (household_id, position);
CREATE INDEX categorisation_rules_category ON categorisation_rules (category_id);
