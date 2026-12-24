package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/Rombond/budgestify/backend/internal/matching"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/schedule"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Recurring charges and their Due items (ADR 0005). A Recurring charge is owned like a Transaction: by its
// User, or Shared with a Household (always Shared on a joint Account). Due items are computed from its
// schedule.Rule; only a match or a skip is stored, and a stored match counts only while its Transaction is
// matchable to the charge (see matchable).

// Defaults and limits.
const (
	DefaultGraceDays = 3
	MaxGraceDays     = 90
	// MaxDueWindowDays caps a Due item listing's window (inclusive days).
	MaxDueWindowDays = 400
	// MaxCharges caps the live Recurring charges of one owner: a User's own, or a Household's Shared ones.
	MaxCharges = 1000
	// MaxDueItems caps one Due item listing (ErrTooManyItems beyond).
	MaxDueItems    = 5000
	maxSuggestions = 10
)

// RecurringCharge is a planned movement that repeats. Amount is non-zero, negative for spending; with an
// Account it is in the Account's currency. OwnerUserID "" means Shared (owned by HouseholdID).
type RecurringCharge struct {
	ID            string
	HouseholdID   string
	OwnerUserID   string
	Name          string
	Amount        money.Amount
	CurrentAmount money.Amount // the one in force today; Amount is the last one planned
	// Amounts is the history of Amount, oldest first; empty when it never changed (ADR 0005 addendum).
	Amounts []ChargeAmount
	// AmountVaries: an estimate. PriceChange: what it now really costs, set on reads (nil for none).
	AmountVaries bool
	// SetAside: put aside a little every month (ADR 0006), else it counts whole in the month it falls due.
	SetAside    bool
	PriceChange *PriceChange
	AccountID   string
	CategoryID  string
	Rule        schedule.Rule
	// ProvisionFrom: finite charges provision their first Due item from this date's month (nil: the period rule).
	ProvisionFrom *schedule.Date
	GraceDays     int
	Archived      bool
	CreatedBy     string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ChargeAmount is what a charge amounts to from a civil date on ("" for the beginning).
type ChargeAmount struct {
	From   Date
	Amount money.Amount
}

// RecurringChargeInput creates or replaces a Recurring charge. HouseholdID and Shared work as on
// TransactionInput ("" / nil keep the current values on update; a joint Account forces its Household and
// Shared). GraceDays and Archived nil are their defaults (3, false) on create and unchanged on update. Only the
// charge's owner, or its creator for a Shared one, may change Shared, the Household or the Account
// (ErrForbidden otherwise). An owner holds at most MaxCharges charges (ErrConflict).
type RecurringChargeInput struct {
	HouseholdID string
	Shared      *bool
	Name        string
	Amount      money.Amount
	// AmountFrom is the date a changed Amount applies from, on update: "" is today. One not after the charge's start
	// applies to its whole life (a correction).
	AmountFrom Date
	// AmountVaries nil is unchanged on update, false on create.
	AmountVaries *bool
	// SetAside as AmountVaries.
	SetAside   *bool
	AccountID  string
	CategoryID string
	Rule       schedule.Rule
	// ProvisionFrom: optional, 1900-2200 and not after the first Due item; nil clears it (a replace).
	ProvisionFrom *schedule.Date
	GraceDays     *int
	Archived      *bool
}

// DueState is where a Due item stands, relative to today.
type DueState string

// Due item states.
const (
	Upcoming DueState = "upcoming" // its date is after today
	Due      DueState = "due"      // its date has come, its grace period runs
	Overdue  DueState = "overdue"  // its grace period has passed with no match
	Matched  DueState = "matched"  // a Transaction settles it
	Skipped  DueState = "skipped"  // marked as not happening
)

// DueItem is one occurrence of a Recurring charge. GraceEnd is the last day of its grace period. TransactionID
// is set only when Matched.
type DueItem struct {
	ChargeID      string
	ChargeName    string
	Amount        money.Amount
	Date          Date
	GraceEnd      Date
	State         DueState
	TransactionID string
	SharedWith    string // the Household of a Shared charge, "" for a personal one
}

// DueFilter selects the Due items whose date or grace period meets [From, To] (inclusive, at most
// MaxDueWindowDays), optionally of one Household or one charge. Archived charges are left out unless ChargeID
// names one.
type DueFilter struct {
	From, To    Date
	HouseholdID string
	ChargeID    string
}

// Suggestion is a Transaction that might settle a Due item, with its score (1..matching.MaxScore).
type Suggestion struct {
	Transaction Transaction
	Score       int
}

var unitNames = map[schedule.Unit]string{schedule.Days: "day", schedule.Weeks: "week", schedule.Months: "month", schedule.Years: "year"}
var dayModeNames = map[schedule.DayMode]string{schedule.FixedDay: "fixed", schedule.LastDay: "last_day", schedule.LastBusinessDay: "last_business_day"}

// UnitName is the stable name of a schedule unit ("" for unknown).
func UnitName(u schedule.Unit) string { return unitNames[u] }

// DayModeName is the stable name of a day mode ("" for unknown).
func DayModeName(m schedule.DayMode) string { return dayModeNames[m] }

// UnitByName is the unit of a stable name (0, invalid, for unknown).
func UnitByName(s string) schedule.Unit {
	for u, n := range unitNames {
		if n == s {
			return u
		}
	}
	return 0
}

// DayModeByName is the day mode of a stable name (-1, invalid, for unknown).
func DayModeByName(s string) schedule.DayMode {
	for m, n := range dayModeNames {
		if n == s {
			return m
		}
	}
	return -1
}

func dateOf(d schedule.Date) Date        { return Date(d.String()) }
func civil(d Date) (schedule.Date, bool) { return schedule.ParseDate(string(d)) }

// today is the civil date in a charge's Household, or in the personal tree.
func (sc scope) today(householdID string) schedule.Date {
	d, _ := schedule.ParseDate(sc.clock.in(householdID))
	return d
}

func ruleEnd(r schedule.Rule) string {
	if r.End == nil {
		return ""
	}
	return r.End.String()
}

func ruleOf(r store.RecurringChargeRow) schedule.Rule {
	start, _ := schedule.ParseDate(r.StartDate)
	rule := schedule.Rule{Every: r.Every, Unit: UnitByName(r.Unit), Anchor: start, DayMode: DayModeByName(r.DayMode), Count: r.Count}
	if end, ok := schedule.ParseDate(r.EndDate); ok {
		rule.End = &end
	}
	return rule
}

// MonthlySetAside is what to put aside every month for a charge set aside: its current amount over the months between
// two Due items. nil when it is not set aside, is due every month or more often, or ends (its share then depends on the month).
func (c RecurringCharge) MonthlySetAside() (*money.Amount, error) {
	months := c.Rule.Every
	switch c.Rule.Unit {
	case schedule.Months:
	case schedule.Years:
		months *= 12
	default:
		return nil, nil
	}
	if !c.SetAside || months < 2 || c.Rule.End != nil || c.Rule.Count != 0 {
		return nil, nil
	}
	a, err := money.MulRatio(c.CurrentAmount, 1, int64(months))
	return &a, err
}

// provisionOf is the row's ProvisionFrom, nil when none.
func provisionOf(r store.RecurringChargeRow) *schedule.Date {
	if d, ok := schedule.ParseDate(r.ProvisionFrom); ok {
		return &d
	}
	return nil
}

// chargeOf is a stored charge as of the civil date today.
func chargeOf(r store.RecurringChargeRow, today string) RecurringCharge {
	amt, _ := money.New(r.AmountMinor, r.Currency) // validated on write
	current, _ := money.New(r.AmountOn(today), r.Currency)
	var hist []ChargeAmount
	for _, x := range r.Amounts {
		a, _ := money.New(x.Minor, r.Currency)
		hist = append(hist, ChargeAmount{From: Date(x.From), Amount: a})
	}
	return RecurringCharge{Amounts: hist, AmountVaries: r.AmountVaries, SetAside: r.SetAside, ID: r.ID, HouseholdID: r.HouseholdID, OwnerUserID: r.OwnerUserID, Name: r.Name, Amount: amt, CurrentAmount: current,
		AccountID: r.AccountID, CategoryID: r.CategoryID, Rule: ruleOf(r), ProvisionFrom: provisionOf(r), GraceDays: r.GraceDays, Archived: r.Archived,
		CreatedBy: r.CreatedBy, CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(r.UpdatedAt, 0).UTC()}
}

// ownedLike: the line is owned as the charge is. A private charge takes its owner's own lines (whatever their
// Household); a Shared charge takes the Shared lines of its Household. Whoever sees the charge sees the line.
func ownedLike(t store.TransactionRow, c store.RecurringChargeRow) bool {
	if c.OwnerUserID != "" {
		return t.OwnerUserID == c.OwnerUserID
	}
	return t.OwnerUserID == "" && t.HouseholdID == c.HouseholdID
}

// matchable is the one rule for a Transaction settling a Due item of c, checked when matching and again at
// every read (a stored match failing it counts as no match): the line exists, is not deleted, is not a
// Transfer leg, is owned like c, is in c's currency and has c's sign.
func matchable(t store.TransactionRow, c store.RecurringChargeRow) bool {
	return t.ID != "" && t.DeletedAt == 0 && t.TransferID == "" && ownedLike(t, c) && t.Currency == c.Currency &&
		t.AmountMinor != 0 && (t.AmountMinor < 0) == (c.AmountMinor < 0)
}

// matched: the stored row holds a match that still counts.
func matched(d *store.DueItemRow, c store.RecurringChargeRow) bool {
	return d != nil && d.TransactionID != "" && matchable(d.Tx, c)
}

func chargeFilter(sc scope) store.ChargeFilter {
	return store.ChargeFilter{OwnerUserID: sc.actor, SharedHouseholdIDs: sc.householdIDs()}
}

// charge reads a Recurring charge the actor can see (deleted ones only withDeleted).
func (sc scope) charge(ctx context.Context, id string, withDeleted bool) (store.RecurringChargeRow, error) {
	c, err := sc.l.RecurringCharge(ctx, id)
	switch {
	case err != nil:
		return c, notFound(err)
	case c.DeletedAt != 0 && !withDeleted, !sc.seesLine(c.OwnerUserID, c.HouseholdID):
		return c, ErrNotFound
	}
	return c, nil
}

// chargeRow checks in against the rules and builds the row; before is the current row on update (nil on create).
func (s *Service) chargeRow(ctx context.Context, sc scope, in RecurringChargeInput, before *store.RecurringChargeRow) (store.RecurringChargeRow, error) {
	var r store.RecurringChargeRow
	name := strings.TrimSpace(in.Name)
	grace, archived, varies, aside := DefaultGraceDays, false, false, false
	if before != nil {
		grace, archived, varies, aside = before.GraceDays, before.Archived, before.AmountVaries, before.SetAside
	}
	if in.SetAside != nil {
		aside = *in.SetAside
	}
	if in.AmountVaries != nil {
		varies = *in.AmountVaries
	}
	if in.GraceDays != nil {
		grace = *in.GraceDays
	}
	if in.Archived != nil {
		archived = *in.Archived
	}
	switch {
	case name == "" || !validText(name, 191):
		return r, invalid("name")
	case in.Amount.Minor() == 0:
		return r, invalid("amount: must not be zero")
	case in.Amount.TooLarge():
		return r, errTooLarge
	case grace < 0 || grace > MaxGraceDays:
		return r, invalid("graceDays: between 0 and 90")
	}
	if err := schedule.Validate(in.Rule); err != nil {
		return r, invalid("schedule: %s", strings.TrimPrefix(err.Error(), "schedule: "))
	}
	household, shared := in.HouseholdID, in.Shared != nil && *in.Shared
	if before != nil {
		if household == "" {
			household = before.HouseholdID
		}
		if in.Shared == nil {
			shared = before.OwnerUserID == ""
		}
	}
	if in.AccountID != "" {
		var acc store.AccountRow
		var err error
		if before != nil && in.AccountID == before.AccountID {
			acc, err = sc.l.Account(ctx, in.AccountID)
		} else if acc, err = sc.account(ctx, in.AccountID, false); err == nil && acc.Archived {
			err = conflict("the account is archived")
		}
		if err != nil {
			return r, notFound(err)
		}
		if in.Amount.Currency().Code() != acc.Currency {
			return r, ErrCurrencyMismatch
		}
		if acc.HouseholdID != "" {
			if in.HouseholdID != "" && in.HouseholdID != acc.HouseholdID {
				return r, invalid("householdId: a joint account's charges belong to its household")
			}
			if in.Shared != nil && !*in.Shared {
				return r, invalid("shared: every charge on a joint account is shared")
			}
			household, shared = acc.HouseholdID, true
		}
	}
	if household != "" {
		// as for lines: a former Member only keeps their own private charges
		if err := sc.member(household); err != nil && (before == nil || shared || household != before.HouseholdID) {
			return r, err
		}
	}
	if shared && household == "" {
		return r, invalid("shared: a shared charge needs a household")
	}
	owner := ""
	if !shared {
		owner = sc.actor
		if before != nil && before.OwnerUserID != "" {
			owner = before.OwnerUserID
		}
	}
	if before != nil && (shared != (before.OwnerUserID == "") || household != before.HouseholdID || in.AccountID != before.AccountID) &&
		before.OwnerUserID != sc.actor && before.CreatedBy != sc.actor {
		return r, ErrForbidden
	}
	if in.CategoryID != "" {
		c, err := sc.category(ctx, in.CategoryID)
		if err != nil {
			return r, err
		}
		if c.HouseholdID != household || (household == "" && c.OwnerUserID != owner) {
			return r, invalid("categoryId: not a category of this charge's household (or personal set)")
		}
	}
	if before == nil || owner != before.OwnerUserID || (owner == "" && household != before.HouseholdID) {
		n, err := sc.l.CountRecurringCharges(ctx, owner, household)
		if err != nil {
			return r, err
		}
		if n >= MaxCharges {
			return r, conflict("too many recurring charges (at most 1000)")
		}
	}
	rule := in.Rule
	provisionFrom := ""
	if in.ProvisionFrom != nil {
		pf := *in.ProvisionFrom
		if !pf.Valid() || pf.Year < schedule.MinYear || pf.Year > schedule.MaxYear {
			return r, invalid("provisionFrom: a date in 1900 to 2200")
		}
		if first, ok, err := schedule.First(rule); err != nil {
			return r, invalid("schedule: %s", strings.TrimPrefix(err.Error(), "schedule: "))
		} else if ok && first.Before(pf) {
			return r, invalid("provisionFrom: not after the first due date")
		}
		provisionFrom = pf.String()
	}
	return store.RecurringChargeRow{AmountVaries: varies, SetAside: aside, ProvisionFrom: provisionFrom, HouseholdID: household, OwnerUserID: owner, Name: name, AmountMinor: in.Amount.Minor(),
		Currency: in.Amount.Currency().Code(), AccountID: in.AccountID, CategoryID: in.CategoryID, Every: rule.Every,
		Unit: unitNames[rule.Unit], DayMode: dayModeNames[rule.DayMode], StartDate: rule.Anchor.String(),
		EndDate: ruleEnd(rule), Count: rule.Count, GraceDays: grace, Archived: archived}, nil
}

// CreateRecurringCharge creates a Recurring charge.
func (s *Service) CreateRecurringCharge(ctx context.Context, actor string, in RecurringChargeInput) (RecurringCharge, error) {
	var out RecurringCharge
	err := s.write(ctx, actor, func(sc scope) error {
		row, err := s.insertCharge(ctx, sc, actor, in)
		out = chargeOf(row, sc.clock.in(row.HouseholdID))
		return err
	})
	if err == nil {
		s.settleQuietly(ctx, actor, nil) // it may be paid already
	}
	return out, err
}

// insertCharge is CreateRecurringCharge inside a write scope.
func (s *Service) insertCharge(ctx context.Context, sc scope, actor string, in RecurringChargeInput) (store.RecurringChargeRow, error) {
	row, err := s.chargeRow(ctx, sc, in, nil)
	if err != nil {
		return row, err
	}
	now := s.now().Unix()
	row.ID, row.CreatedBy, row.CreatedAt, row.UpdatedAt = newID(), actor, now, now
	if err := sc.l.InsertRecurringCharge(ctx, row); err != nil {
		return row, err
	}
	return row, s.audit(ctx, sc, "recurring_charge", row.ID, "create", nil, chargeSnap(row))
}

// RecurringCharge is one Recurring charge actor can see (not deleted).
func (s *Service) RecurringCharge(ctx context.Context, actor, id string) (RecurringCharge, error) {
	var out RecurringCharge
	err := s.read(ctx, actor, func(sc scope) error {
		r, err := sc.charge(ctx, id, false)
		if err != nil {
			return err
		}
		items, err := sc.l.AllDueItems(ctx, id)
		out = chargeOf(r, sc.clock.in(r.HouseholdID))
		out.PriceChange = priceChange(r, items, sc.clock.local(r.HouseholdID))
		return err
	})
	return out, err
}

// RecurringCharges lists the Recurring charges actor can see, by name; householdID keeps one Household's
// (ErrNotFound for a Household the actor is not a Member of), archived ones only withArchived.
func (s *Service) RecurringCharges(ctx context.Context, actor, householdID string, withArchived bool) ([]RecurringCharge, error) {
	out := []RecurringCharge{}
	err := s.read(ctx, actor, func(sc scope) error {
		if householdID != "" {
			if err := sc.member(householdID); err != nil {
				return err
			}
		}
		f := chargeFilter(sc)
		f.HouseholdID = householdID
		rows, err := sc.l.RecurringCharges(ctx, f)
		for _, r := range rows {
			if withArchived || !r.Archived {
				out = append(out, chargeOf(r, sc.clock.in(r.HouseholdID)))
			}
		}
		if err != nil {
			return err
		}
		return s.withPriceChanges(ctx, sc, f, rows, out)
	})
	return out, err
}

// amountsAfter is the history of a charge whose amount becomes after's from a civil date on. Nothing is kept when the
// amount now applies to its whole life, or no longer compares with the old ones (another currency or direction).
func amountsAfter(before, after store.RecurringChargeRow, from string) []store.ChargeAmountRow {
	if before.Currency != after.Currency || (before.AmountMinor < 0) != (after.AmountMinor < 0) {
		return nil
	}
	if before.AmountMinor == after.AmountMinor {
		return before.Amounts
	}
	if from <= after.StartDate {
		return nil
	}
	hist := before.Amounts
	if len(hist) == 0 {
		hist = []store.ChargeAmountRow{{Minor: before.AmountMinor}}
	}
	var out []store.ChargeAmountRow
	for _, a := range hist {
		if a.From < from {
			out = append(out, a)
		}
	}
	if out[len(out)-1].Minor != after.AmountMinor {
		out = append(out, store.ChargeAmountRow{From: from, Minor: after.AmountMinor})
	}
	if len(out) == 1 {
		return nil
	}
	return out
}

// UpdateRecurringCharge replaces a Recurring charge actor can see (any Member may edit a Shared one). Stored
// Due items whose date is no longer an occurrence, and matches no longer matchable (the owner, Household,
// currency or sign changed), are dropped and audited as unmatch/unskip.
func (s *Service) UpdateRecurringCharge(ctx context.Context, actor, id string, in RecurringChargeInput) (RecurringCharge, error) {
	var row store.RecurringChargeRow
	var out RecurringCharge
	err := s.write(ctx, actor, func(sc scope) error {
		before, err := sc.charge(ctx, id, false)
		if err != nil {
			return err
		}
		if row, err = s.chargeRow(ctx, sc, in, &before); err != nil {
			return err
		}
		row.ID, row.CreatedBy, row.CreatedAt, row.UpdatedAt = before.ID, before.CreatedBy, before.CreatedAt, s.now().Unix()
		from := in.AmountFrom
		if from == "" {
			from = Date(sc.clock.in(row.HouseholdID))
		} else if !from.valid() {
			return invalid("amountFrom")
		}
		row.Amounts = amountsAfter(before, row, string(from))
		out = chargeOf(row, sc.clock.in(row.HouseholdID))
		if err := sc.l.UpdateRecurringCharge(ctx, row); err != nil {
			return err
		}
		if err := sc.l.SetChargeAmounts(ctx, id, row.Amounts); err != nil {
			return err
		}
		if err := s.audit(ctx, sc, "recurring_charge", id, "update", chargeSnap(before), chargeSnap(row)); err != nil {
			return err
		}
		stored, err := sc.l.AllDueItems(ctx, id)
		if err != nil {
			return err
		}
		rule := ruleOf(row)
		for _, d := range stored {
			if isOccurrence(rule, d.Date) && (d.Skipped || matchable(d.Tx, row)) {
				continue
			}
			if err := s.dropDue(ctx, sc, before, d); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.settleQuietly(ctx, actor, nil)
	}
	return out, err
}

// dropDue removes a stored Due item and audits it against c, the charge as it was when the row was stored.
func (s *Service) dropDue(ctx context.Context, sc scope, c store.RecurringChargeRow, d store.DueItemRow) error {
	if err := sc.l.DeleteDueItem(ctx, d.ChargeID, d.Date); err != nil {
		return err
	}
	action := "unmatch"
	if d.Skipped {
		action = "unskip"
	}
	return s.audit(ctx, sc, "recurring_charge", c.ID, action, dueSnap(c, d), nil)
}

// DeleteRecurringCharge soft-deletes a Recurring charge actor can see; its History stays. Its stored Due items
// are removed (each audited), so their Transactions can settle other Due items.
func (s *Service) DeleteRecurringCharge(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		before, err := sc.charge(ctx, id, false)
		if err != nil {
			return err
		}
		stored, err := sc.l.AllDueItems(ctx, id)
		if err != nil {
			return err
		}
		for _, d := range stored {
			if err := s.dropDue(ctx, sc, before, d); err != nil {
				return err
			}
		}
		after := before
		after.DeletedAt, after.UpdatedAt = s.now().Unix(), s.now().Unix()
		if err := sc.l.UpdateRecurringCharge(ctx, after); err != nil {
			return err
		}
		return s.audit(ctx, sc, "recurring_charge", id, "delete", chargeSnap(before), chargeSnap(after))
	})
}

// uncategoriseCharges clears a category from its live charges, each with an audit row (DeleteCategory).
func (s *Service) uncategoriseCharges(ctx context.Context, sc scope, categoryID string) error {
	charges, err := sc.l.RecurringChargesInCategory(ctx, categoryID)
	if err != nil {
		return err
	}
	for _, before := range charges {
		after := before
		after.CategoryID, after.UpdatedAt = "", s.now().Unix()
		if err := sc.l.UpdateRecurringCharge(ctx, after); err != nil {
			return err
		}
		if err := s.audit(ctx, sc, "recurring_charge", after.ID, "update", chargeSnap(before), chargeSnap(after)); err != nil {
			return err
		}
	}
	return nil
}

// RecurringChargeHistory is the audit trail of a Recurring charge (deleted ones included), newest first: its
// changes and the matches and skips of its Due items. Snapshots are filtered as in TransactionHistory.
func (s *Service) RecurringChargeHistory(ctx context.Context, actor, id string) ([]AuditEntry, error) {
	var out []AuditEntry
	err := s.read(ctx, actor, func(sc scope) error {
		rows, err := sc.l.Audit(ctx, "recurring_charge", id)
		if err != nil {
			return err
		}
		visible := func(raw json.RawMessage) json.RawMessage {
			var v struct {
				OwnerUserID string `json:"ownerUserId"`
				HouseholdID string `json:"householdId"`
			}
			if raw == nil || json.Unmarshal(raw, &v) != nil || !sc.seesLine(v.OwnerUserID, v.HouseholdID) {
				return nil
			}
			return raw
		}
		for _, r := range rows {
			e := entryOf(r)
			e.Before, e.After = visible(e.Before), visible(e.After)
			if e.Before != nil || e.After != nil {
				out = append(out, e)
			}
		}
		if len(out) == 0 {
			return ErrNotFound
		}
		return nil
	})
	return out, err
}

// --- Due items

func isOccurrence(r schedule.Rule, date string) bool {
	d, ok := schedule.ParseDate(date)
	if !ok {
		return false
	}
	occ, err := schedule.Occurrences(r, d, d)
	return err == nil && len(occ) == 1
}

// dueItem builds the Due item of c on d from its stored row (nil when none).
func dueItem(c store.RecurringChargeRow, d schedule.Date, stored *store.DueItemRow, now schedule.Date) DueItem {
	amt, _ := money.New(c.AmountOn(d.String()), c.Currency)
	end := d.AddDays(c.GraceDays)
	it := DueItem{ChargeID: c.ID, ChargeName: c.Name, Amount: amt, Date: dateOf(d), GraceEnd: dateOf(end)}
	if c.OwnerUserID == "" {
		it.SharedWith = c.HouseholdID
	}
	switch {
	case stored != nil && stored.Skipped:
		it.State = Skipped
	case matched(stored, c):
		it.State, it.TransactionID = Matched, stored.TransactionID
	case now.Before(d):
		it.State = Upcoming
	case !end.Before(now):
		it.State = Due
	default:
		it.State = Overdue
	}
	return it
}

// DueItems lists the Due items of the charges actor can see whose date or grace period meets f's window, by
// date then charge name. Everything is read in one read transaction.
func (s *Service) DueItems(ctx context.Context, actor string, f DueFilter) ([]DueItem, error) {
	from, ok1 := civil(f.From)
	to, ok2 := civil(f.To)
	switch {
	case !ok1 || !ok2 || to.Before(from):
		return nil, invalid("date range")
	case from.DaysUntil(to) >= MaxDueWindowDays:
		return nil, invalid("date range: at most 400 days")
	}
	out := []DueItem{}
	err := s.st.LedgerReadTx(ctx, func(l store.Ledger) error {
		sc, err := s.scopeOf(ctx, l, actor)
		if err != nil {
			return err
		}
		q := chargeFilter(sc)
		q.HouseholdID, q.ChargeID = f.HouseholdID, f.ChargeID
		switch {
		case f.ChargeID != "":
			c, err := sc.charge(ctx, f.ChargeID, false)
			if err != nil {
				return err
			}
			if f.HouseholdID != "" && c.HouseholdID != f.HouseholdID {
				return invalid("chargeId: not a charge of this household")
			}
		case f.HouseholdID != "":
			if err := sc.member(f.HouseholdID); err != nil {
				return err
			}
		}
		charges, err := l.RecurringCharges(ctx, q)
		if err != nil {
			return err
		}
		earliest := from.AddDays(-MaxGraceDays)
		stored, err := l.DueItems(ctx, q, earliest.String(), to.String())
		if err != nil {
			return err
		}
		byKey := map[string]*store.DueItemRow{}
		for i := range stored {
			byKey[stored[i].ChargeID+"|"+stored[i].Date] = &stored[i]
		}
		for _, c := range charges {
			if c.Archived && f.ChargeID == "" {
				continue
			}
			// a Due item counts while its date or its grace period meets the window
			dates, err := schedule.Occurrences(ruleOf(c), from.AddDays(-c.GraceDays), to)
			if err != nil {
				return err
			}
			if len(out)+len(dates) > MaxDueItems {
				return ErrTooManyItems
			}
			now := sc.today(c.HouseholdID)
			for _, d := range dates {
				out = append(out, dueItem(c, d, byKey[c.ID+"|"+d.String()], now))
			}
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].ChargeName < out[j].ChargeName
	})
	return out, err
}

// occurrence reads the charge and checks date is one of its occurrences (ErrNotFound otherwise), with the
// stored row if any.
func occurrence(ctx context.Context, sc scope, chargeID string, date Date) (store.RecurringChargeRow, schedule.Date, *store.DueItemRow, error) {
	c, err := sc.charge(ctx, chargeID, false)
	if err != nil {
		return c, schedule.Date{}, nil, err
	}
	d, ok := civil(date)
	if !ok || !isOccurrence(ruleOf(c), string(date)) {
		return c, d, nil, ErrNotFound
	}
	stored, err := sc.l.DueItem(ctx, chargeID, string(date))
	switch {
	case errors.Is(err, store.ErrNotFound):
		return c, d, nil, nil
	case err != nil:
		return c, d, nil, err
	}
	return c, d, &stored, nil
}

// changeDue runs fn on the Due item of chargeID on date in a write transaction, then returns its new state.
func (s *Service) changeDue(ctx context.Context, actor, chargeID string, date Date,
	fn func(sc scope, c store.RecurringChargeRow, stored *store.DueItemRow) error) (DueItem, error) {
	var it DueItem
	err := s.write(ctx, actor, func(sc scope) error {
		c, _, stored, err := occurrence(ctx, sc, chargeID, date)
		if err != nil {
			return err
		}
		if err := fn(sc, c, stored); err != nil {
			return err
		}
		_, d, stored, err := occurrence(ctx, sc, chargeID, date)
		if err == nil {
			it = dueItem(c, d, stored, sc.today(c.HouseholdID))
		}
		return err
	})
	if errors.Is(err, store.ErrConflict) {
		err = conflict("the transaction already settles another due item")
	}
	return it, err
}

func (s *Service) putDue(ctx context.Context, sc scope, c store.RecurringChargeRow, before *store.DueItemRow, after store.DueItemRow, action string) error {
	after.UpdatedBy, after.UpdatedAt = sc.actor, s.now().Unix()
	if sc.actor == ConnectorActor {
		after.UpdatedBy = "" // not a User: the History names the actor
	}
	if err := sc.l.PutDueItem(ctx, after); err != nil {
		return err
	}
	var b any
	if before != nil {
		b = dueSnap(c, *before)
	}
	return s.audit(ctx, sc, "recurring_charge", c.ID, action, b, dueSnap(c, after))
}

// MatchDueItem links a Due item to a Transaction that settles it. The Transaction must be visible
// (ErrNotFound), not a Transfer leg, owned like the charge and of its sign (ErrInvalid), in its currency
// (ErrCurrencyMismatch). A Transaction settles one Due item and a Due item has one Transaction; a skipped Due
// item takes no match (ErrConflict). Matching again with the same Transaction changes nothing. A stored link
// that no longer counts (see matchable) is replaced.
func (s *Service) MatchDueItem(ctx context.Context, actor, chargeID string, date Date, transactionID string) (DueItem, error) {
	return s.changeDue(ctx, actor, chargeID, date, func(sc scope, c store.RecurringChargeRow, stored *store.DueItemRow) error {
		t, err := sc.line(ctx, transactionID, false)
		switch {
		case err != nil:
			return err
		case t.TransferID != "":
			return invalid("transactionId: a transfer leg settles no due item")
		case !ownedLike(t, c):
			return invalid("transactionId: not a line of this charge's owner or household")
		case t.Currency != c.Currency:
			return ErrCurrencyMismatch
		case !matchable(t, c):
			return invalid("transactionId: the amount has not the charge's sign")
		}
		if stored != nil {
			switch {
			case stored.Skipped:
				return conflict("the due item is skipped")
			case matched(stored, c) && stored.TransactionID == transactionID:
				return nil
			case matched(stored, c):
				return conflict("the due item is already matched")
			}
		}
		other, err := sc.l.DueItemOfTransaction(ctx, transactionID)
		switch {
		case errors.Is(err, store.ErrNotFound):
		case err != nil:
			return err
		case other.ChargeID == chargeID && other.Date == string(date):
		default:
			oc, err := sc.l.RecurringCharge(ctx, other.ChargeID)
			if err != nil {
				return err
			}
			if oc.DeletedAt == 0 && matchable(other.Tx, oc) {
				return conflict("the transaction already settles another due item")
			}
			// a stale link on another charge: release the Transaction silently, so the actor writes nothing in a
			// History that may not be theirs (the link no longer counted there anyway)
			if err := sc.l.DeleteDueItem(ctx, other.ChargeID, other.Date); err != nil {
				return err
			}
		}
		return s.putDue(ctx, sc, c, stored, store.DueItemRow{ChargeID: chargeID, Date: string(date), TransactionID: transactionID}, "match")
	})
}

// UnmatchDueItem removes a Due item's match (ErrConflict when it has none that counts).
func (s *Service) UnmatchDueItem(ctx context.Context, actor, chargeID string, date Date) (DueItem, error) {
	return s.changeDue(ctx, actor, chargeID, date, func(sc scope, c store.RecurringChargeRow, stored *store.DueItemRow) error {
		if !matched(stored, c) {
			return conflict("the due item is not matched")
		}
		if err := sc.l.SetNoMatch(ctx, stored.TransactionID); err != nil { // or the next automatic pass matches it again
			return err
		}
		return s.dropDue(ctx, sc, c, *stored)
	})
}

// SkipDueItem marks a Due item as not happening (ErrConflict when matched; skipping twice changes nothing).
func (s *Service) SkipDueItem(ctx context.Context, actor, chargeID string, date Date) (DueItem, error) {
	return s.changeDue(ctx, actor, chargeID, date, func(sc scope, c store.RecurringChargeRow, stored *store.DueItemRow) error {
		switch {
		case stored != nil && stored.Skipped:
			return nil
		case matched(stored, c):
			return conflict("the due item is matched: unmatch it first")
		}
		return s.putDue(ctx, sc, c, stored, store.DueItemRow{ChargeID: chargeID, Date: string(date), Skipped: true}, "skip")
	})
}

// UnskipDueItem takes a skip back (ErrConflict when the Due item is not skipped).
func (s *Service) UnskipDueItem(ctx context.Context, actor, chargeID string, date Date) (DueItem, error) {
	return s.changeDue(ctx, actor, chargeID, date, func(sc scope, c store.RecurringChargeRow, stored *store.DueItemRow) error {
		if stored == nil || !stored.Skipped {
			return conflict("the due item is not skipped")
		}
		return s.dropDue(ctx, sc, c, *stored)
	})
}

// DueItemSuggestions ranks the Transactions that could settle a Due item, best first (at most 10): matchable to
// the charge, settling no Due item yet, dated within the grace period either side of the Due item's date (see
// matching.Score). A matched or skipped Due item has none.
func (s *Service) DueItemSuggestions(ctx context.Context, actor, chargeID string, date Date) ([]Suggestion, error) {
	out := []Suggestion{}
	err := s.read(ctx, actor, func(sc scope) error {
		c, d, stored, err := occurrence(ctx, sc, chargeID, date)
		if err != nil {
			return err
		}
		if stored != nil && (stored.Skipped || matched(stored, c)) {
			return nil
		}
		rows, err := sc.l.MatchCandidates(ctx, sc.filter(), c.OwnerUserID, c.HouseholdID, c.Currency, c.AmountMinor < 0,
			d.String(), d.AddDays(-c.GraceDays).String(), d.AddDays(c.GraceDays).String())
		if err != nil {
			return err
		}
		byID := map[string]store.TransactionRow{}
		cands := make([]matching.Candidate, 0, len(rows))
		for _, t := range rows {
			td, _ := schedule.ParseDate(t.Date)
			byID[t.ID] = t
			cands = append(cands, matching.Candidate{ID: t.ID, Minor: t.AmountMinor, Date: td, AccountID: t.AccountID, CategoryID: t.CategoryID})
		}
		ranked := matching.Rank(matching.Expected{Minor: c.AmountOn(d.String()), Date: d, GraceDays: c.GraceDays,
			AccountID: c.AccountID, CategoryID: c.CategoryID}, cands)
		for i, r := range ranked {
			if i == maxSuggestions {
				break
			}
			out = append(out, Suggestion{Transaction: transactionOf(byID[r.ID]), Score: r.Score})
		}
		return nil
	})
	return out, err
}

// --- audit snapshots (same rules as lineSnapshot: add fields, or bump V)

type chargeSnapshot struct {
	V             int          `json:"v"`
	HouseholdID   string       `json:"householdId,omitempty"`
	OwnerUserID   string       `json:"ownerUserId,omitempty"`
	Name          string       `json:"name"`
	Amount        money.Amount `json:"amount"`
	AccountID     string       `json:"accountId,omitempty"`
	CategoryID    string       `json:"categoryId,omitempty"`
	Every         int          `json:"every"`
	Unit          string       `json:"unit"`
	DayMode       string       `json:"dayMode"`
	Start         string       `json:"start"`
	End           string       `json:"end,omitempty"`
	Count         int          `json:"count,omitempty"`
	ProvisionFrom string       `json:"provisionFrom,omitempty"`
	SetAside      bool         `json:"setAside,omitempty"`
	GraceDays     int          `json:"graceDays"`
	Archived      bool         `json:"archived"`
	DeletedAt     int64        `json:"deletedAt,omitempty"`
}

func chargeSnap(r store.RecurringChargeRow) chargeSnapshot {
	amt, _ := money.New(r.AmountMinor, r.Currency)
	return chargeSnapshot{V: 1, HouseholdID: r.HouseholdID, OwnerUserID: r.OwnerUserID, Name: r.Name, Amount: amt,
		AccountID: r.AccountID, CategoryID: r.CategoryID, Every: r.Every, Unit: r.Unit, DayMode: r.DayMode,
		Start: r.StartDate, End: r.EndDate, Count: r.Count, ProvisionFrom: r.ProvisionFrom, SetAside: r.SetAside, GraceDays: r.GraceDays, Archived: r.Archived, DeletedAt: r.DeletedAt}
}

// dueSnapshot is a Due item's stored match or skip; it carries the charge's owner and Household (as they were
// when the row was written) so History filters it like the charge's own snapshots.
type dueSnapshot struct {
	V             int    `json:"v"`
	HouseholdID   string `json:"householdId,omitempty"`
	OwnerUserID   string `json:"ownerUserId,omitempty"`
	Date          string `json:"date"`
	TransactionID string `json:"transactionId,omitempty"`
	Skipped       bool   `json:"skipped"`
}

func dueSnap(c store.RecurringChargeRow, d store.DueItemRow) dueSnapshot {
	return dueSnapshot{V: 1, HouseholdID: c.HouseholdID, OwnerUserID: c.OwnerUserID, Date: d.Date,
		TransactionID: d.TransactionID, Skipped: d.Skipped}
}
