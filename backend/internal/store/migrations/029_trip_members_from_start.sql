-- People of a trip count from its beginning (ADR 0013 addendum, #73): expenses are often entered, or friends added,
-- afterwards. Only trips nobody has left and without any Settlement are changed, so no settled balance moves.
UPDATE member_periods SET joined_at = 0
WHERE household_id IN (SELECT id FROM households WHERE kind = 'trip')
	AND household_id NOT IN (SELECT household_id FROM settlements)
	AND household_id NOT IN (SELECT household_id FROM member_periods WHERE left_at IS NOT NULL);
