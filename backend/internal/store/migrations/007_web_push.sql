-- Web Push alerts (ADR 0007). The server's VAPID key pair, generated once when none is configured.
CREATE TABLE push_vapid (
	id INTEGER NOT NULL PRIMARY KEY CHECK (id = 1),
	public_key VARCHAR(191) NOT NULL,
	private_key VARCHAR(191) NOT NULL,
	created_at BIGINT NOT NULL
);

-- One browser (device) subscribed to a User's alerts. The endpoint is the push service URL the browser gave;
-- it identifies the subscription. session_id is the session that last enabled it: logging out of that session
-- deletes it; a session that merely expires or is replaced leaves it (NULL).
-- failures counts consecutive failed sends; last_success_at is the last accepted send (0: none yet).
CREATE TABLE push_subscriptions (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	endpoint VARCHAR(2048) NOT NULL,
	endpoint_hash VARCHAR(191) NOT NULL UNIQUE,
	p256dh VARCHAR(191) NOT NULL,
	auth VARCHAR(191) NOT NULL,
	locale VARCHAR(16) NOT NULL,
	session_id VARCHAR(191) REFERENCES sessions (token_hash) ON DELETE SET NULL,
	failures INTEGER NOT NULL DEFAULT 0,
	last_success_at BIGINT NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL
);
CREATE INDEX push_subscriptions_user ON push_subscriptions (user_id);
CREATE INDEX push_subscriptions_session ON push_subscriptions (session_id);

-- A User's alert preferences; no row means every kind on.
CREATE TABLE notification_prefs (
	user_id VARCHAR(191) NOT NULL PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
	due_items INTEGER NOT NULL,
	cap_over INTEGER NOT NULL,
	coherence INTEGER NOT NULL,
	updated_at BIGINT NOT NULL
);

-- Households a User muted: no alert about their Shared charges or Caps.
CREATE TABLE notification_muted_households (
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	household_id VARCHAR(191) NOT NULL REFERENCES households (id) ON DELETE CASCADE,
	PRIMARY KEY (user_id, household_id)
);

-- Alerts already sent, so each is sent once: key = kind|tree|entity|period.
CREATE TABLE sent_alerts (
	user_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	alert_key VARCHAR(191) NOT NULL,
	sent_at BIGINT NOT NULL,
	PRIMARY KEY (user_id, alert_key)
);
CREATE INDEX sent_alerts_sent_at ON sent_alerts (sent_at);
