-- An archived Household (a finished trip, a test) leaves the picker and the alerts and stays readable (#91).
ALTER TABLE households ADD COLUMN archived_at BIGINT;
