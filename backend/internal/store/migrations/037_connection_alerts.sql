-- Alerts about a Bank connection that needs its User (ADR 0007 addendum, #83), on by default like the other kinds.
ALTER TABLE notification_prefs ADD COLUMN connections BOOLEAN NOT NULL DEFAULT TRUE;
