package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/Rombond/budgestify/backend/internal/merchant"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Categorisation runs (ADR 0016): every bulk change of categories is a run, recorded line by line so that the
// whole run can be undone. A run only fills empty categories, except the lines mode, which may replace an
// automatic source (ReplaceAutomatic) or, with the explicit ReplaceUser, a User's choice. Accepted suggestions
// are written as 'user'.

// RunMode is what a run categorises.
type RunMode string

const (
	// RunGroups: the uncategorised lines of the given Merchant groups, each with a category chosen by the User.
	RunGroups RunMode = "groups"
	// RunLines: the given lines, all with one category.
	RunLines RunMode = "lines"
	// RunSuggestions: every group whose best Category suggestion is confident enough (Transfer-like groups never).
	RunSuggestions RunMode = "suggestions"
	// RunShare: the given lines, shared with a Household or made private again, undone like any other run.
	RunShare RunMode = "share"
	// RunRules: the Categorisation rules, on every uncategorised line.
	RunRules RunMode = "rules"
)

const (
	// MaxRunGroups and MaxRunLines bound one request.
	MaxRunGroups = 100
	MaxRunLines  = 500
	// MaxRuns is how many runs ListRuns returns.
	MaxRuns = store.RunsKept
)

// RunGroupInput is one Merchant group of a RunGroups run: the lines with this Merchant key and sign, in the set
// of the category (a Household's, or the actor's personal one).
type RunGroupInput struct {
	MerchantKey string
	Sign        string // in | out
	CategoryID  string
	// CreateRule also creates the rule "this Merchant and sign go to this category" ("always") in the category's
	// set, unless that set already has that very rule or is full.
	CreateRule bool
}

// RunInput describes a run. HouseholdID, when set, confines the run to that Household's lines and categories (a
// personal category is then invalid); empty means every set the actor sees, each line only ever receiving a
// category of its own set.
type RunInput struct {
	HouseholdID    string
	Mode           RunMode
	Groups         []RunGroupInput // groups
	TransactionIDs []string        // lines, share
	CategoryID     string          // lines; share: the category to use there, "" for the same one when it has a twin
	ShareWith      string          // share: the Household, "" for private
	MinConfidence  int             // suggestions: 0-100
	// ReplaceAutomatic (lines only): may replace a category of an automatic source.
	ReplaceAutomatic bool
	// ReplaceUser (lines only): may also replace a category a User set. The explicit flag of a multi-select "set
	// category"; every other mode only fills empty categories (and groups of suggestions only fill).
	ReplaceUser bool
}

// RunKindMatchPast marks the run that matched past lines to the Due items of a charge just accepted from a
// suggestion: it changes no category, its undo only unmatches those Due items.
const RunKindMatchPast = "match_past"

// RunKindAuto marks the run of an automatic pass (Sort): undoing it also keeps automatic passes off its lines.
const RunKindAuto = "auto"

// runKindShare marks a RunShare run: the stored mode is lines (its column only takes the modes of migration 020).
const runKindShare = "share"

// RunResult counts what a run did. RunID is "" when it changed nothing (no run is recorded). Skipped counts lines
// it looked at and left alone (a User's category, another category set, a Transfer leg, not found). Truncated:
// the run stopped at its bound (100 full pages of 1000 lines, or the largest 200 suggestion groups) and more lines
// may be left: run again.
type RunResult struct {
	RunID                         string
	Categorised, Settled, Skipped int
	Truncated                     bool
	// RulesCreated: rules the groups asked for (CreateRule) that were created.
	RulesCreated int
	// RulesFailed: groups that asked for a rule whose rule could not be created (the lines were categorised).
	RulesFailed int
}

// Run is a recorded run.
type Run struct {
	ID, HouseholdID, Kind         string
	Mode                          RunMode
	CreatedAt                     time.Time
	UndoneAt                      *time.Time
	Categorised, Settled, Skipped int
}

