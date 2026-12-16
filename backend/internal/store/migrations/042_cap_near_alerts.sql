-- Alerts for a Cap at 80 % (ADR 0007 addendum, #102), on by default like the other kinds.
ALTER TABLE notification_prefs ADD COLUMN cap_near BOOLEAN NOT NULL DEFAULT TRUE;
