-- In a trip, the first day an invited User shares the lines, as a Guest's (ADR 0013 addendum, #149); NULL for none.
ALTER TABLE household_invitations ADD COLUMN joins_from VARCHAR(10);