// UndoResult counts the lines an undo put back, and those it kept because they changed since the run.
type UndoResult struct {
	Reverted, KeptChanged int
}

func runOf(r store.RunRow) Run {
	out := Run{ID: r.ID, HouseholdID: r.HouseholdID, Kind: r.Kind, Mode: RunMode(r.Mode), CreatedAt: time.Unix(r.CreatedAt, 0).UTC(),
		Categorised: r.Categorised, Settled: r.Settled, Skipped: r.Skipped}
	if r.Kind == runKindShare {
		out.Mode, out.Kind = RunShare, ""
	}
	if r.UndoneAt != 0 {
		t := time.Unix(r.UndoneAt, 0).UTC()
		out.UndoneAt = &t
	}
	return out
}

// runState is a run in progress: its recorded row (created with the first change) and its running totals.
type runState struct {
	actor, household string
	mode             RunMode
	kind             string
	replaceAuto      bool
	id               string
	res              RunResult
	fullPages        int // pages that were full: the bound of a run
	truncated        bool
	replaceUser      bool
	now              int64
}

// change writes a category on before (source src), records it in the run and, with chargeID, settles the Due
// item of that charge.
func (s *Service) change(ctx context.Context, sc scope, st *runState, before store.TransactionRow, categoryID, src, chargeID string) error {
	after := before
	after.CategoryID, after.CategorySource, after.UpdatedAt = categoryID, src, st.now
	if err := sc.l.UpdateTransaction(ctx, after); err != nil {
		return err
	}
	if err := s.audit(ctx, sc, "transaction", after.ID, "update", lineSnap(before), lineSnap(after)); err != nil {
		return err
	}
	if err := s.startRun(ctx, sc, st); err != nil {
		return err
	}
	line := store.RunLineRow{RunID: st.id, TransactionID: after.ID, BeforeCategoryID: before.CategoryID, BeforeSource: before.CategorySource,
		AfterCategoryID: categoryID, AfterSource: src, Stamp: st.now}
	st.res.Categorised++
	if chargeID != "" {
		d, err := s.settleDueOn(ctx, sc, after, chargeID)
		if err != nil {
			return err
		}
		if d != "" {
			line.SettledChargeID, line.SettledDate = chargeID, d
			st.res.Settled++
		}
	}
	return sc.l.InsertRunLine(ctx, line)
}

// startRun records the run row with its first change.
func (s *Service) startRun(ctx context.Context, sc scope, st *runState) error {
	if st.id != "" {
		return nil
	}
	id := newID()
	if err := sc.l.InsertRun(ctx, store.RunRow{ID: id, ActorID: st.actor, HouseholdID: st.household, Mode: string(st.mode), Kind: st.kind, CreatedAt: st.now}); err != nil {
		return err
	}
	if err := sc.l.PruneRuns(ctx, st.actor, st.now-store.RunsKeptSeconds); err != nil {
		return err
	}
	st.id = id
	return nil
}

// pages calls each on the lines of the filter q returns, newest first, one write transaction per page of
// applyPage lines. A run reads at most applyMaxPages full pages in all (a page with fewer lines ends its filter
// and costs nothing, so many small groups never exhaust it); beyond that st.truncated is set. A failed page leaves
// the pages before it.
func (s *Service) pages(ctx context.Context, st *runState, q func(scope) store.TransactionFilter,
	each func(scope, *ruleBook, store.TransactionRow) error) error {
	var after struct{ date, id string }
	for {
		if st.fullPages >= applyMaxPages {
			st.truncated = true
			return nil
		}
		more := false
		saved := *st
		err := s.write(ctx, st.actor, func(sc scope) error {
			*st = saved
			st.now = s.now().Unix()
			f := q(sc)
			f.Limit = applyPage
			f.AfterDate, f.AfterID = after.date, after.id
			rows, err := sc.l.Transactions(ctx, f)
			if err != nil {
				return err
			}
			book := newRuleBook(sc.l)
			for _, row := range rows {
				if err := each(sc, book, row); err != nil {
					return err
				}
			}
			if st.id != "" {
				if err := sc.l.SetRunCounts(ctx, st.id, st.res.Categorised, st.res.Settled, st.res.Skipped); err != nil {
					return err
				}
			}
			if more = len(rows) == applyPage; more {
				st.fullPages++
				after.date, after.id = rows[len(rows)-1].Date, rows[len(rows)-1].ID
			}
			return nil
		})
		if err != nil {
			*st = saved
			return err
		}
		if !more {
			return nil
		}
	}
}

