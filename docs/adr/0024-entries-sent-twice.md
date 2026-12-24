# 0024 — An entry sent twice is recorded once

**Status:** accepted (2026-12-23)

## Context
A phone records a coffee with no network and sends it later. When the connection drops before the answer, the app cannot know
whether the server recorded it. Sending again must not make two.

## Decision
- `POST /transactions` and `POST /transfers` take an optional `Idempotency-Key` header: a random id the client gives the entry when
  the User types it and keeps until an answer comes.
- The server keeps the key, per User, with a hash of the entry and the id of what it recorded, written in the same transaction. The
  same key again answers 201 with that line **as it is now**, and changes nothing.
- The same key with another content is 409 `key_reused`. An app that lets the User edit an entry it may have sent first sends it
  unchanged, then updates it.
- When the line was deleted since, or is no longer visible, it is 409 `already_recorded`: the app drops the entry, the line does not
  come back.
- A refused entry (4xx) does not use its key.
- Keys are never purged: a phone may stay in a drawer for months, and a row is about 200 bytes.
- The hash leaves empty fields out, so a field added to the API later does not change it.

## Alternatives
- Guessing duplicates by amount, day and description: two identical coffees in a day are common.
- Letting the client choose the Transaction's id: no extra table, but ids stop being the server's, and a deleted line is harder to tell.

## Consequences
Only new entries work offline. Changing or deleting a line needs the server.
