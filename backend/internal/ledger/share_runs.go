package ledger

import (
	"context"
	"errors"
	"strings"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// shareTarget resolves where a RunShare puts its lines: the Household (a Member's) and the category to use there, or the
// actor's personal side when HouseholdID is "".
func (sc scope) shareTarget(ctx context.Context, householdID, categoryID string) error {
	if householdID != "" {
		if err := sc.member(householdID); err != nil {
			return err
		}
	}
	if categoryID == "" {
		return nil
	}
	c, err := sc.category(ctx, categoryID)
	if err != nil {
		return err
	}
	if c.HouseholdID != householdID {
		return invalid("categoryId: not a category of where the lines go")
	}
	return nil
}

// shareable: only the owner of a line on their own personal Account shares it or takes it back (ADR 0004), never one
// that is a Transfer leg or settles something.
func (sc scope) shareable(ctx context.Context, t store.TransactionRow) (bool, error) {
	if t.TransferID != "" || t.DeletedAt != 0 {
		return false, nil
	}
	acc, err := sc.l.Account(ctx, t.AccountID)
	if err != nil || acc.OwnerUserID != sc.actor {
		return false, notFound(err)
	}
	busy, err := sc.l.SettlesSomething(ctx, t.ID)
	return !busy, err
}

func sharingOfLine(t store.TransactionRow) string {
	if t.OwnerUserID == "" {
		return "shared:" + t.HouseholdID
	}
	return "private:" + t.HouseholdID
}

// twinCategory is the category of target ("" for the actor's personal set) with the same seed as id: "Groceries" stays
// groceries on the other side. "" when there is none.
func (sc scope) twinCategory(ctx context.Context, id, target string) (string, error) {
	if id == "" {
		return "", nil
	}
	c, err := sc.l.Category(ctx, id)
	if err != nil || c.SeedKey == "" {
		return "", notFound(err)
	}
	rows, err := sc.l.Categories(ctx, target, sc.actor)
	for _, r := range rows {
		if r.SeedKey == c.SeedKey {
			return r.ID, err
		}
	}
	return "", err
}

// shareLine shares t with a Household, or makes it private again (householdID ""), in categoryID there; "" keeps the
// category's twin. It is recorded in the run so that UndoRun can put it back.
func (s *Service) shareLine(ctx context.Context, sc scope, st *runState, t store.TransactionRow, householdID, categoryID, source string) error {
	after := t
	after.HouseholdID, after.OwnerUserID = householdID, sc.actor
	if householdID != "" {
		after.OwnerUserID = ""
	}
	if after.HouseholdID == t.HouseholdID && after.OwnerUserID == t.OwnerUserID {
		st.res.Skipped++ // already there
		return nil
	}
	if categoryID == "" {
		twin, err := sc.twinCategory(ctx, t.CategoryID, householdID)
		if err != nil {
			return err
		}
		categoryID = twin
		if source = t.CategorySource; twin == "" {
			source = ""
		}
	}
	after.CategoryID, after.CategorySource, after.UpdatedAt = categoryID, source, st.now
	if err := s.dropStaleSharing(ctx, sc, t, after); err != nil {
		return err
	}
	if err := sc.l.UpdateTransaction(ctx, after); err != nil {
		return err
	}
	if err := s.audit(ctx, sc, "transaction", t.ID, "update", lineSnap(t), lineSnap(after)); err != nil {
		return err
	}
	if err := s.startRun(ctx, sc, st); err != nil {
		return err
	}
	st.res.Categorised++
	return sc.l.InsertRunLine(ctx, store.RunLineRow{RunID: st.id, TransactionID: t.ID, BeforeCategoryID: t.CategoryID, BeforeSource: t.CategorySource,
		AfterCategoryID: after.CategoryID, AfterSource: after.CategorySource, Stamp: st.now, BeforeSharing: sharingOfLine(t)})
}

// runShare is the RunShare mode, one write transaction in all.
func (s *Service) runShare(ctx context.Context, st *runState, in RunInput) error {
	saved := *st
	err := s.write(ctx, st.actor, func(sc scope) error {
		*st = saved
		st.now = s.now().Unix()
		if err := sc.shareTarget(ctx, in.ShareWith, in.CategoryID); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, id := range in.TransactionIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			row, err := sc.line(ctx, id, false)
			ok := false
			if err == nil {
				ok, err = sc.shareable(ctx, row)
			}
			if err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
			if !ok {
				st.res.Skipped++
				continue
			}
			if err := s.shareLine(ctx, sc, st, row, in.ShareWith, in.CategoryID, store.SourceUser); err != nil {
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

// applyRule writes what a rule decides on a new line of user: its category and, for a rule that shares, its Household.
// A sharing rule does nothing once its User left that Household, nor on a line that is not their own private one.
func applyRule(roles map[string]Role, user string, row *store.TransactionRow, rule *store.RuleRow) {
	if h := rule.ShareHouseholdID; h != "" {
		if _, member := roles[h]; !member || row.OwnerUserID != user {
			return
		}
		row.HouseholdID, row.OwnerUserID = h, ""
	}
	row.CategoryID, row.CategorySource = rule.CategoryID, store.SourceRule
}

// unshare is the line as it was before a run shared it or made it private.
func unshare(t store.TransactionRow, before, actor string) store.TransactionRow {
	how, household, _ := strings.Cut(before, ":")
	t.HouseholdID, t.OwnerUserID = household, actor
	if how == "shared" {
		t.OwnerUserID = ""
	}
	return t
}
