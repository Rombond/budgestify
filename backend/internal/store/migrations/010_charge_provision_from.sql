-- Recurring charges: optional date from which a finite charge's first Due item is provisioned (forecast
-- smoothing, ADR 0005). NULL: the period rule alone.
ALTER TABLE recurring_charges ADD COLUMN provision_from VARCHAR(10);
