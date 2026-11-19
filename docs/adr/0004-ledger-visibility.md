# 0004 — Ledger visibility and ownership

**Status:** accepted (2026-11-18), revised the same day after review (owner decisions on joint Accounts and
Household invitations)

## Context
Issue #4 adds Households, Accounts, Categories, Transactions and Transfers. Several Users share a Household, but
each keeps private finances.

## Decision
- `internal/ledger` is the only place that decides visibility and permissions. Each operation builds one scope
  (the actor and the Households they are a Member of, with their role); every row check and every list
  predicate comes from it. The HTTP layer maps inputs and errors.
- Errors: an id the actor cannot see, in a path or a body, is `not_found` (existence is not revealed); a visible
  row in the wrong relation (a category of another Household, a joint line claiming another Household) is
  `bad_request`; a visible row the actor may not change is `forbidden`.
- Accounts: a personal Account is its User's only; a joint Account belongs to a Household and is visible to
  every Member. Creating, editing and deleting a joint Account, inviting Members, changing roles and renaming
  the Household need the Household admin role. A Household always keeps an admin.
- Transactions:
  - Every line on a joint Account is Shared and visible to every Member. It may be marked as a **Personal
    charge** of one Member (they owe it back to the Shared side; settlement comes with Member balances, M4).
  - On a personal Account a line is the User's own (private, even inside a Household) or Shared with a
    Household they belong to (visible to its Members). Lines outside any Household are private.
  - Any Member may edit a Shared line; only its owner (the User of the line, or of the personal Account it is
    on) may change `shared`, its Household or its Account. Omitted `shared`/`householdId` keep their values.
  - A Member who leaves loses every line of the Household; the Shared lines they recorded on their personal
    Account stay with the Household.
- Members join with consent: a Household admin invites by login (the answer never says whether the login
  exists), the invitee accepts or declines from their own list. Server registration invitations are a separate
  thing; a shareable Household link is left for later.
- A Transaction is non-zero and in its Account's currency; archived Accounts take no new line. A Transfer is two
  legs sharing `transfer_id`, each in its Account's currency; between currencies the exact rate is required, the
  incoming amount is `money.Convert`ed (half to even, refused if it rounds to zero) and the normalised rate is
  stored. Legs are not editable; deleting one deletes both and needs both visible to the actor.
- Deletes of Accounts and Transactions are soft. Every create, update and delete writes an audit row with
  versioned JSON snapshots (`"v": 1`, not the Go structs). Transaction history shows each snapshot only to an
  actor who would see a line with that owner and Household today, so a line moved between Households never
  leaks one Household's version to the other. Accounts have their own history route.
- Spending nets lines per category (refunds lower their category; a category with a positive net counts zero)
  and excludes Transfers.
- Default categories are seeded in a new Household, and in the transaction that creates a User (personal),
  named in the creator's locale with a stable `key`.

## Consequences
List queries take their visibility predicate from the scope: `owner_user_id = actor OR (owner_user_id IS NULL
AND household_id IN scope)`, served by the indexes (owner_user_id, date, id) and (household_id, owner_user_id,
date, id).