// writable reports whether a run may write cat on t for actor: t is not a Transfer leg, is in cat's set (the same
// Household, or the actor's own personal line for a personal category), and has no category, or one that the
// run may replace: an automatic source with replaceAuto, a User's own with replaceUser too. A line already in
// cat is left alone, unless an automatic path put it there and replaceAuto: it becomes the User's choice.
func writable(t store.TransactionRow, cat store.CategoryRow, actor string, replaceAuto, replaceUser bool) bool {
	if t.TransferID != "" || t.DeletedAt != 0 || t.HouseholdID != cat.HouseholdID {
		return false
	}
	if cat.HouseholdID == "" && (t.OwnerUserID != actor || cat.OwnerUserID != actor) {
		return false
	}
	switch {
	case t.CategoryID == "":
		return true
	case t.CategoryID == cat.ID: // choosing the category an automatic path gave confirms it
		return replaceAuto && t.CategorySource != "" && t.CategorySource != store.SourceUser && t.CategorySource != store.SourceRule
	case t.CategorySource == "" || t.CategorySource == store.SourceUser:
		return replaceUser
	}
	return replaceAuto || replaceUser
}

// runPlan is a validated request: the categories it may write, by id.
type runPlan struct {
	cats      map[string]store.CategoryRow
	groups    []RunGroupInput
	truncated bool // the suggestions were cut at MaxSuggestionGroups
}

func (s *Service) planRun(ctx context.Context, actor string, in RunInput) (runPlan, error) {
	p := runPlan{cats: map[string]store.CategoryRow{}}
	if in.Mode != RunLines && (in.ReplaceAutomatic || in.ReplaceUser) {
		return p, invalid("replaceAutomatic, replaceUser: only for mode lines")
	}
	err := s.read(ctx, actor, func(sc scope) error {
		if in.HouseholdID != "" {
			if err := sc.member(in.HouseholdID); err != nil {
				return err
			}
		}
		category := func(id string) error {
			if _, ok := p.cats[id]; ok {
				return nil
			}
			c, err := sc.category(ctx, id)
			if err != nil {
				return err
			}
			if in.HouseholdID != "" && c.HouseholdID != in.HouseholdID {
				return invalid("categoryId: not a category of the run's household")
			}
			p.cats[id] = c
			return nil
		}
		switch in.Mode {
		case RunGroups:
			if len(in.Groups) == 0 || len(in.Groups) > MaxRunGroups {
				return invalid("groups: give 1 to %d groups", MaxRunGroups)
			}
			for _, g := range in.Groups {
				if g.MerchantKey == "" || len(g.MerchantKey) > 191 || (g.Sign != "in" && g.Sign != "out") {
					return invalid("groups: a group needs a merchantKey and a sign (in or out)")
				}
				if err := category(g.CategoryID); err != nil {
					return err
				}
			}
			p.groups = in.Groups
		case RunLines:
			if len(in.TransactionIDs) == 0 || len(in.TransactionIDs) > MaxRunLines {
				return invalid("transactionIds: give 1 to %d lines", MaxRunLines)
			}
			return category(in.CategoryID)
		case RunShare:
			if len(in.TransactionIDs) == 0 || len(in.TransactionIDs) > MaxRunLines {
				return invalid("transactionIds: give 1 to %d lines", MaxRunLines)
			}
			return sc.shareTarget(ctx, in.ShareWith, in.CategoryID)
		case RunSuggestions:
			if in.MinConfidence < 0 || in.MinConfidence > 100 {
				return invalid("minConfidence: between 0 and 100")
			}
			res, err := sc.suggestions(ctx, in.HouseholdID, false)
			if err != nil {
				return err
			}
			p.truncated = res.Truncated
			for _, g := range res.Groups {
				if g.Suggestion == nil || g.Ignored || g.PossibleTransfer || g.Suggestion.Confidence < in.MinConfidence {
					continue
				}
				if err := category(g.Suggestion.CategoryID); err != nil {
					continue // a category the actor can no longer use: leave the group
				}
				p.groups = append(p.groups, RunGroupInput{MerchantKey: g.MerchantKey, Sign: g.Sign, CategoryID: g.Suggestion.CategoryID})
			}
		case RunRules:
		default:
			return invalid("mode: groups, lines, share, suggestions or rules")
		}
		return nil
	})
	return p, err
}

