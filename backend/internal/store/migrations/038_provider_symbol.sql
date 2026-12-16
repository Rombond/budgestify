-- The symbol of the listing whose Prices a Security has, at the Price provider ("AMZN.TO"); '' while unknown (ADR 0019
-- addendum, #92). When it changes the stored history is dropped: two listings never join, in one currency either.
ALTER TABLE securities ADD COLUMN provider_symbol VARCHAR(64) NOT NULL DEFAULT '';
