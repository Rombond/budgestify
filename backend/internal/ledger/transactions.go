package ledger

import (
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Rombond/budgestify/backend/internal/merchant"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Date is a civil date, "YYYY-MM-DD", with no time of day or zone.
type Date string

func (d Date) valid() bool {
	_, err := time.Parse(time.DateOnly, string(d))
	return err == nil
}

// Transaction is a real movement on an Account. Amount is non-zero, negative for an outflow, and always in the
// Account's currency. OwnerUserID "" means Shared (owned by HouseholdID); every line on a joint Account is
// Shared. PersonalChargeUserID marks a joint line as a Personal charge of that Member. TransferID links the two
// legs of a Transfer.
type Transaction struct {
	ID                   string
	AccountID            string
	Amount               money.Amount
	Date                 Date
	Description          string
	HouseholdID          string
	OwnerUserID          string
	PersonalChargeUserID string
	CategoryID           string
	MerchantKey          string // the Merchant key of the description
	Merchant             string // the key written for people
	CategorySource       string // user, rule, learned, connector or builtin; empty when uncategorised
	BankDescription      string // the bank's own wording, from the Connector; empty when none
	Note                 string
	Tags                 []string
	TransferID           string
	Rate                 string // exact decimal, To units per From unit, on both legs
	CreatedBy            string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// TransactionInput records or replaces a Transaction.
//   - HouseholdID: the Household of a line on a personal Account ("" = none on create, unchanged on update). A
//     joint Account's lines always belong to its Household.
//   - Shared: the Household owns the line. nil = false on create, unchanged on update. On a joint Account it is
//     always true (false is ErrInvalid).
//   - PersonalChargeUserID: marks a joint line as a Personal charge of that Member. nil = none on create,
//     unchanged on update; "" clears it. The line's recorder may set it while the line has none; changing or
//     clearing an existing one is for a Household admin only (ErrForbidden otherwise). It is validated only
//     when it changes, so a kept charge of a Member who left stays.
//
// Only the line's owner (its User, or the User of the personal Account it is on) may change Shared, the
// Household or the Account (ErrForbidden for other Members).
type TransactionInput struct {
	AccountID            string
	Amount               money.Amount
	Date                 Date
	Description          string
	HouseholdID          string
	Shared               *bool
	PersonalChargeUserID *string
	CategoryID           string
	Note                 string
	Tags                 []string
	// IdempotencyKey is the client's key for this entry ("" for none): a second Record or Transfer with it records nothing.
	IdempotencyKey string
}

// Owner narrows a list to the lines of one kind of tree.
type Owner string

// Owners a Filter accepts.
const (
	OwnerMine   Owner = "me"
	OwnerShared Owner = "shared"
)

// Filter selects Transactions. Every field is optional; Limit defaults to 50 (at most 200). Cursor is the
// previous Page's NextCursor.
type Filter struct {
	AccountID   string
	HouseholdID string
	CategoryID  string
	// MerchantKey keeps only lines with this Merchant key; Uncategorised only lines with no category that are
	// not Transfer legs.
	MerchantKey   string
	Uncategorised bool
	// Owner keeps the lines a tree counts: OwnerMine the actor's own and their Personal charges, OwnerShared the Shared
	// lines but Personal charges; "" every visible line.
	Owner Owner
	// Sign keeps only inflows or outflows; ExcludeTransfers drops what is neither income nor spending.
	Sign Sign
	// Search keeps the lines with every word of it in their description, note, tags, Merchant or the bank's wording, or
	// of that amount when it reads as one; Tag those with this tag.
	Search, Tag      string
	ExcludeTransfers bool
	From, To         Date // inclusive
	Cursor           string
	Limit            int
}

// Page is one page of Transactions, newest first. NextCursor is "" on the last page.
type Page struct {
	Transactions []Transaction
	NextCursor   string
}

func transactionOf(r store.TransactionRow) Transaction {
	amt, _ := money.New(r.AmountMinor, r.Currency) // validated on write
	t := Transaction{ID: r.ID, AccountID: r.AccountID, Amount: amt, Date: Date(r.Date), Description: r.Description,
		HouseholdID: r.HouseholdID, OwnerUserID: r.OwnerUserID, PersonalChargeUserID: r.ChargedUserID,
		CategoryID: r.CategoryID, CategorySource: r.CategorySource, MerchantKey: r.MerchantKey, Merchant: merchant.Label(r.MerchantKey), Note: r.Note, Tags: r.Tags, TransferID: r.TransferID, Rate: r.Rate,
		CreatedBy: r.CreatedBy, CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(r.UpdatedAt, 0).UTC()}
	if t.Tags == nil {
		t.Tags = []string{}
	}
	return t
}

func validText(s string, maxRunes int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxRunes
}

func cleanTags(in []string) ([]string, error) {
	if len(in) > 20 {
		return nil, invalid("tags: at most 20")
	}
	tags, seen := []string{}, map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t == "" || !validText(t, 50) {
			return nil, invalid("tags")
		}
		if !seen[t] {
			seen[t] = true
			tags = append(tags, t)
		}
	}
	return tags, nil
}

// ownsLine: the actor owns the line, or it is on their personal Account.
func ownsLine(ctx context.Context, sc scope, t store.TransactionRow) (bool, error) {
	if t.OwnerUserID == sc.actor {
		return true, nil
	}
	a, err := sc.l.Account(ctx, t.AccountID)
	return err == nil && a.OwnerUserID == sc.actor, err
}

// row checks in against the rules and builds the row; before is the current row on update (nil on create).
// Id, Transfer link and stamps are left to the caller.
func (s *Service) row(ctx context.Context, sc scope, in TransactionInput, before *store.TransactionRow) (store.TransactionRow, error) {
	var r store.TransactionRow
	switch {
	case in.Amount.Minor() == 0:
		return r, invalid("amount: must not be zero")
	case in.Amount.TooLarge():
		return r, errTooLarge
	case !in.Date.valid():
		return r, invalid("date")
	case !validText(in.Description, 500):
		return r, invalid("description")
	case !validText(in.Note, 2000):
		return r, invalid("note")
	}
	tags, err := cleanTags(in.Tags)
	if err != nil {
		return r, err
	}
	// the Account: an unchanged one is not re-checked (a Member may edit a Shared line on another's Account)
	var acc store.AccountRow
	if before != nil && in.AccountID == before.AccountID {
		acc, err = sc.l.Account(ctx, in.AccountID)
	} else {
		acc, err = sc.account(ctx, in.AccountID, false)
		if err == nil && acc.Archived {
			err = conflict("the account is archived")
		}
	}
	if err != nil {
		return r, notFound(err)
	}
	if in.Amount.Currency().Code() != acc.Currency {
		return r, ErrCurrencyMismatch
	}
	// Household and owner
	household, shared := in.HouseholdID, in.Shared != nil && *in.Shared
	if before != nil {
		if household == "" {
			household = before.HouseholdID
		}
		if in.Shared == nil {
			shared = before.OwnerUserID == ""
		}
	}
	if household != "" {
		// a former Member still edits their own private lines recorded there, but shares nothing with it any more
		if err := sc.member(household); err != nil && (before == nil || shared || household != before.HouseholdID) {
			return r, err
		}
	}
	if acc.HouseholdID != "" {
		if in.HouseholdID != "" && in.HouseholdID != acc.HouseholdID {
			return r, invalid("householdId: a joint account's lines belong to its household")
		}
		if in.Shared != nil && !*in.Shared {
			return r, invalid("shared: every line on a joint account is shared")
		}
		household, shared = acc.HouseholdID, true
	}
	if shared && household == "" {
		return r, invalid("shared: a shared line needs a household")
	}
	owner := ""
	if !shared {
		owner = sc.actor
		if before != nil && before.OwnerUserID != "" {
			owner = before.OwnerUserID
		}
	}
	charge, err := personalCharge(ctx, sc, in, before, acc)
	if err != nil {
		return r, err
	}
	if before != nil && (shared != (before.OwnerUserID == "") || household != before.HouseholdID || acc.ID != before.AccountID) {
		owns, err := ownsLine(ctx, sc, *before)
		if err != nil {
			return r, err
		}
		if !owns {
			return r, ErrForbidden
		}
	}
	if in.CategoryID != "" {
		c, err := sc.category(ctx, in.CategoryID)
		if err != nil {
			return r, err
		}
		if c.HouseholdID != household || (household == "" && c.OwnerUserID != owner) {
			return r, invalid("categoryId: not a category of this line's household (or personal set)")
		}
	}
	// a typed category is the User's, and so is the one an automatic path gave once they save the line with it: they saw it
	source := ""
	if in.CategoryID != "" {
		source = store.SourceUser
		if before != nil && before.CategoryID == in.CategoryID && before.CategorySource == store.SourceRule {
			source = before.CategorySource
		}
	}
	return store.TransactionRow{AccountID: acc.ID, AmountMinor: in.Amount.Minor(), Currency: acc.Currency,
		Date: string(in.Date), Description: in.Description, HouseholdID: household, OwnerUserID: owner,
		ChargedUserID: charge, CategoryID: in.CategoryID, CategorySource: source, MerchantKey: merchant.Key(in.Description),
		Note: in.Note, Tags: tags}, nil
}

// personalCharge is the line's Personal charge after in (see TransactionInput), checked only when it changes.
func personalCharge(ctx context.Context, sc scope, in TransactionInput, before *store.TransactionRow, acc store.AccountRow) (string, error) {
	prev := ""
	if before != nil {
		prev = before.ChargedUserID
	}
	if in.PersonalChargeUserID == nil || *in.PersonalChargeUserID == prev {
		return prev, nil
	}
	charge := *in.PersonalChargeUserID
	admin := acc.HouseholdID != "" && sc.roles[acc.HouseholdID] == RoleAdmin
	switch {
	case charge == "" && !admin:
		return "", ErrForbidden
	case charge == "":
		return "", nil
	case acc.HouseholdID == "":
		return "", invalid("personalChargeUserId: only on a joint account")
	case !admin && (prev != "" || before != nil && before.CreatedBy != sc.actor):
		return "", ErrForbidden
	}
	if _, err := sc.l.Member(ctx, acc.HouseholdID, charge); err != nil {
		return "", invalid("personalChargeUserId: not a member of the household")
	}
	return charge, nil
}

// Record records a Transaction on an Account actor can see. Its amount must be in the Account's currency
// (ErrCurrencyMismatch); an archived Account takes no new line (ErrConflict).
func (s *Service) Record(ctx context.Context, actor string, in TransactionInput) (Transaction, error) {
	var row store.TransactionRow
	replayed := false
	err := s.write(ctx, actor, func(sc scope) error {
		id, err := recorded(ctx, sc, in.IdempotencyKey, "transaction", in)
		if err != nil {
			return err
		}
		if replayed = id != ""; replayed {
			row, err = sc.line(ctx, id, false)
			return gone(err)
		}
		if row, err = s.row(ctx, sc, in, nil); err != nil {
			return err
		}
		now := s.now().Unix()
		row.ID, row.CreatedBy, row.CreatedAt, row.UpdatedAt = newID(), actor, now, now
		rules := newRuleBook(sc.l)
		// a line the User typed as private keeps its privacy: the rules that would share it are passed over (issue #148)
		rules.skipSharing = in.Shared != nil && !*in.Shared
		rule, err := rules.pick(ctx, row) // only fills an empty category
		if err != nil {
			return err
		}
		if rule != nil {
			applyRule(sc.roles, actor, &row, rule)
		}
		if err := sc.l.InsertTransaction(ctx, row); err != nil {
			return err
		}
		if err := s.audit(ctx, sc, "transaction", row.ID, "create", nil, lineSnap(row)); err != nil {
			return err
		}
		if err := keep(ctx, sc, in.IdempotencyKey, "transaction", in, row.ID, now); err != nil {
			return err
		}
		if rule != nil && rule.ChargeID != "" {
			_, err = s.settleDue(ctx, sc, row, rule.ChargeID)
		}
		return err
	})
	if err == nil && !replayed {
		s.settleQuietly(ctx, actor, &row)
	}
	return transactionOf(row), err
}

// Transaction is one Transaction actor can see (not deleted).
func (s *Service) Transaction(ctx context.Context, actor, id string) (Transaction, error) {
	var r store.TransactionRow
	err := s.read(ctx, actor, func(sc scope) error {
		var err error
		r, err = sc.line(ctx, id, false)
		return err
	})
	t := transactionOf(r)
	if err == nil {
		// a detail, best effort: a read of the line never fails because of it
		_ = s.read(ctx, actor, func(sc scope) error {
			if d, derr := sc.l.TransactionDetails(ctx, r.ID); derr == nil {
				t.BankDescription = d.OriginalDescription
			}
			return nil
		})
	}
	return t, err
}

// Update replaces a Transaction actor can see (see TransactionInput for what only the owner may change).
// Transfer legs cannot be edited (ErrConflict): delete the Transfer and record it again.
func (s *Service) Update(ctx context.Context, actor, id string, in TransactionInput) (Transaction, error) {
	var row store.TransactionRow
	err := s.write(ctx, actor, func(sc scope) error {
		before, err := sc.line(ctx, id, false)
		if err != nil {
			return err
		}
		if before.TransferID != "" {
			return conflict("a transfer leg cannot be edited: delete the transfer and record it again")
		}
		if row, err = s.row(ctx, sc, in, &before); err != nil {
			return err
		}
		row.ID, row.CreatedBy, row.CreatedAt, row.UpdatedAt = before.ID, before.CreatedBy, before.CreatedAt, s.now().Unix()
		if row.Description == before.Description {
			row.MerchantKey = before.MerchantKey // may come from the Connector's merchant name
		} else {
			name := ""
			if d, err := sc.l.TransactionDetails(ctx, before.ID); err == nil {
				name = d.MerchantName // the Connector's merchant name still decides the key of an imported line
			} else if !errors.Is(err, store.ErrNotFound) {
				return err
			}
			row.MerchantKey = merchant.KeyFor(row.Description, name)
		}
		if err := sc.l.UpdateTransaction(ctx, row); err != nil {
			return err
		}
		// a category the User takes away must not come back on its own; one they choose settles the matter
		if (row.CategoryID == "") != (before.CategoryID == "") {
			if err := sc.l.SetHandsOff(ctx, id, row.CategoryID == ""); err != nil {
				return err
			}
		}
		if err := s.dropStaleSharing(ctx, sc, before, row); err != nil {
			return err
		}
		// an edit that means the line no longer proves its Settlement drops the link (#150)
		if err := s.dropStaleSettlementLink(ctx, sc, row); err != nil {
			return err
		}
		return s.audit(ctx, sc, "transaction", id, "update", lineSnap(before), lineSnap(row))
	})
	return transactionOf(row), err
}

// Delete soft-deletes a Transaction actor can see: it leaves every list but keeps its History. Deleting a
// Transfer leg deletes both legs, and needs every leg visible (ErrForbidden otherwise).
func (s *Service) Delete(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		t, err := sc.line(ctx, id, false)
		if err != nil {
			return err
		}
		rows := []store.TransactionRow{t}
		if t.TransferID != "" {
			legs, err := sc.l.TransferLegs(ctx, t.TransferID)
			if err != nil {
				return err
			}
			rows = rows[:0]
			for _, leg := range legs {
				if _, err := sc.line(ctx, leg.ID, true); err != nil {
					return ErrForbidden
				}
				rows = append(rows, leg)
			}
		}
		now := s.now().Unix()
		for _, before := range rows {
			if before.DeletedAt != 0 {
				continue
			}
			after := before
			after.DeletedAt, after.UpdatedAt = now, now
			if err := sc.l.UpdateTransaction(ctx, after); err != nil {
				return err
			}
			if err := s.audit(ctx, sc, "transaction", after.ID, "delete", lineSnap(before), lineSnap(after)); err != nil {
				return err
			}
		}
		return nil
	})
}

