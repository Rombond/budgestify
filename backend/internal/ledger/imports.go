package ledger

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// ConnectorActor is the History actor of changes made by a Connector (ADR 0008).
const ConnectorActor = "system:connector"

// AdoptWindowDays is how far apart (in days) a line from a re-linked bank and an unlinked line may be dated and
// still be the same movement.
const AdoptWindowDays = 2

// Reasons a line is skipped.
const (
	SkipCurrency    = "currency_mismatch"
	SkipDeleted     = "deleted_by_user"
	SkipZero        = "zero_amount"
	SkipBadDate     = "bad_date"
	SkipNotATarget  = "unmapped_account"
	SkipAdoptedGone = "adopted_deleted"
	// SkipForeign: a known line now on an Account that is not one of the connection's targets (remapped).
	SkipForeign = "foreign_account"
)

// ImportedLine is a Transaction as a Connector reports it, already in the ledger's sign (negative = outflow).
// ExternalID is the provider's id, prefixed by the provider ("plaid:…"): importing it again updates it.
type ImportedLine struct {
	ExternalID  string
	AccountID   string
	Amount      money.Amount
	Date        Date
	Description string
}

// ImportBatch is one sync's changes for one connection.
//   - Owner is the connection's User: every Target must be an Account they may still manage, neither deleted
//     nor archived, checked in the import's transaction (TargetsError otherwise, nothing written).
//   - Lines on another Account than a Target are skipped; so are updates and removals of known lines that sit on
//     an Account that is no longer a Target.
//   - PreSkipped are lines the caller already left out (by reason), added to the result.
//   - Commit runs in the same transaction after the lines (the connection's new cursor): all or nothing.
type ImportBatch struct {
	Owner, ConnectionID string
	Targets             []string
	Lines               []ImportedLine
	Removed             []string
	PreSkipped          map[string]int
	Commit              func(store.Ledger, ImportResult) error
}

// ImportResult counts what an import changed. Adopted: lines of an unlinked bank (or typed by hand) recognised
// as an incoming line and linked to it instead of imported again. Skipped counts by reason.
type ImportResult struct {
	Added, Updated, Removed, Adopted int
	Skipped                          map[string]int
}

// SkippedTotal is the number of skipped lines, and the most common reason ("" when none; ties by name).
func (r ImportResult) SkippedTotal() (int, string) {
	n, best, reason := 0, 0, ""
	for k, v := range r.Skipped {
		n += v
		if v > best || (v == best && k < reason) {
			best, reason = v, k
		}
	}
	return n, reason
}

// TargetsError lists the target Accounts the connection's User may no longer write to (left the Household,
// lost the admin role, Account deleted or archived). It is an ErrConflict.
type TargetsError struct{ AccountIDs []string }

func (e *TargetsError) Error() string {
	return fmt.Sprintf("conflict: %d target account(s) no longer writable", len(e.AccountIDs))
}

// Is makes TargetsError an ErrConflict.
func (e *TargetsError) Is(target error) bool { return target == ErrConflict }

