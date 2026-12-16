-- The description the Connector last gave a line (ADR 0008 addendum, #87): an update from the bank replaces the line's
-- description only while it still is that one. NULL for a line imported before this column, or typed.
ALTER TABLE transactions ADD COLUMN connector_description VARCHAR(500);