// query turns f into the store filter for sc (ErrNotFound for an Account or Household the actor cannot see).
func query(ctx context.Context, sc scope, f Filter) (store.TransactionFilter, error) {
	q := sc.filter()
	q.AccountID, q.HouseholdID, q.CategoryID, q.From, q.To = f.AccountID, f.HouseholdID, f.CategoryID, string(f.From), string(f.To)
	q.MerchantKey, q.Uncategorised = f.MerchantKey, f.Uncategorised
	q.Sign, q.ExcludeTransfers = string(f.Sign), f.ExcludeTransfers
	if len(f.Search) > 200 || len(f.Tag) > 200 {
		return q, invalid("q")
	}
	q.Search, q.SearchMinor, q.Tag = f.Search, searchedAmount(f.Search), f.Tag
	switch f.Owner {
	case "":
	case OwnerMine:
		q.SharedHouseholdIDs, q.ChargedHouseholdIDs = nil, sc.householdIDs()
	case OwnerShared:
		q.SharedOnly = true
	default:
		return q, invalid("owner")
	}
	if f.Sign != "" && f.Sign != SignIn && f.Sign != SignOut {
		return q, invalid("sign")
	}
	if (f.From != "" && !f.From.valid()) || (f.To != "" && !f.To.valid()) {
		return q, invalid("date range")
	}
	if f.AccountID != "" {
		if _, err := sc.account(ctx, f.AccountID, false); err != nil {
			return q, err
		}
	}
	if f.HouseholdID != "" {
		if err := sc.member(f.HouseholdID); err != nil {
			return q, err
		}
	}
	if f.CategoryID != "" {
		if _, err := sc.category(ctx, f.CategoryID); err != nil {
			return q, err
		}
	}
	return q, nil
}

