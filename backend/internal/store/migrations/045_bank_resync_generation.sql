-- An account mapped while a full re-sync of the connection is running: a step carries the re-sync generation
-- it started with, and writes its progress only while that generation is still current, so the replay the new
-- mapping scheduled is not ended over it (ADR 0008 addendum, #141).
ALTER TABLE bank_connections ADD COLUMN resync_generation INTEGER NOT NULL DEFAULT 0;