// Import applies a connection's changes in one write transaction, as ConnectorActor.
//
// A line whose ExternalID is known gets its amount, date and description updated (its category, note, tags and
// Household stay the User's); a line a User deleted is never revived. An unknown line first looks for a line to
// adopt on its Account: same amount, dated at most AdoptWindowDays away, a similar description (similar), with
// no live link to a connection; the nearest date wins, then the equal description, then the oldest. An adopted
// line only gets the new ExternalID and connection: nothing else changes. Otherwise a new line is recorded,
// owned by its Account's owner (Shared on a joint Account). Lines are applied in date then id order, each
// adopting at most one line, so twin purchases stay two lines. Removed ids are soft-deleted. Every change of a
// line is in the History.
func (s *Service) Import(ctx context.Context, b ImportBatch) (ImportResult, error) {
	res := ImportResult{Skipped: map[string]int{}}
	err := s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		res = ImportResult{Skipped: map[string]int{}}
		for k, v := range b.PreSkipped {
			res.Skipped[k] += v
		}
		owner, err := s.scopeOf(ctx, l, b.Owner)
		if err != nil {
			return err
		}
		accounts := map[string]store.AccountRow{}
		var bad []string
		for _, id := range b.Targets {
			a, err := manageAccount(ctx, owner, id)
			switch {
			case errors.Is(err, ErrNotFound), errors.Is(err, ErrForbidden), err == nil && a.Archived:
				bad = append(bad, id)
			case err != nil:
				return err
			default:
				accounts[id] = a
			}
		}
		if len(bad) > 0 {
			return &TargetsError{AccountIDs: bad}
		}
		sc := scope{l: l, actor: ConnectorActor, roles: map[string]Role{}}
		now := s.now().Unix()
		for _, in := range ordered(b.Lines) {
			acc, ok := accounts[in.AccountID]
			switch {
			case !ok:
				res.Skipped[SkipNotATarget]++
				continue
			case in.Amount.Minor() == 0:
				res.Skipped[SkipZero]++
				continue
			case !in.Date.valid():
				res.Skipped[SkipBadDate]++
				continue
			case in.Amount.Currency().Code() != acc.Currency:
				res.Skipped[SkipCurrency]++
				continue
			}
			if err := s.importLine(ctx, sc, b.ConnectionID, acc, in, now, &res); err != nil {
				return err
			}
		}
		for _, id := range b.Removed {
			before, err := l.TransactionByExternalID(ctx, id)
			if errors.Is(err, store.ErrNotFound) {
				continue // never imported (a pending line)
			}
			if err != nil {
				return err
			}
			if before.DeletedAt != 0 || before.TransferID != "" {
				continue
			}
			if _, ok := accounts[before.AccountID]; !ok {
				res.Skipped[SkipForeign]++
				continue
			}
			after := before
			after.DeletedAt, after.UpdatedAt = now, now
			if err := l.UpdateTransaction(ctx, after); err != nil {
				return err
			}
			if err := s.audit(ctx, sc, "transaction", after.ID, "delete", lineSnap(before), lineSnap(after)); err != nil {
				return err
			}
			res.Removed++
		}
		if b.Commit != nil {
			return b.Commit(l, res)
		}
		return nil
	})
	return res, err
}

// ordered keeps the last version of each ExternalID (a later page wins), by date then id.
func ordered(lines []ImportedLine) []ImportedLine {
	last := map[string]int{}
	for i, in := range lines {
		last[in.ExternalID] = i
	}
	out := make([]ImportedLine, 0, len(last))
	for i, in := range lines {
		if last[in.ExternalID] == i {
			out = append(out, in)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].ExternalID < out[j].ExternalID
	})
	return out
}

func (s *Service) importLine(ctx context.Context, sc scope, connID string, acc store.AccountRow, in ImportedLine, now int64, res *ImportResult) error {
	l := sc.l
	desc := truncate(in.Description, 500)
	before, err := l.TransactionByExternalID(ctx, in.ExternalID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		adopted, err := adopt(ctx, l, acc.ID, connID, in, desc)
		if err != nil || adopted != "" {
			if adopted == SkipAdoptedGone {
				res.Skipped[SkipAdoptedGone]++
			} else if adopted != "" {
				res.Adopted++
			}
			return err
		}
		row := store.TransactionRow{ID: newID(), AccountID: acc.ID, AmountMinor: in.Amount.Minor(),
			Currency: acc.Currency, Date: string(in.Date), Description: desc, Tags: []string{},
			CreatedAt: now, UpdatedAt: now, ExternalID: in.ExternalID, ConnectionID: connID}
		if acc.HouseholdID != "" {
			row.HouseholdID = acc.HouseholdID
		} else {
			row.OwnerUserID = acc.OwnerUserID
		}
		if err := l.InsertTransaction(ctx, row); err != nil {
			return err
		}
		res.Added++
		return s.audit(ctx, sc, "transaction", row.ID, "create", nil, lineSnap(row))
	case err != nil:
		return err
	case before.DeletedAt != 0:
		res.Skipped[SkipDeleted]++
	case before.AccountID != acc.ID:
		res.Skipped[SkipForeign]++
	case before.Currency != in.Amount.Currency().Code():
		res.Skipped[SkipCurrency]++
	case before.AmountMinor == in.Amount.Minor() && before.Date == string(in.Date) && before.Description == desc:
		// unchanged: an Added seen again
	default:
		after := before
		after.AmountMinor, after.Date, after.Description, after.UpdatedAt = in.Amount.Minor(), string(in.Date), desc, now
		if err := l.UpdateTransaction(ctx, after); err != nil {
			return err
		}
		res.Updated++
		return s.audit(ctx, sc, "transaction", after.ID, "update", lineSnap(before), lineSnap(after))
	}
	return nil
}

