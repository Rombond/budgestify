# 0016 — Category suggestions, Merchants and Categorisation runs

**Status:** accepted (2026-11-20)

## Context
Rules (ADR 0011) only cover what a User wrote by hand. Most imported lines stay uncategorised. We want the app to
propose categories from past Transactions, the Connector's data and built-in knowledge, without ever overriding a
User, without leaking one User's lines to another (ADR 0004), and with every bulk change undoable.

## Decision
- **Category source.** Each Transaction with a category records where it came from: `user`, `rule`, `learned`,
  `connector` or `builtin` (empty when it has no category). Automatic paths never replace `user`. Existing
  categorised lines are backfilled as `user` (owner decision d).
- **Suggestions first.** Nothing is applied automatically at first; a Category suggestion is proposed and a User
  accepts it (owner decision a). An auto-apply setting (confidence of 90 and above) may come later. Accepting a
  suggestion in the review screen records source `user` (owner decision b).
- **Merchant.** A pure normaliser derives a Merchant key from the description (upper-case, accents folded,
  processor prefixes, bank verbs, reference numbers, trailing place names dropped), stored on the Transaction and
  versioned so a change of the normaliser re-keys past lines in the background. Rules may later match a Merchant.
- **Learning is scoped.** Suggestions learn only from lines the actor can see, per category set (ADR 0004)
  (owner decision c): a Household's categories from its lines, a User's own from their personal lines.
- **Categorisation runs.** Every bulk path becomes a run with before/after per line, undoable; an undo reverts only
  lines not edited since.
  A run is kept per User (the last 50, none older than 90 days); an undo needs the run's own User, and a line is
  reverted only while it still has the stamp, category and source the run left (otherwise it is kept as is).
  Due items a run settled are unmatched with the lines it reverts. A run never reaches a line outside the category's
  set (a Household run cannot write a personal category) nor another Member's private line.
  Every mode only fills empty categories, except the multi-select "set category" (mode `lines`), which may replace
  an automatic source and, behind an explicit flag the User ticks after being told how many chosen lines already
  have a category they set, one of their own (owner decision, 2026-11-20); that replacement is undoable too. A
  run reads at most 100 full pages of 1000 lines and says when it stopped (`truncated`). Learning is kept per
  sign: a Merchant seen as income never teaches the category of its purchases.
- **Connector data.** The bank connector's merchant and category details are stored (amends ADR 0008); a full
  re-sync of existing connections is allowed once that lands (owner decision e). A re-sync is a replay of past
  history that only adds Connector details to lines already imported: it never rewrites a line a User may have
  edited, never deletes, never imports a line it does not know (new lines are the ordinary sync's), and its
  failures do not mark the connection. The taxonomy version Plaid reports is stored with the details; both v1 and
  v2 category keys are understood.

- **Merchant rules** (2026-11-20). A rule may name a Merchant, matched exactly on the stored key (normalised when
  saved, re-keyed with the lines). A rule only reaches the lines of its own set. "Always" in a groups run creates
  that rule. A preview tells what conditions match before saving; a Merchant with at least 5 categorised lines, 90%
  in one category and no rule is offered as a suggested rule (never created on its own).

- **Auto-apply** (2026-11-20). A setting per owner, off by default: the User's for their personal lines, a
  Household's for its lines. As with rules (ADR 0011), any Member may change a Household's setting; it then applies
  to every Member's imports into the Household's joint Accounts, and the User who last changed it is recorded
  (`updated_by`). Only a connector import of a new line, after the rules, with a suggestion of 90 or more that is
  no possible Transfer; the source is learned, connector or builtin, so a User's category is never touched.
- **Learning in a Household.** A Household's category set learns (suggestions, suggested rules, auto-apply) from
  its Shared lines only: a Member's own line recorded in the Household belongs to them alone (ADR 0004) and is no
  evidence for the others.
- **Recurring charge suggestions** (2026-11-20). Detected from the lines the User may see, never from lines that
  settle a Due item, Transfer legs, or lines on an Account the User cannot see; Shared, private and personal lines
  are separate groups (the suggestion's scope). A group needs 3 dates (2 for yearly) with 75% of the gaps fitting
  one period (weekly, every two weeks, monthly, quarterly 86-95 days, yearly) and 75% of the amounts within 20% of
  the median; a series idle for two periods has ended. Semi-monthly series (the 1st and the 15th) are not
  detected: a schedule rule has one anchor. The suggested rule is anchored on the first line, on the usual day of
  the month, so that past lines fit its Due items; without matching the past it starts at the next due date. Grace
  is the worst deviation, at least 3 days and under half a period. Accepting writes the charge, its optional rule
  and an `accepted` mark in one transaction (a charge that is a Member's alone inside a Household has no rule set:
  refused before anything is written); the suggestion stays hidden while that charge lives. Matching the past
  lines is an undoable run of its own (mode groups, kind `match_past`) that changes no category: its undo only
  unmatches. Dismissing is per User, per scope, Merchant, sign and Account; marks follow the Merchant when it is
  re-keyed.

- **Agreement boost** (2026-11-24). Alpha testers saw every suggestion at about 60%: a built-in Merchant is a flat
  60 and a Connector category is at most 70, and without learned history nothing else exists. Candidates for the
  same category are now merged: when at least two independent signals back it (Merchant history, exact or prefix;
  the Connector, its category or its history; built-in knowledge) the confidence is the strongest of them plus 15.
  A suggestion is capped at 89 unless it is learned history of at least 75% itself, so only real history reaches
  Auto-apply (90 or more): a built-in or Connector suggestion, or weak history that other evidence confirms, stays
  at 89 at most, while a learned 80 that a built-in Merchant confirms becomes 95 (never above 99). The history of a
  Connector category is the same signal as Merchant history (same past lines), so they never add up. Best is the
  proposable candidate with the highest confidence after merging, the alternatives follow by confidence, a tie
  keeping the tier order. The review screen no longer gates anything on a threshold: the User selects Merchants and
  accepts at any confidence, and a "select all from X%" helper only ticks rows.

- **Recurring Merchants only** (2026-11-24, #61). Alpha testers found the review full of one-off lines. The review
  lists a Merchant (per category set and sign) only when it has at least 2 uncategorised lines: a one-off line is
  categorised from the line itself (the Transactions list, its multi-select, or a rule). Possible Transfer groups
  are always listed (to link or dismiss). The count to review (list and badge) is the lines of the listed
  recurring groups; a suggestions run only reaches those groups, groups and lines runs any line.

## Consequences
- Delivered in slices: category source, Merchant normalisation, connector details, suggestion engine, runs, review
  screen, Merchant rules, auto-apply setting, Recurring charge suggestions.
- Past Transactions are the learning material; History remains the audit trail.


## Amendment (2026-12-16, #94): runs that share
Mode `share` shares up to 500 ticked lines with a Household, or makes them private again. Only their owner's lines on a
personal Account that settle nothing; the others are skipped. Without a category each keeps its own when the other set has
the same default one. The run keeps how it found each line (`before_sharing`), so undoing it takes the sharing back, with
any Split override set since.

## Addendum (2026-12-22): ignoring a Merchant in the review
Some lines need no category, and nothing took them off the list. A User ignores a Merchant (per category set and sign,
`review_ignored`, migration 048), for its lines and those to come: no line changes, they stay uncategorised in reports,
but leave the count, the badge and a suggestions run. It is per User, like a dismissed charge suggestion, works for the
possible Transfers too, and the review screen lists what is ignored to bring it back.

## Addendum (2026-12-23)
See 0021: Auto-apply defaults to `all` and also sorts past lines.
