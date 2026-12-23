-- no_match: a User took the line off a Due item (or undid the run that settled it): no automatic pass settles a Due item
-- with it again. Apart from hands_off, which is about its category and its Transfer.
ALTER TABLE transactions ADD COLUMN no_match BOOLEAN NOT NULL DEFAULT FALSE;
