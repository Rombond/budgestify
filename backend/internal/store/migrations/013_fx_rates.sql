-- Exchange rates (ADR 0012). fx_rate is the history of the automatic rates: units of to_currency per one
-- from_currency on a date, as the exact decimal text the source published (Bank of Canada: CAD per unit; ECB: per
-- EUR). source is "boc" or "ecb". Nothing is deleted: a re-fetch of a date replaces its row.
CREATE TABLE fx_rate (
	date VARCHAR(10) NOT NULL,
	from_currency VARCHAR(3) NOT NULL,
	to_currency VARCHAR(3) NOT NULL,
	rate VARCHAR(40) NOT NULL,
	source VARCHAR(16) NOT NULL,
	PRIMARY KEY (date, from_currency, to_currency)
);
CREATE INDEX fx_rate_pair ON fx_rate (from_currency, to_currency, date);

-- A forced rate of a Household overrides the automatic ones, whatever the date: units of to_currency (the
-- Household's Reference currency) per one from_currency.
CREATE TABLE household_fx_rate (
	household_id VARCHAR(191) NOT NULL REFERENCES households (id) ON DELETE CASCADE,
	from_currency VARCHAR(3) NOT NULL,
	to_currency VARCHAR(3) NOT NULL,
	rate VARCHAR(40) NOT NULL,
	updated_by VARCHAR(191),
	updated_at BIGINT NOT NULL,
	PRIMARY KEY (household_id, from_currency, to_currency)
);
