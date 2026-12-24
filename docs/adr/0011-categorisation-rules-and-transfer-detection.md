# 0011 — Categorisation rules and Transfer detection

**Status:** accepted (2026-11-19)

## Context
Imported and typed Transactions arrive uncategorised. We want rules that categorise them, that may also settle a
Due item (ADR 0005), without ever overriding a User, and without leaking one User's lines or categories to
another (ADR 0004). A bank import also reports both legs of a move between two of a User's Accounts as two
unrelated lines, which then count as income and spending.

## Decision
- **Ownership.** A rule is owned like a Category: by a Household (any Member manages it, as Shared Recurring
  charges) or by one User. Its category (and its charge, when set) must belong to the same owner: a Household rule
  never points at a personal category.
- **Where a rule applies.** A Household rule applies to the lines of that Household (Shared ones, and Members' own
  lines recorded in it); a personal rule to its User's lines outside any Household. A line therefore only ever
  receives a category of its own Household or personal set, which is what `row` already enforces.
- **Conditions** are plain data, never a pattern: case-insensitive *contains* and *starts with*, an Account, a
  sign (in / out) and a bound on the absolute amount in one currency (a line in another currency never matches an
  amount bound). At least one condition is required, so no rule matches everything. No user regular expression: it
  is a denial-of-service and portability risk for little gain. `internal/matching` stays pure (`Rule.Matches`,
  `Apply`).
- **Priority.** An integer position per owner (new rules go after the highest); the first matching rule wins. Reordering sends the whole list.
- **Account and charge conditions.** A Household rule may only name that Household's joint Accounts and Shared charges, a personal rule only the User's own personal Accounts: a rule never reveals or targets another Member's private data.
- **When.** On `Record` and on connector `Import` of a *new* line, in the line's own transaction, and on demand
  (`POST /categorisation-rules/apply`, every uncategorised line the actor sees, paged). A rule only fills an
  empty category: a category a User set, on creation or later, is never overwritten, and an update from the
  provider keeps it. Transfer legs are never categorised. Rule changes do not rewrite past lines; applying is
  explicit.
- **Due items.** A rule naming a Recurring charge, after categorising, matches the line to the charge's nearest
  open Due item within the charge's grace window, if the line is `matchable` to it (owner, sign, currency). Nothing
  happens, silently, otherwise. The History actor is the User, or `system:connector` for an import.
- **Rules are config, not financial rows**: hard-deleted, no audit trail of their own. The effects (category,
  match) are in the lines' and charges' History. Deleting a category deletes its rules (`ON DELETE CASCADE`), other Members'
  personal ones that share into it included: `GET /categories/{id}/usage` counts only the rules the actor sees (#195).
- **Deduplication** of imports already exists (ADR 0008: the provider id is unique, adoption of unlinked lines);
  nothing was added.
- **Transfer detection** runs on new imported lines only. Both lines must be on Accounts the connection's User
  manages (their own, or joint Accounts of Households they administer), in the same currency, with opposite
  amounts, at most 2 days apart (`AdoptWindowDays`), no Transfer leg, settling no Due item, no Personal charge, and owned by the User or Shared on a joint Account (never a Shared line on a personal Account). The match must be
  unique in both directions, each window centred on its own line's date (the new line has one candidate, and that candidate has only the new line): twins
  make it ambiguous and nothing is linked. Both lines get the same `transfer_id` and a History entry; the new
  both legs' categories are cleared (audited). A later provider removal of a leg, a change of its amount, or a move of its date outside the detection window of the other leg unlinks the Transfer first (the other leg stays an ordinary line); a re-linked bank adopts Transfer legs like any unlinked line. Another User's lines are never candidates. Different currencies are not
  detected (a rate would be a guess).
- **Unlinking restores.** On unlink (manual or provider-triggered) a leg still uncategorised gets back the category
  that linking cleared, read from the audit trail (the link entry's `before` snapshot), if that category still
  exists. Legs of a manually recorded Transfer never had one.
- **Applying is bounded.** `POST /categorisation-rules/apply` commits one write transaction per page of 1000 lines
  (a failure keeps the pages done) and is limited to 5 calls per User per minute (429 `rate_limited`).
- **Escape hatch.** A wrong guess is undone with `DELETE /transactions/{id}/transfer-link`, which keeps both lines
  (the only other way, deleting the Transfer, deletes both).

## Consequences
- A personal Account's imported lines are outside any Household, so only personal rules apply to them; Household
  rules fire on joint Accounts and on lines recorded in a Household.
- `ImportResult` and the sync response gain `categorised`, `settled` and `transfers`.

## Amendment (2026-11-20, ADR 0016)
- A Transaction now records its Category source; a rule writes source `rule`, and no automatic path replaces `user`.
- Rules gain a Merchant condition and bulk applications become undoable Categorisation runs, later slices of ADR 0016.

## Amendment (2026-12-16, #74): linking by hand
- `PUT /transactions/{id}/transfer-link` links what detection cannot or must not guess: dates further apart, twins, two
  currencies (the rate is the one the two real amounts imply), typed lines. Same cleared categories, History and
  unlinking as detection. Same exclusions: a Personal charge, a Shared expense on a personal Account, a line settling
  something. Two different amounts in one currency are refused: a fee is a line of its own.
- Without another line, the other leg is on an Account not followed here: a Transfer of one leg, neither income nor
  spending.
- A provider update that keeps the amount and the date never breaks a link made by hand; a one-legged one only
  follows its amount.


## Amendment (2026-12-16, #94): a personal rule may share
A personal rule may also share its User's line with a Household they belong to (`share_household_id`, migration 041). Its
category is then one of that Household, the exception to "same owner", and it names no charge. Only its User's own private
lines on their personal Accounts are shared. Membership is checked each time: the rule does nothing once they left. Sharing
shows a line to others, so past lines are only shared when the rules are applied by hand, in an undoable run.

## Addendum (2026-12-23)
See 0021: Transfers are also recognised by the account number in the description, and on past lines.
