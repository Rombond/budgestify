-- The day (YYYY-MM-DD) whose close the Bank balance is of: later lines are not in it, so they are left out when it is compared
-- with the Account's (ADR 0018 addendum). '' = the balance is of now, or the bank does not say.
ALTER TABLE account_bank_balances ADD COLUMN closed_on VARCHAR(10) NOT NULL DEFAULT '';