// Run categorises lines the actor sees, in one recorded run that UndoRun can revert. The scans (rules,
// suggestions) are limited to 5 a User a minute and the interactive modes (groups, lines) to 120 (ErrRateLimited);
// each page of 1000 lines is its own write transaction, a failure keeps the pages done.
func (s *Service) Run(ctx context.Context, actor string, in RunInput) (RunResult, error) {
	plan, err := s.planRun(ctx, actor, in)
	if err != nil {
		return RunResult{}, err
	}
	limiter := s.applies
	if in.Mode == RunGroups || in.Mode == RunLines || in.Mode == RunShare {
		limiter = s.edits
	}
	release, ok := limiter.reserve(actor, s.now())
	if !ok {
		return RunResult{}, ErrRateLimited
	}
	st := &runState{actor: actor, household: in.HouseholdID, mode: in.Mode, replaceAuto: in.ReplaceAutomatic,
		replaceUser: in.ReplaceUser, truncated: plan.truncated}
	switch in.Mode {
	case RunRules:
		err = s.pages(ctx, st, func(sc scope) store.TransactionFilter {
			f := sc.filter()
			f.Uncategorised, f.HouseholdID = true, in.HouseholdID
			return f
		}, func(sc scope, book *ruleBook, row store.TransactionRow) error {
			rule, err := book.pick(ctx, row)
			if err != nil || rule == nil {
				return err
			}
			if rule.ShareHouseholdID != "" {
				ok, err := sc.shareable(ctx, row)
				if err != nil {
					return err
				}
				if !ok || row.OwnerUserID != actor || sc.member(rule.ShareHouseholdID) != nil {
					st.res.Skipped++
					return nil
				}
				return s.shareLine(ctx, sc, st, row, rule.ShareHouseholdID, rule.CategoryID, store.SourceRule)
			}
			return s.change(ctx, sc, st, row, rule.CategoryID, store.SourceRule, rule.ChargeID)
		})
	case RunShare:
		st.mode, st.kind = RunLines, runKindShare
		err = s.runShare(ctx, st, in)
	case RunLines:
		cat := plan.cats[in.CategoryID]
		err = s.runLines(ctx, st, cat, in.TransactionIDs)
	default:
		for _, g := range plan.groups {
			cat := plan.cats[g.CategoryID]
			err = s.pages(ctx, st, func(sc scope) store.TransactionFilter {
				f := sc.filter()
				f.Uncategorised, f.MerchantKey, f.Sign = true, g.MerchantKey, g.Sign
				f.HouseholdID, f.PersonalOnly = cat.HouseholdID, cat.HouseholdID == ""
				// a review group never holds the lines the Connector tags as a Transfer (listed apart): the run
				// takes exactly the lines the group counted
				f.Transfers = "none"
				return f
			}, func(sc scope, _ *ruleBook, row store.TransactionRow) error {
				if !writable(row, cat, actor, false, false) {
					st.res.Skipped++
					return nil
				}
				return s.change(ctx, sc, st, row, cat.ID, store.SourceUser, "")
			})
			if err != nil {
				break
			}
			if g.CreateRule {
				// the lines are committed and undoable: a rule that fails must not hide the run
				if made, rerr := s.alwaysRule(ctx, actor, cat, g); rerr != nil {
					st.res.RulesFailed++
				} else if made {
					st.res.RulesCreated++
				}
			}
		}
	}
	st.res.RunID, st.res.Truncated = st.id, st.truncated
	if err != nil && st.fullPages == 0 && st.id == "" {
		release() // nothing was done: the attempt does not count
	}
	return st.res, err
}

