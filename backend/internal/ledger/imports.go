package ledger

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Rombond/budgestify/backend/internal/categorise"
	"github.com/Rombond/budgestify/backend/internal/matching"
	"github.com/Rombond/budgestify/backend/internal/merchant"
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
	SkipTooLarge    = "amount_too_large" // beyond money.MaxEntry; a line already known keeps its amount
	SkipBadDate     = "bad_date"
	SkipNotATarget  = "unmapped_account"
	SkipAdoptedGone = "adopted_deleted"
	// SkipForeign: a known line now on an Account that is not one of the connection's targets (remapped), or on another than
	// the one its bank account now goes to (linked again elsewhere).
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
	// Connector enrichment (ADR 0016), "" when none: kept in transaction_details, never in the History.
	MerchantName, MerchantEntityID                        string
	CategoryPrimary, CategoryDetailed, CategoryConfidence string
	CategoryVersion                                       string
	OriginalDescription                                   string // the bank's own wording
	// Listed: read again at every sync (connector.SyncPage.Listed). Once imported, the line is left as it is.
	Listed bool
}

func (in ImportedLine) hasDetails() bool {
	return in.MerchantName != "" || in.MerchantEntityID != "" || in.CategoryPrimary != "" || in.CategoryDetailed != ""
}

// ImportBatch is one sync's changes for one connection.
//   - Owner is the connection's User: every Target must be an Account they may still manage, neither deleted
//     nor archived, checked in the import's transaction (TargetsError otherwise, nothing written).
//   - Lines on another Account than a Target are skipped; so are updates and removals of known lines that sit on
//     an Account that is no longer a Target.
//   - PreSkipped are lines the caller already left out (by reason), added to the result.
//   - DetailsOnly is a replay of past history (a full re-sync): a known ExternalID only gets its Connector details
//     (no field update, no History, no updated_at), Removed ids are ignored, and an unknown line is never imported,
//     adopted or linked (new lines belong to the ordinary sync), so a User's edit survives a replay.
//   - Commit runs in the same transaction after the lines (the connection's new cursor): all or nothing.
type ImportBatch struct {
	Owner, ConnectionID string
	Targets             []string
	Lines               []ImportedLine
	Removed             []string
	Pending             []ImportedLine // announced by the bank, not posted yet (see PendingLine)
	PreSkipped          map[string]int
	DetailsOnly         bool
	// History are the target Accounts whose past is still to be imported: a DetailsOnly batch imports their lines like
	// any other, and no balance anchors them before it is done.
	History map[string]bool
	// Balances are the Bank balances reported with this sync (ADR 0018), stored and anchored in the same
	// transaction, after the lines. Ignored for a DetailsOnly batch.
	Balances []ImportedBalance
	// HistoryComplete: the provider has loaded the whole history, so Balances may anchor (see applyBalances).
	HistoryComplete bool
	Commit          func(store.Ledger, ImportResult) error
}

