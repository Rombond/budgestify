-- A cancelled Settlement keeps no Transaction link (#150): its lines count again as income or spending, and they
-- can be linked to the Settlement recorded instead, or as a Transfer. Their History keeps the old links.
UPDATE settlements SET transaction_id = NULL, paid_transaction_id = NULL WHERE status = 'cancelled';