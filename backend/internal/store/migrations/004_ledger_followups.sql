-- Household invitations: they expire (expires_at), may be revoked (status revoked), and keep the login the admin
-- typed. invitee_user_id is NULL when no User could be reached (unknown login, or one who declined too often):
-- such a row is listed to the Household's admins like any other but is never acceptable, so the list does not
-- reveal which logins exist. The table is rebuilt because invitee_user_id becomes nullable.
CREATE TABLE household_invitations_new (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	household_id VARCHAR(191) NOT NULL REFERENCES households (id) ON DELETE CASCADE,
	invitee_user_id VARCHAR(191) REFERENCES users (id) ON DELETE CASCADE,
	invitee_login VARCHAR(191) NOT NULL, -- as typed
	invitee_login_key VARCHAR(191) NOT NULL, -- lower-case, as users.login_key
	role VARCHAR(16) NOT NULL,
	invited_by VARCHAR(191) REFERENCES users (id) ON DELETE SET NULL,
	status VARCHAR(16) NOT NULL, -- pending | accepted | declined | revoked
	created_at BIGINT NOT NULL,
	expires_at BIGINT NOT NULL,
	responded_at BIGINT
);
INSERT INTO household_invitations_new (id, household_id, invitee_user_id, invitee_login, invitee_login_key, role,
	invited_by, status, created_at, expires_at, responded_at)
	SELECT i.id, i.household_id, i.invitee_user_id, u.login, u.login_key, i.role, i.invited_by, i.status,
		i.created_at, i.created_at + 1209600, i.responded_at
	FROM household_invitations i JOIN users u ON u.id = i.invitee_user_id;
DROP TABLE household_invitations;
ALTER TABLE household_invitations_new RENAME TO household_invitations;
CREATE INDEX household_invitations_invitee ON household_invitations (invitee_user_id, status);
CREATE INDEX household_invitations_household ON household_invitations (household_id, status, invitee_login_key);
CREATE INDEX household_invitations_inviter ON household_invitations (invited_by, status);

-- Categories get a kind (expense | income); a subcategory always has its parent's kind. The seeded top-level
-- Income category and its whole subtree become income.
ALTER TABLE categories ADD COLUMN kind VARCHAR(16) NOT NULL DEFAULT 'expense';
UPDATE categories SET kind = 'income' WHERE id IN (
	WITH RECURSIVE sub (id) AS (
		SELECT id FROM categories WHERE seed_key = 'income' AND parent_id IS NULL
		UNION ALL
		SELECT c.id FROM categories c JOIN sub ON c.parent_id = sub.id
	)
	SELECT id FROM sub
);
