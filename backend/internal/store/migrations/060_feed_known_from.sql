-- The first day from which every movement of an investment Account fed by a Connector is known (ADR 0027): its past Positions
-- can be worked out back to that day. Empty: none was reported.
ALTER TABLE investment_feeds ADD COLUMN known_from VARCHAR(10) NOT NULL DEFAULT '';