// Transactions lists the Transactions actor can see that match f, newest first (date, then id).
func (s *Service) Transactions(ctx context.Context, actor string, f Filter) (Page, error) {
	limit := f.Limit
	switch {
	case limit <= 0:
		limit = 50
	case limit > 200:
		limit = 200
	}
	var p Page
	err := s.read(ctx, actor, func(sc scope) error {
		q, err := query(ctx, sc, f)
		if err != nil {
			return err
		}
		if f.Cursor != "" {
			raw, err := base64.RawURLEncoding.DecodeString(f.Cursor)
			d, id, ok := strings.Cut(string(raw), "|")
			if err != nil || !ok || !Date(d).valid() || id == "" {
				return invalid("cursor")
			}
			q.AfterDate, q.AfterID = d, id
		}
		q.Limit = limit + 1 // one more tells whether there is a next page
		rows, err := sc.l.Transactions(ctx, q)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[limit-1]
			p.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(last.Date + "|" + last.ID))
		}
		p.Transactions = make([]Transaction, 0, len(rows))
		for _, r := range rows {
			p.Transactions = append(p.Transactions, transactionOf(r))
		}
		return nil
	})
	return p, err
}

var amountPattern = regexp.MustCompile(`^[0-9]{1,12}([.,][0-9]{2})$`)

// searchedAmount is the amount a search reads as ("84.20", "84,20"), in minor units of a currency with two decimals.
func searchedAmount(q string) *int64 {
	q = strings.TrimSpace(q)
	if !amountPattern.MatchString(q) {
		return nil
	}
	n, err := strconv.ParseInt(q[:len(q)-3]+q[len(q)-2:], 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

// Tags lists the tags of the lines actor can see (of one Household with householdID), the most used first.
func (s *Service) Tags(ctx context.Context, actor, householdID string) ([]string, error) {
	out := []string{}
	err := s.read(ctx, actor, func(sc scope) error {
		q, err := query(ctx, sc, Filter{HouseholdID: householdID})
		if err != nil {
			return err
		}
		n, err := sc.l.Tags(ctx, q)
		for t := range n {
			out = append(out, t)
		}
		sort.Slice(out, func(i, j int) bool {
			if n[out[i]] != n[out[j]] {
				return n[out[i]] > n[out[j]]
			}
			return out[i] < out[j]
		})
		return err
	})
	return out, err
}
