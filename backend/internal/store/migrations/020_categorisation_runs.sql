-- Categorisation runs (ADR 0016): one undoable bulk change of categories, with what each line was before and
-- after. stamp is the line's updated_at right after the run wrote it: an undo reverts a line only while it still
-- has that stamp (and the run's category), so a later edit is never overwritten. Category ids carry no foreign
-- key: deleting a category must not be blocked by an old run, and undo checks they still exist.
CREATE TABLE categorisation_runs (
	id VARCHAR(191) NOT NULL PRIMARY KEY,
	actor_id VARCHAR(191) NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	household_id VARCHAR(191) REFERENCES households (id) ON DELETE CASCADE,
	mode VARCHAR(16) NOT NULL CHECK (mode IN ('groups', 'lines', 'suggestions', 'rules')),
	created_at BIGINT NOT NULL,
	undone_at BIGINT,
	categorised INTEGER NOT NULL DEFAULT 0,
	settled INTEGER NOT NULL DEFAULT 0,
	skipped INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX categorisation_runs_actor ON categorisation_runs (actor_id, created_at);

CREATE TABLE categorisation_run_lines (
	run_id VARCHAR(191) NOT NULL REFERENCES categorisation_runs (id) ON DELETE CASCADE,
	transaction_id VARCHAR(191) NOT NULL REFERENCES transactions (id) ON DELETE CASCADE,
	before_category_id VARCHAR(191),
	before_source VARCHAR(16),
	after_category_id VARCHAR(191) NOT NULL,
	after_source VARCHAR(16) NOT NULL,
	stamp BIGINT NOT NULL,
	settled_charge_id VARCHAR(191),
	settled_date VARCHAR(10),
	PRIMARY KEY (run_id, transaction_id)
);
CREATE INDEX categorisation_run_lines_transaction ON categorisation_run_lines (transaction_id);
