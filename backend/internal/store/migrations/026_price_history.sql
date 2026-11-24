-- Which provider backfilled a Security's daily Price history (ADR 0019). Without a row for the running provider
-- the next refresh (or the first visit of a holding's detail page) fetches the whole five-year window instead of
-- only the days after the newest stored Price: a Plaid snapshot Price alone must not hide the missing history.
CREATE TABLE security_price_backfills (
	security_id VARCHAR(191) NOT NULL REFERENCES securities (id),
	provider VARCHAR(16) NOT NULL,
	from_date VARCHAR(10) NOT NULL,
	done_at BIGINT NOT NULL,
	PRIMARY KEY (security_id, provider)
);
