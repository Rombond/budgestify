-- Extra alert channels (ADR 0009). A User's ntfy topic or Telegram chat; "secret" is the ntfy access token or the
-- Telegram bot token, sealed with the secretbox (never plain). target = ntfy topic or Telegram chat id.
-- failures counts consecutive failed sends; last_error is a short code with no secret (HTTP status...).
CREATE TABLE notification_channels (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	kind VARCHAR(16) NOT NULL,
	name VARCHAR(191) NOT NULL,
	enabled INTEGER NOT NULL,
	server_url VARCHAR(2048) NOT NULL,
	target VARCHAR(191) NOT NULL,
	secret VARCHAR(2048) NOT NULL,
	locale VARCHAR(16) NOT NULL,
	failures INTEGER NOT NULL DEFAULT 0,
	last_success_at BIGINT NOT NULL DEFAULT 0,
	last_error VARCHAR(191) NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL
);
CREATE INDEX notification_channels_user ON notification_channels (user_id);

-- A native app's device token, delivered through the server's Push relay. session_id is the session that last
-- registered it (logging out of it deletes the device; an expired session leaves it, like Web Push). failures
-- counts consecutive failed sends; last_success_at is the last accepted one (0: none yet).
CREATE TABLE push_devices (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	platform VARCHAR(16) NOT NULL,
	token VARCHAR(1024) NOT NULL,
	token_hash VARCHAR(191) NOT NULL UNIQUE,
	locale VARCHAR(16) NOT NULL,
	session_id VARCHAR(191) REFERENCES sessions (token_hash) ON DELETE SET NULL,
	failures INTEGER NOT NULL DEFAULT 0,
	last_success_at BIGINT NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL
);
CREATE INDEX push_devices_user ON push_devices (user_id);
CREATE INDEX push_devices_session ON push_devices (session_id);
