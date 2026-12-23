-- Automatic sorting (ADR 0021). hands_off: a User undid what an automatic path did to the line (cleared its category,
-- unlinked its Transfer, undid the run): no automatic pass touches it again.
ALTER TABLE transactions ADD COLUMN hands_off BOOLEAN NOT NULL DEFAULT FALSE;

-- auto_apply gains 'all' (every proposable Category suggestion), now what an owner who never chose gets. The CHECK of
-- migration 023 cannot be altered in place: the table is rebuilt.
CREATE TABLE categorisation_settings_new (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	household_id VARCHAR(191) REFERENCES households (id) ON DELETE CASCADE,
	owner_user_id VARCHAR(191) REFERENCES users (id) ON DELETE CASCADE,
	auto_apply VARCHAR(8) NOT NULL CHECK (auto_apply IN ('off', 'high', 'all')),
	updated_at BIGINT NOT NULL,
	updated_by VARCHAR(191) NOT NULL DEFAULT '',
	CHECK ((household_id IS NULL) <> (owner_user_id IS NULL))
);
INSERT INTO categorisation_settings_new (id, household_id, owner_user_id, auto_apply, updated_at, updated_by)
	SELECT id, household_id, owner_user_id, auto_apply, updated_at, updated_by FROM categorisation_settings;
DROP TABLE categorisation_settings;
ALTER TABLE categorisation_settings_new RENAME TO categorisation_settings;
CREATE UNIQUE INDEX categorisation_settings_household ON categorisation_settings (household_id);
CREATE UNIQUE INDEX categorisation_settings_owner ON categorisation_settings (owner_user_id);
