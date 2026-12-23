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
- An Account has a colour (`#rrggbb`) and an icon (a lucide name from a fixed list), defaulted by type (migration
  016), so lines show where they come from.
- An Account changes owner only through `POST /accounts/{id}/move` (2026-11-20): a personal Account into a
  Household its User administers, or a joint one back to its administrator's own. Its lines follow it: into a
  Household they become Shared (every Member sees them), back out they become the actor's private lines and the
  other Members lose them; categories are matched to the new owner's by stable key, the others are
  uncategorised. Refused with 409 `account_move_blocked` whenever the move would silently change Member balances
  or break a link: lines already Shared on the personal Account, Personal charges, payers, Split overrides,
  lines matched to a Due item or Settlement, planned Recurring charges, a mapped bank connection, a
  Categorisation rule naming the Account, lines or investment Operations not recorded by the actor (moving out;
  an imported line counts unless the actor's own connection brought it), a registered investment Account (moving
  in; a joint Account never takes a registered subtype). The 409 carries a `reason`. Deleted lines never block:
  their Personal charge, payer and Split override are dropped. History of an Account shows a snapshot only to
  someone who could see an Account with that owner. Both the Account and every moved
  line get an audit row.
- Transactions:
  - Every line on a joint Account is Shared and visible to every Member. It may be marked as a **Personal
    charge** of one Member (they owe it back to the Shared side; settlement comes with Member balances, M4).
    The line's recorder may set it while the line has none; changing or clearing an existing one needs the
    Household admin role (403 otherwise). Omitted on update keeps it, `""` clears it, and it is validated only when it changes, so a
    charge of a Member who has since left stays.
  - On a personal Account a line is the User's own (private, even inside a Household) or Shared with a
    Household they belong to (visible to its Members). Lines outside any Household are private.
  - Any Member may edit a Shared line; only its owner (the User of the line, or of the personal Account it is
    on) may change `shared`, its Household or its Account. Omitted `shared`/`householdId` keep their values.
  - A Member who leaves loses every line of the Household; the Shared lines they recorded on their personal
    Account stay with the Household.
- Members join with consent: a Household admin invites by login (the answer never says whether the login
  exists), the invitee accepts or declines from their own list. An invitation is live while pending, younger
  than 7 days and its inviter is still a Household admin (re-checked at accept); only live ones are listed,
  accepted, declined or revoked (404 otherwise). Admins list and revoke their Household's live invitations.
  Inviting always answers 202 and runs the same lookups whatever the login, and stores a row with the typed
  login whether or not it exists, so the admins' list is no login oracle. A row for an unknown login has no invitee and can never be accepted. Once a User has declined this
  Household five times, further invitations are still answered 202 but stored with status `undelivered`: the
  Household's admins see them in the sent list (badge "Not delivered, declined 5 times", and may revoke them),
  the invitee never does. That badge tells admins the login exists and was refused; it is the owner's choice,
  admins being trusted members of a Household that already chose to invite them. A login that is
  already a Member stores nothing (admins see Members anyway). Each admin has 20 invitations per sliding hour
  (429 `rate_limited`, in memory, unknown logins counted; a failed attempt gives its slot back). Demoting or
  removing an admin revokes their pending invitations in the same transaction, so re-promoting them never
  revives one. Server registration invitations are a separate
  thing; a shareable Household link is left for later.
- A Transaction is non-zero and in its Account's currency; archived Accounts take no new line. A Transfer is two
  legs sharing `transfer_id`, each in its Account's currency; between currencies the exact rate is required, the
  incoming amount is `money.Convert`ed (half to even, refused if it rounds to zero) and the normalised rate is
  stored. Legs are not editable; deleting one deletes both and needs both visible to the actor.
- Deletes of Accounts and Transactions are soft. Every create, update and delete writes an audit row with
  versioned JSON snapshots (`"v": 1`, not the Go structs). Transaction history shows each snapshot only to an
  actor who would see a line with that owner and Household today, so a line moved between Households never
  leaks one Household's version to the other. Accounts have their own history route.
- Categories have a kind, expense or income; a subcategory always has its parent's kind (moving a category
  gives its subtree the new parent's kind, and so does changing a top-level category's kind). The seeded
  top-level Income category and its subtree are income (migration 004 back-fills that subtree recursively).
- Spending excludes income categories (outflows included), nets lines per expense category (refunds lower their
  category, floored at zero), counts uncategorised outflows gross (an uncategorised inflow may be income) and
  excludes Transfers.
- Deleting a category uncategorises its non-deleted lines, each with an audit row. Soft-deleted lines are
  skipped: the database clears their category (`ON DELETE SET NULL`) without an audit row, and their History
  keeps the category they had when deleted.
- Default categories are seeded in a new Household, and in the transaction that creates a User (personal),
  named in the creator's locale with a stable `key`. A seeded category follows the UI language: the API
  carries `key` and `nameCustom` (set when a User really renames it, never when an update sends back a seed's
  English or French default), and clients show their own translation of `key` while `nameCustom` is false, the
  stored name otherwise. Migration 009 back-fills `name_custom` for rows whose name is neither default.

## Consequences
List queries take their visibility predicate from the scope: `owner_user_id = actor OR (owner_user_id IS NULL
AND household_id IN scope)`, served by the indexes (owner_user_id, date, id) and (household_id, owner_user_id,
date, id).

## Addendum (2026-12-23)
See 0021: moving an Account takes its bank connection, Recurring charges and rules along.
