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

## Consequences
- Delivered in slices: category source, Merchant normalisation, connector details, suggestion engine, runs, review
  screen, Merchant rules, auto-apply setting, Recurring charge suggestions.
- Past Transactions are the learning material; History remains the audit trail.
