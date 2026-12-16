-- The amounts a Recurring charge had over time (ADR 0005 addendum, #89), so a raise or a price change never rewrites
-- past months. Rows exist only once an amount changed: the first has effective_from '' (since the beginning), the
-- last one equals recurring_charges.amount_minor. Same currency and sign as the charge.
CREATE TABLE recurring_charge_amounts (
	charge_id VARCHAR(191) NOT NULL REFERENCES recurring_charges (id) ON DELETE CASCADE,
	effective_from VARCHAR(10) NOT NULL,
	amount_minor BIGINT NOT NULL,
	PRIMARY KEY (charge_id, effective_from)
);
