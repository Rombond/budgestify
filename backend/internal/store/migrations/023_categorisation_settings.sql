-- Auto-apply of Category suggestions (ADR 0016): one row per owner (a User for their personal lines, a Household for
-- its lines) that changed the default, which is off; updated_by is the User who last changed it (a Household's is
-- changed by any Member, so this is who). auto_apply: off | high (suggestions of 90 and above).
CREATE TABLE categorisation_settings (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	household_id VARCHAR(191) REFERENCES households (id) ON DELETE CASCADE,
	owner_user_id VARCHAR(191) REFERENCES users (id) ON DELETE CASCADE,
	auto_apply VARCHAR(8) NOT NULL CHECK (auto_apply IN ('off', 'high')),
	updated_at BIGINT NOT NULL,
	updated_by VARCHAR(191) NOT NULL DEFAULT '',
	CHECK ((household_id IS NULL) <> (owner_user_id IS NULL))
);
CREATE UNIQUE INDEX categorisation_settings_household ON categorisation_settings (household_id);
CREATE UNIQUE INDEX categorisation_settings_owner ON categorisation_settings (owner_user_id);
