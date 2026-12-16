-- Sharing lines in bulk and by rule (ADR 0011 and 0016 amendments, #94). before_sharing is how a run found a line it
-- shared or made private ("private" or "shared", then ":" and the Household), NULL for a run that only categorised.
ALTER TABLE categorisation_run_lines ADD COLUMN before_sharing VARCHAR(200);
-- A personal rule may also share its User's lines with this Household, in a category of that Household.
ALTER TABLE categorisation_rules ADD COLUMN share_household_id VARCHAR(191) REFERENCES households (id) ON DELETE CASCADE;