// runLines is the RunLines mode: the listed lines the actor sees, one write transaction in all (at most 500).
func (s *Service) runLines(ctx context.Context, st *runState, cat store.CategoryRow, ids []string) error {
	saved := *st
	err := s.write(ctx, st.actor, func(sc scope) error {
		*st = saved
		st.now = s.now().Unix()
		seen := map[string]bool{}
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			row, err := sc.line(ctx, id, false)
			switch {
			case errors.Is(err, ErrNotFound):
				st.res.Skipped++
				continue
			case err != nil:
				return err
			case st.household != "" && row.HouseholdID != st.household, !writable(row, cat, st.actor, st.replaceAuto, st.replaceUser):
				st.res.Skipped++
				continue
			}
			if err := s.change(ctx, sc, st, row, cat.ID, store.SourceUser, ""); err != nil {
				return err
			}
		}
		if st.id != "" {
			return sc.l.SetRunCounts(ctx, st.id, st.res.Categorised, st.res.Settled, st.res.Skipped)
		}
		return nil
	})
	if err != nil {
		*st = saved
	}
	return err
}

// ApplyRules runs the Categorisation rules on every uncategorised line the actor sees (a RunRules run: the
// result carries the run's id when it changed something). A line takes the first matching rule of its owner;
// lines with a category are never touched, so applying twice changes nothing more.
func (s *Service) ApplyRules(ctx context.Context, actor string) (ApplyResult, error) {
	return s.Run(ctx, actor, RunInput{Mode: RunRules})
}

// ListRuns lists the actor's recorded runs, newest first (the last 50, none older than 90 days).
func (s *Service) ListRuns(ctx context.Context, actor string) ([]Run, error) {
	out := []Run{}
	err := s.read(ctx, actor, func(sc scope) error {
		rows, err := sc.l.RunsOf(ctx, actor, s.now().Unix()-store.RunsKeptSeconds, MaxRuns)
		for _, r := range rows {
			out = append(out, runOf(r))
		}
		return err
	})
	return out, err
}

// UndoRun puts back the lines of one of the actor's runs. A line is reverted only while it is as the run left it
// (same stamp, category and source) and still visible to the actor; any other counts as KeptChanged and stays.
// A Due item the run settled for a reverted line is unmatched. Each revert is audited. ErrNotFound for a run that
// is not the actor's, ErrConflict for one already undone.
func (s *Service) UndoRun(ctx context.Context, actor, id string) (UndoResult, error) {
	var res UndoResult
	after := ""
	for {
		last := false
		saved := res
		err := s.write(ctx, actor, func(sc scope) error {
			res = saved
			run, err := sc.l.Run(ctx, id)
			switch {
			case err != nil:
				return notFound(err)
			case run.ActorID != actor:
				return ErrNotFound
			case run.UndoneAt != 0:
				return conflict("the run is already undone")
			}
			lines, err := sc.l.RunLines(ctx, id, after, applyPage)
			if err != nil {
				return err
			}
			now := s.now().Unix()
			for _, l := range lines {
				ok, err := s.revert(ctx, sc, l, now)
				if err != nil {
					return err
				}
				if ok && run.Kind == RunKindAuto {
					if err := sc.l.SetHandsOff(ctx, l.TransactionID, true); err != nil {
						return err
					}
				}
				if ok {
					res.Reverted++
				} else {
					res.KeptChanged++
				}
			}
			if last = len(lines) < applyPage; last {
				return sc.l.MarkRunUndone(ctx, id, now)
			}
			after = lines[len(lines)-1].TransactionID
			return nil
		})
		if err != nil {
			return res, err
		}
		if last {
			return res, nil
		}
	}
}

