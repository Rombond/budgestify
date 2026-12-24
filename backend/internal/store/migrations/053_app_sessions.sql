-- Native apps (ADR 0023). An App session is a session with a device name: its token travels in the Authorization header.
ALTER TABLE sessions ADD COLUMN device_name VARCHAR(191) NOT NULL DEFAULT '';
-- The PKCE challenge of the app that started an OIDC login; NULL for a browser's.
ALTER TABLE oidc_flows ADD COLUMN app_challenge VARCHAR(191);
-- What an app exchanges for its App session once the login browser has come back to it. Only the SHA-256 is stored.
CREATE TABLE app_login_codes (
	code_hash VARCHAR(191) NOT NULL PRIMARY KEY,
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	challenge VARCHAR(191) NOT NULL,
	expires_at BIGINT NOT NULL
);
