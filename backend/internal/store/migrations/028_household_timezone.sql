-- The IANA time zone a Household's civil days follow ("America/Toronto"): what "today" is for its Due items, balances,
-- current month and alerts (ADR 0020). '' is the server's default zone (BUDGESTIFY_TIMEZONE).
ALTER TABLE households ADD COLUMN timezone VARCHAR(64) NOT NULL DEFAULT '';