func (s *Service) revert(ctx context.Context, sc scope, l store.RunLineRow, now int64) (bool, error) {
	t, err := sc.l.Transaction(ctx, l.TransactionID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if t.DeletedAt != 0 || !sc.seesLine(t.OwnerUserID, t.HouseholdID) || t.TransferID != "" || t.UpdatedAt != l.Stamp ||
		t.CategoryID != l.AfterCategoryID || t.CategorySource != l.AfterSource {
		return false, nil
	}
	if l.BeforeCategoryID != "" {
		if _, err := sc.l.Category(ctx, l.BeforeCategoryID); errors.Is(err, store.ErrNotFound) {
			return false, nil
		} else if err != nil {
			return false, err
		}
	}
	// a run that left the category as it was (matching past lines) has nothing to put back on the line itself
	if l.BeforeCategoryID != l.AfterCategoryID || l.BeforeSource != l.AfterSource || l.BeforeSharing != "" {
		back := t
		if l.BeforeSharing != "" {
			back = unshare(t, l.BeforeSharing, sc.actor)
			if back.OwnerUserID == "" && sc.member(back.HouseholdID) != nil {
				return false, nil // it was Shared with a Household the actor has left since
			}
			if err := s.dropStaleSharing(ctx, sc, t, back); err != nil {
				return false, err
			}
		}
		back.CategoryID, back.CategorySource, back.UpdatedAt = l.BeforeCategoryID, l.BeforeSource, now
		if err := sc.l.UpdateTransaction(ctx, back); err != nil {
			return false, err
		}
		if err := s.audit(ctx, sc, "transaction", t.ID, "update", lineSnap(t), lineSnap(back)); err != nil {
			return false, err
		}
	}
	if l.SettledChargeID != "" {
		d, err := sc.l.DueItem(ctx, l.SettledChargeID, l.SettledDate)
		switch {
		case errors.Is(err, store.ErrNotFound):
		case err != nil:
			return false, err
		case d.TransactionID == t.ID && !d.Skipped:
			c, err := sc.l.RecurringCharge(ctx, l.SettledChargeID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return false, err
			}
			if err == nil {
				if err := s.dropDue(ctx, sc, c, d); err != nil {
					return false, err
				}
				if err := sc.l.SetNoMatch(ctx, t.ID); err != nil { // or the next automatic pass matches it again
					return false, err
				}
			}
		}
	}
	return true, nil
}

// alwaysRule creates the rule behind "always" for a group: its Merchant and sign into cat, in cat's set. It does
// nothing (false) when the set already has a rule with exactly these conditions (whatever its category: the
// older one wins anyway) or is full.
func (s *Service) alwaysRule(ctx context.Context, actor string, cat store.CategoryRow, g RunGroupInput) (bool, error) {
	made := false
	err := s.write(ctx, actor, func(sc scope) error {
		owner := ""
		if cat.HouseholdID == "" {
			owner = actor
		}
		existing, err := sc.l.RulesOf(ctx, owner, cat.HouseholdID)
		if err != nil {
			return err
		}
		if hasMerchantRule(existing, merchant.Key(g.MerchantKey), g.Sign) {
			return nil
		}
		if len(existing) >= MaxRules {
			return nil
		}
		_, err = s.insertRule(ctx, sc, actor, RuleInput{HouseholdID: cat.HouseholdID, Name: merchant.Label(g.MerchantKey),
			MerchantKey: g.MerchantKey, Sign: Sign(g.Sign), CategoryID: cat.ID})
		made = err == nil
		return err
	})
	return made, err
}
