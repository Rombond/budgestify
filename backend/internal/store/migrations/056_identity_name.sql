-- What the provider calls an identity (username, else email or name), so that its User can tell it from another one.
-- Empty until the identity logs in again.
ALTER TABLE identities ADD COLUMN name VARCHAR(191) NOT NULL DEFAULT '';
