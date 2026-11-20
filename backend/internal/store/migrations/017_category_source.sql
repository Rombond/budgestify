-- Category source (ADR 0016): where a Transaction's category came from. NULL when it has no category.
-- 'user' (typed or accepted by a User), 'rule', 'learned', 'connector' or 'builtin'. Existing categorised
-- lines are backfilled as 'user': they are never replaced by an automatic source.
ALTER TABLE transactions ADD COLUMN category_source VARCHAR(16);
UPDATE transactions SET category_source = 'user' WHERE category_id IS NOT NULL;
