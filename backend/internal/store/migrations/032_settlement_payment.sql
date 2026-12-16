-- The debtor's own line that paid a Settlement, beside transaction_id, the creditor's that received it (ADR 0013
-- addendum, #81). Either takes its line out of income and spending.
ALTER TABLE settlements ADD COLUMN paid_transaction_id VARCHAR(191) REFERENCES transactions (id);
CREATE UNIQUE INDEX settlements_paid_transaction ON settlements (paid_transaction_id);
