-- A Recurring charge put aside a little every month (ADR 0006 addendum): it counts for its Monthly-equivalent amount in
-- Left to live. The others count whole in the month they fall due.
ALTER TABLE recurring_charges ADD COLUMN set_aside BOOLEAN NOT NULL DEFAULT FALSE;