// adopt links in to an unlinked line of the Account it matches (see Import), returning that line's id,
// SkipAdoptedGone when the adopted line was deleted (it stays deleted), or "" when none matches.
func adopt(ctx context.Context, l store.Ledger, accountID, connID string, in ImportedLine, desc string) (string, error) {
	d, _ := time.Parse(time.DateOnly, string(in.Date))
	from := d.AddDate(0, 0, -AdoptWindowDays).Format(time.DateOnly)
	to := d.AddDate(0, 0, AdoptWindowDays).Format(time.DateOnly)
	cands, err := l.AdoptionCandidates(ctx, accountID, in.Amount.Minor(), from, to)
	if err != nil {
		return "", err
	}
	want := words(desc)
	best, bestScore := -1, [3]int{}
	for i, c := range cands {
		got := words(c.Description)
		if !similar(want, got) {
			continue
		}
		cd, _ := time.Parse(time.DateOnly, c.Date)
		gap := int(cd.Sub(d).Hours() / 24)
		if gap < 0 {
			gap = -gap
		}
		equal := 1
		if strings.Join(want, " ") == strings.Join(got, " ") {
			equal = 0
		}
		score := [3]int{gap, equal, i} // candidates come by date then id
		if best < 0 || less(score, bestScore) {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return "", nil
	}
	c := cands[best]
	if err := l.LinkTransaction(ctx, c.ID, in.ExternalID, connID); err != nil {
		return "", err
	}
	if c.DeletedAt != 0 {
		return SkipAdoptedGone, nil
	}
	return c.ID, nil
}

func less(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// words is a description's upper-case letter-and-digit words.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToUpper(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// similar: the same words, one's words all within the other's, or at least half of all words shared.
func similar(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == len(b)
	}
	sa, sb := map[string]bool{}, map[string]bool{}
	for _, w := range a {
		sa[w] = true
	}
	for _, w := range b {
		sb[w] = true
	}
	common := 0
	for w := range sa {
		if sb[w] {
			common++
		}
	}
	union := len(sa) + len(sb) - common
	return common == len(sa) || common == len(sb) || 2*common >= union
}

func truncate(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) > maxRunes {
		return string(r[:maxRunes])
	}
	return s
}

// ManagedAccount is an Account actor may change (their own, or a joint one of a Household they administer):
// ErrNotFound when they cannot see it, ErrForbidden when they see but may not manage it.
func (s *Service) ManagedAccount(ctx context.Context, actor, id string) (Account, error) {
	var r store.AccountRow
	err := s.read(ctx, actor, func(sc scope) error {
		var err error
		r, err = manageAccount(ctx, sc, id)
		return err
	})
	return accountOf(r), err
}

// Target is one Account a connection's bank account goes to: an existing one (ID) or a new one (New).
type Target struct {
	ID       string
	Currency string // the bank account's currency; an existing Account must have it
	New      *AccountInput
}

// PrepareTargets checks and creates, in one write transaction, the Accounts a connection's bank accounts go
// to, then runs commit with their ids (in order) in the same transaction: all or nothing. An existing Account
// must be one actor may manage (ErrNotFound, ErrForbidden), not archived (ErrConflict), in the bank account's
// currency (ErrCurrencyMismatch); new ones follow CreateAccount's rules.
func (s *Service) PrepareTargets(ctx context.Context, actor string, ts []Target, commit func(store.Ledger, []string) error) error {
	return s.write(ctx, actor, func(sc scope) error {
		ids := make([]string, len(ts))
		for i, t := range ts {
			if t.New == nil {
				a, err := manageAccount(ctx, sc, t.ID)
				switch {
				case err != nil:
					return err
				case a.Archived:
					return conflict("the account is archived")
				case a.Currency != t.Currency:
					return ErrCurrencyMismatch
				}
				ids[i] = a.ID
				continue
			}
			in := *t.New
			if _, err := money.ParseCurrency(in.Currency); err != nil {
				return invalid("currency")
			}
			if err := in.validate(in.Currency); err != nil {
				return err
			}
			now := s.now().Unix()
			row := store.AccountRow{ID: newID(), Name: strings.TrimSpace(in.Name), Type: string(in.Type),
				InvestmentSubtype: string(in.InvestmentSubtype), Currency: in.Currency, OpeningBalanceMinor: in.OpeningBalance.Minor(),
				Hidden: in.Hidden, Archived: in.Archived, CreatedAt: now, UpdatedAt: now}
			if in.HouseholdID == "" {
				row.OwnerUserID = actor
			} else {
				if err := sc.admin(in.HouseholdID); err != nil {
					return err
				}
				row.HouseholdID = in.HouseholdID
			}
			if err := sc.l.InsertAccount(ctx, row); err != nil {
				return err
			}
			if err := s.audit(ctx, sc, "account", row.ID, "create", nil, accountSnap(row)); err != nil {
				return err
			}
			ids[i] = row.ID
		}
		return commit(sc.l, ids)
	})
}
