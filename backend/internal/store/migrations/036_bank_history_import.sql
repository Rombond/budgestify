-- A bank account mapped after the connection had already synced: its past is still to be imported, by the connection's
-- full re-sync (ADR 0008 addendum, #88).
ALTER TABLE bank_connection_accounts ADD COLUMN import_history BOOLEAN NOT NULL DEFAULT FALSE;
