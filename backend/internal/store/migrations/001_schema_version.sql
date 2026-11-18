-- Bookkeeping only: one row per applied migration.
CREATE TABLE schema_version (
	version INTEGER NOT NULL PRIMARY KEY,
	name VARCHAR(191) NOT NULL,
	applied_at BIGINT NOT NULL
);
