-- The session that added or last changed a channel: ending it (not logging out, not expiry) turns the channel off.
-- NULL once that session is gone, and for the channels older than this column.
ALTER TABLE notification_channels ADD COLUMN session_id VARCHAR(191) REFERENCES sessions (token_hash) ON DELETE SET NULL;
CREATE INDEX notification_channels_session ON notification_channels (session_id);