// ImportResult counts what an import changed. Adopted: lines of an unlinked bank (or typed by hand) recognised
// as an incoming line and linked to it instead of imported again. Skipped counts by reason.
type ImportResult struct {
	Added, Updated, Removed, Adopted int
	// Categorised: new lines a Categorisation rule categorised; Settled: Due items such a rule matched;
	// Transfers: new lines recognised as the other leg of a line of another Account and linked as a Transfer.
	Categorised, Settled, Transfers int
	Skipped                         map[string]int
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
// no live link to a connection; the nearest date wins, then the equal description, then the oldest. Failing that, a
// Transfer leg typed by hand is adopted whatever its description, up to PaymentDays away. An adopted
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
		sc := scope{l: l, actor: ConnectorActor, roles: map[string]Role{}, clock: owner.clock}
		now := s.now().Unix()
		imp := &importer{book: newRuleBook(l), owner: owner, auto: newAutoApplier(owner), removed: b.Removed, categorised: map[string]bool{}}
		for _, in := range ordered(b.Lines) {
			acc, ok := accounts[in.AccountID]
			switch {
			case !ok:
				res.Skipped[SkipNotATarget]++
				continue
			case in.Amount.Minor() == 0:
				res.Skipped[SkipZero]++
				continue
			case in.Amount.TooLarge():
				res.Skipped[SkipTooLarge]++
				continue
			case !in.Date.valid():
				res.Skipped[SkipBadDate]++
				continue
			case in.Amount.Currency().Code() != acc.Currency:
				res.Skipped[SkipCurrency]++
				continue
			}
			if !b.DetailsOnly || b.History[acc.ID] {
				if err := s.importLine(ctx, sc, imp, b.ConnectionID, acc, in, now, &res); err != nil {
					return err
				}
			}
			if err := saveDetails(ctx, l, acc.ID, in, now); err != nil {
				return err
			}
		}
		for _, id := range b.Removed {
			if b.DetailsOnly {
				break
			}
			before, err := l.TransactionByExternalID(ctx, id)
			if errors.Is(err, store.ErrNotFound) {
				continue // never imported (a pending line)
			}
			if err != nil {
				return err
			}
			if before.DeletedAt != 0 {
				continue
			}
			if _, ok := accounts[before.AccountID]; !ok {
				res.Skipped[SkipForeign]++
				continue
			}
			if before.TransferID != "" { // the other leg stays, as an ordinary line
				if err := s.unlinkTransferOf(ctx, sc, before, now); err != nil {
					return err
				}
				before.TransferID, before.Rate = "", ""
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
		if !b.DetailsOnly {
			if err := s.applyPending(ctx, sc, imp, b, accounts); err != nil {
				return err
			}
			if err := s.applyBalances(ctx, sc, accounts, b.Balances, b.HistoryComplete, b.History, now); err != nil {
				return err
			}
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

// saveDetails stores the Connector's enrichment of an imported line (new, modified, unchanged or adopted) and
// lets its merchant name decide the Merchant key. No History: it is not a change of the line.
func saveDetails(ctx context.Context, l store.Ledger, accountID string, in ImportedLine, now int64) error {
	if !in.hasDetails() && in.OriginalDescription == "" {
		return nil
	}
	t, err := l.TransactionByExternalID(ctx, in.ExternalID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if t.DeletedAt != 0 || t.AccountID != accountID {
		return nil
	}
	if !in.hasDetails() {
		// only the bank's wording: never blank the merchant or category details nor move the Merchant key
		return l.SetOriginalDescription(ctx, t.ID, truncate(in.OriginalDescription, 500), now)
	}
	if err := l.UpsertTransactionDetails(ctx, store.TransactionDetailsRow{TransactionID: t.ID, MerchantName: in.MerchantName,
		MerchantEntityID: in.MerchantEntityID, CategoryPrimary: in.CategoryPrimary, CategoryDetailed: in.CategoryDetailed,
		CategoryConfidence: in.CategoryConfidence, CategoryVersion: in.CategoryVersion, OriginalDescription: truncate(in.OriginalDescription, 500), UpdatedAt: now}); err != nil {
		return err
	}
	if key := merchant.KeyFor(t.Description, in.MerchantName); key != t.MerchantKey {
		return l.SetMerchantKey(ctx, t.ID, key)
	}
	return nil
}

func (s *Service) importLine(ctx context.Context, sc scope, imp *importer, connID string, acc store.AccountRow, in ImportedLine, now int64, res *ImportResult) error {
	l := sc.l
	desc := truncate(in.Description, 500)
	before, err := l.TransactionByExternalID(ctx, in.ExternalID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		adopted, err := adopt(ctx, l, acc.ID, connID, in, desc, imp.removed)
		if err != nil || adopted != "" {
			if adopted == SkipAdoptedGone {
				res.Skipped[SkipAdoptedGone]++
			} else if adopted != "" {
				res.Adopted++
			}
			return err
		}
		row := store.TransactionRow{ID: newID(), AccountID: acc.ID, AmountMinor: in.Amount.Minor(),
			Currency: acc.Currency, Date: string(in.Date), Description: desc, MerchantKey: merchant.KeyFor(desc, in.MerchantName), Tags: []string{},
			CreatedAt: now, UpdatedAt: now, ExternalID: in.ExternalID, ConnectionID: connID}
		if acc.HouseholdID != "" {
			row.HouseholdID = acc.HouseholdID
		} else {
			row.OwnerUserID = acc.OwnerUserID
		}
		rule, err := imp.book.pick(ctx, row)
		if err != nil {
			return err
		}
		if rule != nil {
			applyRule(imp.owner.roles, imp.owner.actor, &row, rule)
		} else {
			sign := "out"
			if row.AmountMinor > 0 {
				sign = "in"
			}
			sug, err := imp.auto.suggest(ctx, row.HouseholdID, categorise.Query{MerchantKey: row.MerchantKey, Sign: sign,
				Primary: in.CategoryPrimary, Detailed: in.CategoryDetailed, Confidence: in.CategoryConfidence, Guess: categorise.Read(desc)})
			if err != nil {
				return err
			}
			if sug != nil {
				row.CategoryID, row.CategorySource = sug.CategoryID, sug.Source
			}
		}
		if rule == nil || rule.ChargeID == "" {
			if err := s.shareByCategory(ctx, imp.owner, imp.book, &row, ""); err != nil {
				return err
			}
		}
		if err := l.InsertTransaction(ctx, row); err != nil {
			return err
		}
		if err := l.SetConnectorDescription(ctx, row.ID, desc); err != nil {
			return err
		}
		res.Added++
		if err := s.audit(ctx, sc, "transaction", row.ID, "create", nil, lineSnap(row)); err != nil {
			return err
		}
		if err := saveDetails(ctx, l, acc.ID, in, now); err != nil { // linkTransfer reads them
			return err
		}
		linked, err := s.linkTransfer(ctx, sc, imp, row, now, res)
		if err != nil || linked {
			if linked {
				res.Transfers++
			}
			return err
		}
		if row.CategoryID != "" {
			res.Categorised++
			imp.categorised[row.ID] = true
			if rule != nil && rule.ChargeID != "" {
				ok, err := s.settleDue(ctx, sc, row, rule.ChargeID)
				if ok {
					res.Settled++
				}
				return err
			}
		}
		return nil
	case err != nil:
		return err
	case in.Listed:
		// one a bank linked again now sends to another Account: it stays where it is, and that is told. One this
		// connection imported was moved since: nothing to tell.
		if before.AccountID != acc.ID && before.ConnectionID != connID {
			res.Skipped[SkipForeign]++
		}
		return nil
	case before.DeletedAt != 0:
		res.Skipped[SkipDeleted]++
	case before.AccountID != acc.ID:
		res.Skipped[SkipForeign]++
	case before.Currency != in.Amount.Currency().Code():
		res.Skipped[SkipCurrency]++
	default:
		// what the bank says now replaces its own words, never a description a User typed
		said, err := l.ConnectorDescription(ctx, before.ID)
		if err != nil {
			return err
		}
		if said != desc {
			if err := l.SetConnectorDescription(ctx, before.ID, desc); err != nil {
				return err
			}
		}
		if said != "" && before.Description != said {
			desc = before.Description
		}
		if before.AmountMinor == in.Amount.Minor() && before.Date == string(in.Date) && before.Description == desc {
			return nil // unchanged: an Added seen again, or a description of the User's kept
		}
		if before.TransferID != "" {
			stay, err := legsStillMatch(ctx, l, before, in)
			if err != nil {
				return err
			}
			if !stay { // the legs no longer mirror each other: they become ordinary lines
				if err := s.unlinkTransferOf(ctx, sc, before, now); err != nil {
					return err
				}
				before.TransferID, before.Rate = "", ""
			}
		}
		after := before
		after.AmountMinor, after.Date, after.Description, after.UpdatedAt = in.Amount.Minor(), string(in.Date), desc, now
		after.MerchantKey = merchant.KeyFor(desc, in.MerchantName)
		if err := l.UpdateTransaction(ctx, after); err != nil {
			return err
		}
		// a bank update can mean the line no longer proves its Settlement, like an edit (#150)
		if err := s.dropStaleSettlementLink(ctx, sc, after); err != nil {
			return err
		}
		res.Updated++
		return s.audit(ctx, sc, "transaction", after.ID, "update", lineSnap(before), lineSnap(after))
	}
	return nil
}

// adopt links in to an unlinked line of the Account it matches (see Import), returning that line's id,
// SkipAdoptedGone when the adopted line was deleted (it stays deleted), or "" when none matches.
func adopt(ctx context.Context, l store.Ledger, accountID, connID string, in ImportedLine, desc string, removed []string) (string, error) {
	d, _ := time.Parse(time.DateOnly, string(in.Date))
	from := d.AddDate(0, 0, -PaymentDays).Format(time.DateOnly)
	to := d.AddDate(0, 0, PaymentDays).Format(time.DateOnly)
	cands, err := l.AdoptionCandidates(ctx, accountID, in.Amount.Minor(), from, to, removed)
	if err != nil {
		return "", err
	}
	want := words(desc)
	// a bank never words a payment between two Accounts as its User did: the amount is enough for a typed Transfer leg
	mayMove := in.CategoryPrimary == "" || categorise.IsTransfer(categorise.Query{Primary: in.CategoryPrimary, Detailed: in.CategoryDetailed})
	best, bestScore := -1, [4]int{}
	for i, c := range cands {
		got := words(c.Description)
		said, err := l.ConnectorDescription(ctx, c.ID)
		if err != nil {
			return "", err
		}
		if said != "" { // a User may have renamed it: compare what the bank said
			got = words(said)
		}
		cd, _ := time.Parse(time.DateOnly, c.Date)
		gap := int(cd.Sub(d).Hours() / 24)
		if gap < 0 {
			gap = -gap
		}
		byAmount := 0 // a line worded alike comes first
		if gap > AdoptWindowDays || !similar(want, got) {
			if !mayMove || !typedLeg(c, said) {
				continue
			}
			byAmount = 1
		}
		equal := 1
		if strings.Join(want, " ") == strings.Join(got, " ") {
			equal = 0
		}
		score := [4]int{byAmount, gap, equal, i} // candidates come by date then id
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
	if err := l.SetConnectorDescription(ctx, c.ID, desc); err != nil {
		return "", err
	}
	if c.DeletedAt != 0 {
		return SkipAdoptedGone, nil
	}
	return c.ID, nil
}

func less(a, b [4]int) bool {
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
			if err := registeredOnJoint(in.Type, in.InvestmentSubtype, in.HouseholdID != ""); err != nil {
				return err
			}
			now := s.now().Unix()
			row := store.AccountRow{ID: newID(), Name: strings.TrimSpace(in.Name), Type: string(in.Type),
				InvestmentSubtype: string(in.InvestmentSubtype), Currency: in.Currency, OpeningBalanceMinor: in.OpeningBalance.Minor(),
				Hidden: in.Hidden, Archived: in.Archived, CreatedAt: now, UpdatedAt: now}
			row.Color, row.Icon = in.appearance("", "")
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

// importer is what one Import call keeps across its lines.
type importer struct {
	removed []string // provider ids the batch removes: their lines may be adopted by their replacement
	book    *ruleBook
	auto    *autoApplier
	owner   scope // the connection's User
	pool    []string
	masks   map[string][]string // the last digits of the pool's bank accounts
	known   bool
	past    bool              // Sort's: it goes over lines that were there already
	closed  map[string]string // per Household, the last day someone left it, "" when nobody did (see isClosed)
	// categorised: new lines a rule categorised in this import, so one later linked as a Transfer leg is uncounted
	categorised map[string]bool
}

// transferPool is the ids of the live, unarchived Accounts the connection's User sees (their own, and the joint
// Accounts of their Households): where the other leg of a Transfer may be. Not only those they manage: a Member who
// pays into the joint Account need not be its admin, as when they link the two lines by hand.
func (im *importer) transferPool(ctx context.Context) ([]string, error) {
	if im.known {
		return im.pool, nil
	}
	rows, err := im.owner.l.Accounts(ctx, im.owner.actor, im.owner.householdIDs())
	if err != nil {
		return nil, err
	}
	for _, a := range rows {
		if a.DeletedAt == 0 && !a.Archived && im.owner.seesAccount(a.OwnerUserID, a.HouseholdID) {
			im.pool = append(im.pool, a.ID)
		}
	}
	if im.masks, err = im.owner.l.AccountMasks(ctx, im.pool); err != nil {
		return nil, err
	}
	im.known = true
	return im.pool, nil
}

// legsStillMatch: after the provider's change to leg, it still is one leg of its Transfer when the amount is the
// same and the new date is within AdoptWindowDays of the other leg's (the window detection used), or PaymentDays for a
// Transfer typed by hand (the window adoption used).
func legsStillMatch(ctx context.Context, l store.Ledger, leg store.TransactionRow, in ImportedLine) (bool, error) {
	if leg.AmountMinor != in.Amount.Minor() {
		return false, nil
	}
	legs, err := l.TransferLegs(ctx, leg.TransferID)
	if err != nil {
		return false, err
	}
	if leg.Date == string(in.Date) || len(legs) == 1 {
		return true, nil // a User may have linked lines further apart, or with no other leg here
	}
	window := float64(AdoptWindowDays)
	if leg.CreatedBy != "" {
		window = PaymentDays
	}
	nd, _ := time.Parse(time.DateOnly, string(in.Date))
	for _, o := range legs {
		if o.ID == leg.ID {
			continue
		}
		od, err := time.Parse(time.DateOnly, o.Date)
		if err != nil {
			return false, nil
		}
		if gap := nd.Sub(od).Hours() / 24; gap >= -window && gap <= window {
			return true, nil
		}
	}
	return false, nil
}

// unlinkTransferOf turns the legs of t's Transfer back into ordinary lines (audited).
func (s *Service) unlinkTransferOf(ctx context.Context, sc scope, t store.TransactionRow, now int64) error {
	legs, err := sc.l.TransferLegs(ctx, t.TransferID)
	if err != nil {
		return err
	}
	return s.unlinkLegs(ctx, sc, legs, now)
}

// linkTransfer recognises a line as one leg of a Transfer: another live line, on another Account the connection's User
// sees, has the opposite amount in the same currency within AdoptWindowDays (see Ledger.TransferCandidates for which
// lines are candidates). A line the Connector says is something else than a move of money is none, nor is, for Sort, one a
// User or a rule gave a category, nor a Shared line of the time of a Member who left (isClosed).
// When a bank names the account on the other side (matching.NamedAccount) only a line on that account will do, and twins
// that are surely moves of money are no problem: the nearest is taken. Otherwise it must be the only one, and the new
// line that line's only partner too, in a window centred on its date (ambiguous twins are not linked). Both lines become
// the legs of one Transfer, or the new line joins a Transfer whose other leg was not followed here until now; a
// Transfer's legs carry no category, so both are cleared (audited), and a line categorised earlier in this import is no
// longer counted as such. Reports whether it linked.
func (s *Service) linkTransfer(ctx context.Context, sc scope, im *importer, row store.TransactionRow, now int64, res *ImportResult) (bool, error) {
	pool, err := im.transferPool(ctx)
	if err != nil || len(pool) == 0 {
		return false, err
	}
	// partners are the lines r may be linked to; sure: any of them will do
	partners := func(r store.TransactionRow) (sure bool, out []store.TransactionRow, err error) {
		d, _ := time.Parse(time.DateOnly, r.Date)
		from, to := d.AddDate(0, 0, -AdoptWindowDays).Format(time.DateOnly), d.AddDate(0, 0, AdoptWindowDays).Format(time.DateOnly)
		cands, err := sc.l.TransferCandidates(ctx, im.owner.actor, pool, r.AccountID, r.AmountMinor, r.Currency, from, to)
		if err != nil {
			return false, nil, err
		}
		self, err := moves(ctx, sc.l, r)
		if err != nil {
			return false, nil, err
		}
		var certain, named, rest []store.TransactionRow
		for _, c := range cands {
			if im.past && (c.CategorySource == store.SourceUser || c.CategorySource == store.SourceRule) {
				continue
			}
			if late, err := im.isClosed(ctx, c); err != nil {
				return false, nil, err
			} else if late {
				continue
			}
			kind, err := moves(ctx, sc.l, c)
			if err != nil {
				return false, nil, err
			}
			says := im.names(r, c)
			switch {
			case kind == movesNot || says == namesAnother:
			case says == namesIt && kind == movesMoney && self == movesMoney:
				certain = append(certain, c)
			case says == namesIt:
				named = append(named, c)
			default:
				rest = append(rest, c)
			}
		}
		switch {
		case len(certain) > 0:
			return true, certain, nil
		case len(named) > 0 && !im.past:
			return false, nil, nil // the line the bank means may still be to come in this import: Sort decides after it
		case len(named) > 0:
			return false, named, nil
		}
		return false, rest, nil
	}
	sure, cands, err := partners(row)
	if err != nil || len(cands) == 0 {
		return false, err
	}
	other := cands[0]
	if sure {
		for _, c := range cands[1:] {
			if daysApart(c.Date, row.Date) < daysApart(other.Date, row.Date) {
				other = c
			}
		}
	} else {
		if len(cands) != 1 {
			return false, nil
		}
		_, back, err := partners(other)
		if err != nil || len(back) != 1 || back[0].ID != row.ID {
			return false, err
		}
	}
	id := other.TransferID
	legs := []store.TransactionRow{row}
	if id == "" {
		id, legs = newID(), []store.TransactionRow{other, row}
	}
	for _, before := range legs {
		if err := s.makeLeg(ctx, sc, before, id, now); err != nil {
			return false, err
		}
		if im.categorised[before.ID] {
			res.Categorised--
			delete(im.categorised, before.ID)
		}
	}
	return true, nil
}

// makeLeg makes an ordinary line a leg of Transfer id, its category cleared (audited).
func (s *Service) makeLeg(ctx context.Context, sc scope, before store.TransactionRow, id string, now int64) error {
	after := before
	after.TransferID, after.CategoryID, after.CategorySource, after.UpdatedAt = id, "", "", now
	if err := sc.l.SetTransferID(ctx, after.ID, id, now); err != nil {
		return err
	}
	if before.CategoryID != "" {
		if err := sc.l.UpdateTransaction(ctx, after); err != nil {
			return err
		}
	}
	return s.audit(ctx, sc, "transaction", after.ID, "update", lineSnap(before), lineSnap(after))
}

// What is known of a line being a move of money between two accounts.
const (
	movesUnknown = iota
	movesMoney   // the Connector tags it so, or its description names the account on the other side
	movesNot     // the Connector gives it another category
)

func moves(ctx context.Context, l store.Ledger, t store.TransactionRow) (int, error) {
	d, err := l.TransactionDetails(ctx, t.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return movesUnknown, err
	}
	switch {
	case matching.NamedAccount(t.Description) != "",
		categorise.IsTransfer(categorise.Query{Primary: d.CategoryPrimary, Detailed: d.CategoryDetailed}):
		return movesMoney, nil
	case d.CategoryPrimary != "":
		return movesNot, nil
	}
	return movesUnknown, nil
}

// isClosed: t is a Shared line of the time of a Member who has left since. The balances were settled with them then, and
// any later change of the line would leave them out of it (person.presentOn): automatic passes keep off it.
func (im *importer) isClosed(ctx context.Context, t store.TransactionRow) (bool, error) {
	if t.OwnerUserID != "" || t.HouseholdID == "" {
		return false, nil
	}
	until, known := im.closed[t.HouseholdID]
	if !known {
		people, err := im.owner.people(ctx, t.HouseholdID, true)
		if err != nil {
			return false, err
		}
		for _, p := range people {
			for _, pr := range p.periods {
				if pr.LeftAt != 0 {
					until = max(until, p.day(pr.LeftAt))
				}
			}
		}
		if im.closed == nil {
			im.closed = map[string]string{}
		}
		im.closed[t.HouseholdID] = until
	}
	return until != "" && t.Date <= until, nil
}

// What two lines' descriptions say about each other's account.
const (
	namesNone    = iota // no account is named, or the bank gave no digits to compare it with
	namesIt             // at least one names the other's account
	namesAnother        // one names an account that is not the other's
)

// names compares the account each line names as its other side with the account the other line is on.
func (im *importer) names(a, b store.TransactionRow) int {
	out := namesNone
	for _, p := range [2][2]store.TransactionRow{{a, b}, {b, a}} {
		number, masks := matching.NamedAccount(p[0].Description), im.masks[p[1].AccountID]
		if number == "" || len(masks) == 0 {
			continue
		}
		if !slices.ContainsFunc(masks, func(m string) bool { return matching.NumberFits(number, m) }) {
			return namesAnother
		}
		out = namesIt
	}
	return out
}

func daysApart(a, b string) int {
	da, _ := time.Parse(time.DateOnly, a)
	db, _ := time.Parse(time.DateOnly, b)
	n := int(da.Sub(db).Hours() / 24)
	return max(n, -n)
}
