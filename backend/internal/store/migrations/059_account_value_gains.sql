-- What the Positions of an investment Account fed by a Connector had cost and gained at the end of a day, next to what they
-- were worth (ADR 0026): the gain of a past day cannot be computed again. NULL on the days stored before: unknown, never guessed.
ALTER TABLE account_value_snapshots ADD COLUMN cost_minor BIGINT;
ALTER TABLE account_value_snapshots ADD COLUMN gain_minor BIGINT;
