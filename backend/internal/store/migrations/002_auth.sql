-- Users, their OIDC identities, server-side sessions, invitations and in-flight OIDC logins.
CREATE TABLE users (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	login VARCHAR(191) NOT NULL,
	login_key VARCHAR(191) NOT NULL UNIQUE, -- lower-case login: uniqueness ignores case
	display_name VARCHAR(191) NOT NULL,
	password_hash TEXT, -- argon2id PHC string; NULL for OIDC-only users
	locale VARCHAR(35) NOT NULL,
	is_admin BOOLEAN NOT NULL,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL
);

CREATE TABLE identities (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	issuer VARCHAR(191) NOT NULL,
	subject VARCHAR(191) NOT NULL,
	created_at BIGINT NOT NULL,
	UNIQUE (issuer, subject)
);
CREATE INDEX identities_user ON identities (user_id);

-- Only the SHA-256 of the session token is stored.
CREATE TABLE sessions (
	token_hash VARCHAR(191) NOT NULL PRIMARY KEY,
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	created_at BIGINT NOT NULL,
	last_seen_at BIGINT NOT NULL,
	expires_at BIGINT NOT NULL -- absolute expiry; idle expiry is last_seen_at + idle timeout
);
CREATE INDEX sessions_user ON sessions (user_id);

CREATE TABLE invitations (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	token_hash VARCHAR(191) NOT NULL UNIQUE,
	created_by VARCHAR(191) REFERENCES users (id) ON DELETE SET NULL,
	created_at BIGINT NOT NULL,
	expires_at BIGINT NOT NULL,
	used_at BIGINT,
	used_by VARCHAR(191) REFERENCES users (id) ON DELETE SET NULL,
	revoked_at BIGINT
);

-- An OIDC login between the redirect to the provider and the callback. Keyed by the hash of the state, which
-- is also in a cookie of the browser that started it.
CREATE TABLE oidc_flows (
	state_hash VARCHAR(191) NOT NULL PRIMARY KEY,
	nonce VARCHAR(191) NOT NULL,
	verifier VARCHAR(191) NOT NULL,
	link_user_id VARCHAR(191) REFERENCES users (id) ON DELETE CASCADE,
	expires_at BIGINT NOT NULL
);
