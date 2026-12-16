-- Account security (ADR 0003 addendum, #77). A disabled User cannot log in; nothing they own is deleted.
ALTER TABLE users ADD COLUMN disabled_at BIGINT;
-- The browser or app a session was opened with, so its User can recognise it.
ALTER TABLE sessions ADD COLUMN user_agent VARCHAR(191) NOT NULL DEFAULT '';
-- A single-use link an Admin gives someone who forgot their password. Only the SHA-256 of its token is stored.
CREATE TABLE password_resets (
	token_hash VARCHAR(191) NOT NULL PRIMARY KEY,
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	expires_at BIGINT NOT NULL
);
CREATE INDEX password_resets_user ON password_resets (user_id);
