package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Rombond/budgestify/backend/internal/caps"
	"github.com/Rombond/budgestify/backend/internal/forecast"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/reports"
	"github.com/Rombond/budgestify/backend/internal/schedule"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Budget: Caps, Left to live and Scenarios (ADR 0006). Each works on one tree: a Household (its categories,
// its Shared charges and its Shared lines; every Member reads the same numbers) or the actor's personal one
// (their personal categories, their own charges and their own lines, whatever their Household). The pure
// internal/caps and internal/forecast do the arithmetic; amounts are converted into the tree's currency first (fx.go).

// Limits.
const (
	MaxScenarios     = 100 // per Household or per User (personal)
	MaxScenarioLines = 200
	maxRemoved       = MaxCharges
	// MaxScenariosTotal caps a tree's Scenarios, deleted ones included (they keep their History).
	MaxScenariosTotal = 1000
	// MaxLineMinor caps a Scenario line's amount (minor units), far from int64 overflow in a month's sums.
	MaxLineMinor = 10_000_000_000_000
)

// tree is the budget scope of one request: a Household (householdID) or the actor's personal tree.
type tree struct {
	householdID string
	owner       string // the actor for a personal tree, "" for a Household
	currency    string // the Reference currency: the Household's, or the User's (PersonalCurrency); "" converts nothing
	converted   *bool  // when set, told whether an amount was converted
}

func (sc scope) tree(ctx context.Context, householdID string) (tree, error) {
	if householdID == "" {
		cur, err := PersonalCurrency(ctx, sc.l, sc.actor)
		return tree{owner: sc.actor, currency: cur}, err
	}
	if err := sc.member(householdID); err != nil {
		return tree{}, err
	}
	h, err := sc.l.Household(ctx, householdID)
	if err != nil {
		return tree{}, notFound(err)
	}
	return tree{householdID: householdID, currency: h.ReferenceCurrency}, nil
}

// ownsLine: the line (or charge) with this owner and Household belongs to the tree.
func (t tree) ownsLine(owner, household string) bool {
	if t.householdID != "" {
		return owner == "" && household == t.householdID
	}
	return owner == t.owner
}

// ownsCategory: the category belongs to the tree. A personal tree also accepts any category the actor sees
// (their own lines may use a Household's); callers check visibility.
func (t tree) ownsCategory(c store.CategoryRow) bool {
	if t.householdID != "" {
		return c.HouseholdID == t.householdID
	}
	return c.HouseholdID == "" && c.OwnerUserID == t.owner
}

// Month is a calendar month, "YYYY-MM".
type Month string

func (m Month) parse() (int, time.Month, error) {
	t, err := time.Parse("2006-01", string(m))
	if err != nil || t.Year() < 1900 || t.Year() > 2200 {
		return 0, 0, invalid("month")
	}
	return t.Year(), t.Month(), nil
}

func (m Month) bounds() (string, string) {
	y, mo, _ := m.parse()
	return schedule.NewDate(y, int(mo), 1).String(), time.Date(y, mo+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

// readTx runs fn with the actor's scope in one read transaction, so every read sees one snapshot.
func (s *Service) readTx(ctx context.Context, actor string, fn func(scope) error) error {
	return s.st.LedgerReadTx(ctx, func(l store.Ledger) error {
		sc, err := s.scopeOf(ctx, l, actor)
		if err != nil {
			return err
		}
		return fn(sc)
	})
}

// monthLines is the tree's Transactions of the month, with their category's kind. Lines in another currency are
// converted into the tree's Reference currency where a rate exists (see converter).
func monthLines(ctx context.Context, sc scope, t tree, m Month) ([]store.SpendingRow, error) {
	rows, _, err := treeLines(ctx, sc, t, m)
	if err != nil {
		return nil, err
	}
	return rows, sc.converter(ctx, t).convertRows(rows)
}

// treeLines reads the month's lines of a tree, unconverted. A Personal charge on a joint Account is its Member's
// expense, owed back to the others (ADR 0013): it is in that Member's personal tree, and for a Household it comes
// apart, in charged, so a Cap, the Left to live or a Cashflow never takes it for the Household's spending.
func treeLines(ctx context.Context, sc scope, t tree, m Month) (rows, charged []store.SpendingRow, err error) {
	from, to := m.bounds()
	f := store.TransactionFilter{OwnerUserID: sc.actor, From: from, To: to}
	if t.householdID != "" {
		f.SharedHouseholdIDs, f.HouseholdID = []string{t.householdID}, t.householdID
	} else {
		f.ChargedHouseholdIDs = sc.householdIDs()
	}
	all, err := sc.l.SpendingRows(ctx, f)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range all {
		mine := t.householdID == "" && r.OwnerUserID == "" // selected as the actor's Personal charge
		switch {
		case !mine && !t.ownsLine(r.OwnerUserID, r.HouseholdID):
		case t.householdID != "" && r.ChargedUserID != "":
			charged = append(charged, r)
		default:
			rows = append(rows, r)
		}
	}
	return rows, charged, nil
}

// monthSpending is the tree's Spending of the month per category and currency (netByCategory), leaving out
// the Transactions in skip.
func monthSpending(ctx context.Context, sc scope, t tree, m Month, skip map[string]bool) (map[spendKey]money.Amount, error) {
	rows, err := monthLines(ctx, sc, t, m)
	if err != nil {
		return nil, err
	}
	kept := rows[:0]
	for _, r := range rows {
		if !skip[r.ID] {
			kept = append(kept, r)
		}
	}
	return netByCategory(kept)
}

// --- Caps

// Cap is the monthly limit of a category and its subtree. HouseholdID "" means a personal Cap.
type Cap struct {
	CategoryID  string
	HouseholdID string
	Amount      money.Amount
	UpdatedBy   string
	UpdatedAt   time.Time
}

func capOf(r store.CapRow) Cap {
	amt, _ := money.New(r.AmountMinor, r.Currency)
	return Cap{CategoryID: r.CategoryID, HouseholdID: r.HouseholdID, Amount: amt, UpdatedBy: r.UpdatedBy,
		UpdatedAt: time.Unix(r.UpdatedAt, 0).UTC()}
}

type capSnapshot struct {
	V           int          `json:"v"`
	HouseholdID string       `json:"householdId,omitempty"`
	OwnerUserID string       `json:"ownerUserId,omitempty"`
	CategoryID  string       `json:"categoryId"`
	Amount      money.Amount `json:"amount"`
}

func capSnap(r store.CapRow) capSnapshot {
	amt, _ := money.New(r.AmountMinor, r.Currency)
	return capSnapshot{V: 1, HouseholdID: r.HouseholdID, OwnerUserID: r.OwnerUserID, CategoryID: r.CategoryID, Amount: amt}
}

// capCategory reads a category whose Cap the actor may change: visible (ErrNotFound), and for a Household's,
// the actor is its Household admin (ErrForbidden).
func capCategory(ctx context.Context, sc scope, id string) (store.CategoryRow, error) {
	c, err := sc.category(ctx, id)
	if err != nil {
		return c, err
	}
	if c.HouseholdID != "" {
		if err := sc.admin(c.HouseholdID); err != nil {
			return c, err
		}
	}
	return c, nil
}

// personalCurrency is the currency of a User's personal Caps, "" when they have none (except is left out).
func personalCurrency(ctx context.Context, sc scope, owner, except string) (string, error) {
	rows, err := sc.l.Caps(ctx, "", owner)
	for _, r := range rows {
		if r.CategoryID != except {
			return r.Currency, err
		}
	}
	return "", err
}

// PutCap sets the monthly Cap of a category (creating or replacing it). A Household's Caps are set by its
// Household admins and are in its Reference currency; personal Caps by their owner, all in one currency (the
// first Cap's). An income category takes no Cap.
func (s *Service) PutCap(ctx context.Context, actor, categoryID string, amount money.Amount) (Cap, error) {
	var row store.CapRow
	err := s.write(ctx, actor, func(sc scope) error {
		c, err := capCategory(ctx, sc, categoryID)
		if err != nil {
			return err
		}
		switch {
		case c.Kind == string(KindIncome):
			return invalid("categoryId: an income category takes no cap")
		case amount == (money.Amount{}) || amount.Minor() < 0:
			return invalid("amount: must not be negative")
		case amount.TooLarge():
			return errTooLarge
		}
		want := ""
		if c.HouseholdID != "" {
			h, err := sc.l.Household(ctx, c.HouseholdID)
			if err != nil {
				return err
			}
			want = h.ReferenceCurrency
		} else if want, err = personalCurrency(ctx, sc, c.OwnerUserID, c.ID); err != nil {
			return err
		}
		if want != "" && amount.Currency().Code() != want {
			return invalid("amount: caps of this tree are in %s", want)
		}
		before, err := sc.l.Cap(ctx, categoryID)
		var b any
		action, now := "create", s.now().Unix()
		switch {
		case err == nil:
			b, action = capSnap(before), "update"
		case !errors.Is(err, store.ErrNotFound):
			return err
		default:
			before.CreatedAt = now
		}
		row = store.CapRow{CategoryID: c.ID, HouseholdID: c.HouseholdID, OwnerUserID: c.OwnerUserID,
			AmountMinor: amount.Minor(), Currency: amount.Currency().Code(), UpdatedBy: actor, CreatedAt: before.CreatedAt, UpdatedAt: now}
		if err := sc.l.PutCap(ctx, row); err != nil {
			return err
		}
		return s.audit(ctx, sc, "cap", c.ID, action, b, capSnap(row))
	})
	return capOf(row), err
}

// DeleteCap removes the Cap of a category (ErrNotFound when it has none), with the same rights as PutCap.
func (s *Service) DeleteCap(ctx context.Context, actor, categoryID string) error {
	return s.write(ctx, actor, func(sc scope) error {
		if _, err := capCategory(ctx, sc, categoryID); err != nil {
			return err
		}
		return s.dropCap(ctx, sc, categoryID, true)
	})
}

// dropCap deletes a category's Cap with an audit row; a missing Cap is ErrNotFound when required.
func (s *Service) dropCap(ctx context.Context, sc scope, categoryID string, required bool) error {
	before, err := sc.l.Cap(ctx, categoryID)
	switch {
	case errors.Is(err, store.ErrNotFound) && !required:
		return nil
	case err != nil:
		return notFound(err)
	}
	if err := sc.l.DeleteCap(ctx, categoryID); err != nil {
		return notFound(err)
	}
	return s.audit(ctx, sc, "cap", categoryID, "delete", capSnap(before), nil)
}

// CapHistory is the audit trail of a category's Cap, newest first, filtered like a Transaction's.
func (s *Service) CapHistory(ctx context.Context, actor, categoryID string) ([]AuditEntry, error) {
	return s.ownedHistory(ctx, actor, "cap", categoryID)
}

// ownedHistory is the audit trail of an entity whose snapshots carry ownerUserId and householdId; each is shown
// only to an actor who sees a line owned that way today. With none left, ErrNotFound.
func (s *Service) ownedHistory(ctx context.Context, actor, entityType, id string) ([]AuditEntry, error) {
	var out []AuditEntry
	err := s.read(ctx, actor, func(sc scope) error {
		rows, err := sc.l.Audit(ctx, entityType, id)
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

// CategorySpending is a category's Spending of a month in one currency (CategoryID "" when uncategorised).
type CategorySpending struct {
	CategoryID string
	Amount     money.Amount
}

// CapReport is caps.Check over one tree for one month. Currency is the tree's (a Household's Reference
// currency; the personal Caps' one, else the User's). Spending in another currency is converted into it; what has no
// rate is listed in Unconverted, by category then currency, and counts nowhere. Uncategorised spending never rolls into a Cap.
type CapReport struct {
	Currency    string
	Caps        []Cap
	Statuses    []caps.Status
	Alerts      []caps.Alert
	Unconverted []CategorySpending
	// Near are the categories whose Cap is at NearPercent or more and not over, except a Cap that the month's planned
	// Recurring charges fill to that point on their own (a rent under a housing Cap is there every month by design) and
	// one whose category costs the same every month (see steady): a bill, planned or not.
	Near []string
}

// NearPercent of a Cap is when it is about to be reached.
const NearPercent = 80

// plannedUnder is what the month's planned charges add up to in each category and its subcategories, in minor units of
// the tree's currency (what has no rate is left out).
func (sc scope) plannedUnder(ctx context.Context, t tree, cats []store.CategoryRow, month Month) (map[string]int64, error) {
	parents, kinds := map[string]string{}, make([]reports.Category, 0, len(cats))
	for _, c := range cats {
		parents[c.ID] = c.ParentID
		kinds = append(kinds, reports.Category{ID: c.ID, Parent: c.ParentID, Kind: reports.Kind(c.Kind)})
	}
	items, err := sc.plannedItems(ctx, t, kinds, string(month), string(month))
	if err != nil {
		return nil, err
	}
	out, conv := map[string]int64{}, sc.converter(ctx, t)
	_, rateDay := month.bounds()
	for _, p := range items {
		if p.Income {
			continue
		}
		a, ok, err := conv.convert(p.Amount, rateDay)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		for id, n := p.CategoryID, 0; id != "" && n <= len(parents); id, n = parents[id], n+1 {
			out[id] += a.Minor()
		}
	}
	return out, nil
}

// steadyMonths before a month that cost the same make its category steady.
const steadyMonths = 3

// steady tells which categories cost the same (within 5 %) in each of the steadyMonths before month, subcategories
// included: their spending is a bill that comes back, not something to keep an eye on.
func (sc scope) steady(ctx context.Context, t tree, nodes []caps.Category, limits map[string]money.Amount, currency string, month Month) (map[string]bool, error) {
	low, high := map[string]int64{}, map[string]int64{}
	for i := 1; i <= steadyMonths; i++ {
		net, err := monthSpending(ctx, sc, t, month.shift(-i), nil)
		if err != nil {
			return nil, err
		}
		inTree, spent := map[string]bool{}, map[string]money.Amount{}
		for _, n := range nodes {
			inTree[n.ID] = true
		}
		for k, a := range net {
			if inTree[k.category] && k.currency == currency {
				spent[k.category] = a
			}
		}
		r, err := caps.Check(nodes, limits, spent)
		if err != nil {
			return nil, err
		}
		for _, st := range r.Statuses {
			v := st.Spent.Minor()
			if i == 1 {
				low[st.Category], high[st.Category] = v, v
			}
			low[st.Category], high[st.Category] = min(low[st.Category], v), max(high[st.Category], v)
		}
	}
	out := map[string]bool{}
	for id, h := range high {
		out[id] = low[id] > 0 && h-low[id] <= h/20
	}
	return out, nil
}

// CapStatus checks a month's Spending against the Caps of a Household (any Member) or of the actor's personal
// tree (householdID "").
func (s *Service) CapStatus(ctx context.Context, actor, householdID string, month Month) (CapReport, error) {
	var rep CapReport
	if _, _, err := month.parse(); err != nil {
		return rep, err
	}
	err := s.readTx(ctx, actor, func(sc scope) error {
		t, err := sc.tree(ctx, householdID)
		if err != nil {
			return err
		}
		cats, err := sc.l.Categories(ctx, t.householdID, t.owner)
		if err != nil {
			return err
		}
		capRows, err := sc.l.Caps(ctx, t.householdID, t.owner)
		if err != nil {
			return err
		}
		if t.householdID == "" && len(capRows) > 0 {
			t.currency = capRows[0].Currency // a limit stays the amount its User typed: the spending is converted
		}
		rep.Currency = t.currency
		nodes := make([]caps.Category, 0, len(cats))
		inTree := map[string]bool{}
		for _, c := range cats {
			nodes = append(nodes, caps.Category{ID: c.ID, Parent: c.ParentID})
			inTree[c.ID] = true
		}
		limits := map[string]money.Amount{}
		for _, r := range capRows {
			c := capOf(r)
			rep.Caps = append(rep.Caps, c)
			limits[r.CategoryID] = c.Amount
		}
		net, err := monthSpending(ctx, sc, t, month, nil)
		if err != nil {
			return err
		}
		spent := map[string]money.Amount{}
		for k, a := range net {
			switch {
			case k.category != "" && !inTree[k.category]:
				// a line of the tree in a category of another tree rolls into none of its Caps
			case k.currency != rep.Currency:
				rep.Unconverted = append(rep.Unconverted, CategorySpending{CategoryID: k.category, Amount: a})
			case k.category != "":
				spent[k.category] = a
			}
		}
		sort.Slice(rep.Unconverted, func(i, j int) bool {
			a, b := rep.Unconverted[i], rep.Unconverted[j]
			if a.CategoryID != b.CategoryID {
				return a.CategoryID < b.CategoryID
			}
			return a.Amount.Currency().Code() < b.Amount.Currency().Code()
		})
		r, err := caps.Check(nodes, limits, spent)
		rep.Statuses, rep.Alerts = r.Statuses, r.Alerts
		if err != nil || len(rep.Statuses) == 0 {
			return err
		}
		planned, err := sc.plannedUnder(ctx, t, cats, month)
		if err != nil {
			return err
		}
		for _, st := range rep.Statuses {
			limit := st.Cap.Minor() / 100 * NearPercent
			if !st.Over && st.Cap.Minor() > 0 && st.Spent.Minor() >= limit && planned[st.Category] < limit {
				rep.Near = append(rep.Near, st.Category)
			}
		}
		if len(rep.Near) == 0 {
			return nil
		}
		steady, err := sc.steady(ctx, t, nodes, limits, rep.Currency, month)
		if err != nil {
			return err
		}
		rep.Near = slices.DeleteFunc(rep.Near, func(id string) bool { return steady[id] })
		return nil
	})
	return rep, err
}

// --- Left to live

// plan is the base plan of a tree for a month: its active (not archived) Recurring charges as forecast Lines
// (a positive charge is a planned income, a negative one a charge) and the month's spending outside charges:
// Spending without the Transactions that settle a Due item of an active charge through a match that counts
// (see matchable). A payment of an archived charge is no longer planned, so it counts as spending.
// planInfo is what plan knows of its Lines besides the forecast's: category and stored charge by Line id.
type planInfo struct {
	cats    map[string]string
	charges map[string]store.RecurringChargeRow
	skipped map[string]int64 // the month's skipped Due items
	settled map[string]bool  // the month's Transactions that settle a Due item of the plan
}

// adjustLines sets each Line's Adjust from what happened to its Due items, and counts the skipped ones per charge.
// A Due item settled by a Transaction counts for what was really paid, in the Transaction's month (as Spending
// does): its planned amount leaves the cash view of its own month. Smoothed, the difference between paid and planned
// is added in the Transaction's month, against what the Line carries for an item dated in this month (the
// smoothed view smooths the end of the month, ADR 0005). A skipped one gives its planned amount back in its own
// month. A payment that has no rate into the Line's currency is left at the planned amount.
func adjustLines(ctx context.Context, sc scope, f store.ChargeFilter, m Month, lines []forecast.Line,
	charges map[string]store.RecurringChargeRow, settled []store.DueItemRow, conv *converter) (map[string]int64, error) {
	from, to := m.bounds()
	own, err := sc.l.DueItems(ctx, f, from, to)
	if err != nil {
		return nil, err
	}
	byID := map[string]*forecast.Line{}
	for i := range lines {
		byID[lines[i].ID] = &lines[i]
	}
	none := func(l *forecast.Line) money.Amount {
		z, _ := money.New(0, l.Amount.Currency().Code())
		return z
	}
	// what the charge plans on a date, in the Line's currency: its amount then
	amountOn := func(c store.RecurringChargeRow, l *forecast.Line, date string) (money.Amount, error) {
		if len(c.Amounts) == 0 {
			return l.Amount, nil
		}
		a, err := absAmount(c.AmountOn(date), c.Currency)
		if err == nil {
			a, _, err = conv.convert(a, to)
		}
		return a, err
	}
	// the item's date may no longer be one of the charge's: then nothing was planned for it
	planned := func(d store.DueItemRow) (money.Amount, error) {
		l := byID[d.ChargeID]
		if day, ok := civil(Date(d.Date)); ok {
			dates, err := schedule.Occurrences(l.Rule, day, day)
			if err != nil {
				return money.Amount{}, err
			}
			if len(dates) > 0 {
				return amountOn(charges[d.ChargeID], l, d.Date)
			}
		}
		return none(l), nil
	}
	paid := func(d store.DueItemRow) (money.Amount, bool, error) {
		c, ok := charges[d.ChargeID]
		if !ok || !matched(&d, c) {
			return money.Amount{}, false, nil
		}
		a, err := absAmount(d.Tx.AmountMinor, d.Tx.Currency)
		if err == nil {
			a, _, err = conv.convert(a, d.Tx.Date)
		}
		return a, err == nil && a.Currency() == byID[d.ChargeID].Amount.Currency(), err
	}
	move := func(total *money.Amount, plus, minus money.Amount) error {
		diff, err := plus.Sub(minus)
		if err != nil {
			return forecastError(err)
		}
		if *total != (money.Amount{}) {
			if diff, err = total.Add(diff); err != nil {
				return forecastError(err)
			}
		}
		*total = diff
		return nil
	}
	// a Line carries the amount in force at the end of the month: Due items before a change keep the former one
	first, _ := civil(Date(from))
	last, _ := civil(Date(to))
	// smoothed, a Due item dated in the month takes back what the Line counts for it at the amount in force at the end
	// of the month (ADR 0005) instead of the one of its date, which is the cash view's: a raise entered after the pay
	// leaves the month already paid at its old amount (issue #155). Alone in its month, it weighs what the Line smooths
	// (a twelfth of a yearly bill); one of several weighs a whole payment. An item dated in another month, or on a
	// date that is no longer the charge's, keeps its plan.
	smoothedPlan := func(d store.DueItemRow, plan money.Amount) (money.Amount, error) {
		l := byID[d.ChargeID]
		day, ok := civil(Date(d.Date))
		if !ok || day.Compare(first) < 0 || day.Compare(last) > 0 || plan == l.Amount {
			return plan, nil
		}
		dates, err := schedule.Occurrences(l.Rule, first, last)
		if err != nil {
			return plan, forecastError(err)
		}
		if !slices.Contains(dates, day) {
			return plan, nil
		}
		if len(dates) > 1 {
			return l.Amount, nil
		}
		former := *l
		former.Amount = plan
		carried, err := forecast.MonthlyEquivalent(*l, first.Year, first.Month)
		if err != nil {
			return plan, forecastError(err)
		}
		then, err := forecast.MonthlyEquivalent(former, first.Year, first.Month)
		if err != nil {
			return plan, forecastError(err)
		}
		err = move(&plan, carried, then)
		return plan, err
	}
	for id, c := range charges {
		l := byID[id]
		if len(c.Amounts) == 0 || l == nil {
			continue
		}
		dates, err := schedule.Occurrences(l.Rule, first, last)
		if err != nil {
			return nil, forecastError(err)
		}
		for _, day := range dates {
			then, err := amountOn(c, l, day.String())
			if err != nil {
				return nil, err
			}
			if err := move(&l.Adjust.Cash, then, l.Amount); err != nil {
				return nil, err
			}
		}
	}
	skipped := map[string]int64{}
	for _, d := range own {
		l := byID[d.ChargeID]
		if l == nil {
			continue
		}
		plan, err := planned(d)
		if err != nil {
			return nil, err
		}
		if d.Skipped {
			if plan.Minor() != 0 {
				skipped[d.ChargeID]++
			}
			smoothed, err := smoothedPlan(d, plan)
			if err != nil {
				return nil, err
			}
			if err := move(&l.Adjust.Smoothed, none(l), smoothed); err != nil {
				return nil, err
			}
		} else if _, ok, err := paid(d); err != nil || !ok {
			if err != nil {
				return nil, err
			}
			continue
		}
		if err := move(&l.Adjust.Cash, none(l), plan); err != nil {
			return nil, err
		}
	}
	for _, d := range settled {
		l := byID[d.ChargeID]
		if l == nil {
			continue
		}
		real, ok, err := paid(d)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		plan, err := planned(d)
		if err != nil {
			return nil, err
		}
		if err := move(&l.Adjust.Cash, real, none(l)); err != nil {
			return nil, err
		}
		smoothed, err := smoothedPlan(d, plan)
		if err != nil {
			return nil, err
		}
		if err := move(&l.Adjust.Smoothed, real, smoothed); err != nil {
			return nil, err
		}
	}
	return skipped, nil
}

// treeChargeFilter selects the charges and Due items of a tree.
func treeChargeFilter(sc scope, t tree) store.ChargeFilter {
	f := store.ChargeFilter{OwnerUserID: sc.actor}
	if t.householdID != "" {
		f.SharedHouseholdIDs, f.HouseholdID = []string{t.householdID}, t.householdID
	}
	return f
}

func plan(ctx context.Context, sc scope, t tree, m Month) (forecast.Plan, planInfo, error) {
	var p forecast.Plan
	info := planInfo{cats: map[string]string{}, charges: map[string]store.RecurringChargeRow{}}
	f := treeChargeFilter(sc, t)
	rows, err := sc.l.RecurringCharges(ctx, f)
	if err != nil {
		return p, info, err
	}
	charges := map[string]store.RecurringChargeRow{}
	// a charge in another currency is planned at the rate of the month's last day (today's for a later month)
	_, rateDay := m.bounds()
	conv := sc.converter(ctx, t)
	for _, c := range rows {
		if !t.ownsLine(c.OwnerUserID, c.HouseholdID) {
			continue
		}
		if c.Archived {
			continue
		}
		charges[c.ID] = c
		info.cats[c.ID] = c.CategoryID
		info.charges[c.ID] = c
		amt, _ := money.New(c.AmountOn(rateDay), c.Currency) // each Due item's own amount: see adjustLines
		if amt, _, err = conv.convert(amt, rateDay); err != nil {
			return p, info, err
		}
		kind := forecast.Income
		if c.AmountMinor < 0 {
			kind = forecast.Charge
			if amt, err = money.MulRatio(amt, -1, 1); err != nil {
				return p, info, err
			}
		}
		p.Lines = append(p.Lines, forecast.Line{ID: c.ID, Kind: kind, Amount: amt, Rule: ruleOf(c), ProvisionFrom: provisionOf(c),
			Whole: !c.SetAside && c.ProvisionFrom == ""})
	}
	from, to := m.bounds()
	stored, err := sc.l.DueItemsSettledBetween(ctx, f, from, to)
	if err != nil {
		return p, info, err
	}
	if info.skipped, err = adjustLines(ctx, sc, f, m, p.Lines, charges, stored, conv); err != nil {
		return p, info, err
	}
	settled := map[string]bool{}
	for i := range stored {
		if c, ok := charges[stored[i].ChargeID]; ok && matched(&stored[i], c) {
			settled[stored[i].TransactionID] = true
		}
	}
	info.settled = settled
	lines, err := monthLines(ctx, sc, t, m)
	if err != nil {
		return p, info, err
	}
	lines = slices.DeleteFunc(lines, func(r store.SpendingRow) bool { return settled[r.ID] })
	p.SpentOutsideCharges, p.ReceivedOutsideCharges, err = outsideCharges(lines)
	return p, info, err
}

// outsideCharges is what lines that settle no Due item spent and brought in, one amount per currency each.
func outsideCharges(lines []store.SpendingRow) (spent, received []money.Amount, err error) {
	for _, x := range []struct {
		to  *[]money.Amount
		net func([]store.SpendingRow) (map[spendKey]money.Amount, error)
	}{{&spent, netByCategory}, {&received, netIncomeByCategory}} {
		net, err := x.net(lines)
		if err != nil {
			return nil, nil, err
		}
		total := map[string]money.Amount{}
		for k, a := range net {
			if sum, ok := total[k.currency]; ok {
				if a, err = sum.Add(a); err != nil {
					return nil, nil, err
				}
			}
			total[k.currency] = a
		}
		for _, code := range sortedCodes(total) {
			*x.to = append(*x.to, total[code])
		}
	}
	return spent, received, nil
}

func sortedCodes[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Left is a tree's month in its Reference currency. Converted is what amounts in other currencies came to, each in its
// own, before they were converted into Totals; Unconverted is what has no rate, in no total.
type Left struct {
	Totals, Converted, Unconverted forecast.Result
}

// LeftToLive is the Left to live of a month for a Household (any Member) or the actor's own lines and charges
// (householdID ""), smoothed and cash (forecast.Evaluate).
func (s *Service) LeftToLive(ctx context.Context, actor, householdID string, month Month) (Left, error) {
	var out Left
	err := s.readTx(ctx, actor, func(sc scope) error {
		t, err := sc.tree(ctx, householdID)
		if err != nil {
			return err
		}
		out, err = sc.left(ctx, t, month)
		return err
	})
	return out, err
}

func (sc scope) left(ctx context.Context, t tree, month Month) (Left, error) {
	out := Left{Totals: forecast.Result{}, Converted: forecast.Result{}, Unconverted: forecast.Result{}}
	y, m, err := month.parse()
	if err != nil {
		return out, err
	}
	evaluate := func(t tree) (forecast.Result, error) {
		p, _, err := plan(ctx, sc, t, month)
		if err != nil {
			return nil, err
		}
		r, err := forecast.Evaluate(p, y, m)
		return r, forecastError(err)
	}
	ref, converted := t.currency, false
	t.converted = &converted
	all, err := evaluate(t)
	if err != nil {
		return out, err
	}
	for code, x := range all {
		if code == t.currency {
			out.Totals[code] = x
		} else {
			out.Unconverted[code] = x
		}
	}
	if !converted {
		return out, nil
	}
	// the same month with nothing converted: what the other currencies hold, less what had no rate
	t.currency, t.converted = "", nil
	own, err := evaluate(t)
	if err != nil {
		return out, err
	}
	delete(own, ref)
	sum := totalsSum{}
	if err := sum.add(own); err != nil {
		return out, err
	}
	for code, x := range out.Unconverted {
		if sum[code] == nil {
			continue
		}
		to, from := totalsFields(sum[code]), totalsFields(&x)
		for i := range to {
			if *to[i], err = to[i].Sub(*from[i]); err != nil {
				return out, forecastError(err)
			}
		}
	}
	for code, x := range sum {
		if !slices.ContainsFunc(totalsFields(x), func(a *money.Amount) bool { return a.Minor() != 0 }) {
			delete(sum, code)
		}
	}
	out.Converted, err = sum.result()
	return out, err
}

// --- Scenarios

// LineKind says whether a Scenario line brings money in or takes it out.
type LineKind string

// Scenario line kinds.
const (
	LineIncome LineKind = "income"
	LineCharge LineKind = "charge"
)

// ScenarioLine is a line a Scenario sets: replacing the Recurring charge ChargeID, or new (ChargeID "", ID
// generated). Amount is positive; Kind gives its direction.
type ScenarioLine struct {
	ID       string
	ChargeID string
	Name     string
	Kind     LineKind
	Amount   money.Amount
	Rule     schedule.Rule
}

// Scenario is a named copy of a tree's plan with changed assumptions: Recurring charges removed and lines set.
// HouseholdID "" means a personal Scenario of OwnerUserID. It never touches real data.
type Scenario struct {
	ID              string
	HouseholdID     string
	OwnerUserID     string
	Name            string
	RemoveChargeIDs []string
	Lines           []ScenarioLine
	Categories      []CategoryOverride
	CreatedBy       string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ScenarioInput creates or replaces a Scenario. HouseholdID is only read on create. Every referenced charge
// must be visible (ErrNotFound) and of the Scenario's tree (ErrInvalid), and appear once across
// RemoveChargeIDs and Lines.
type ScenarioInput struct {
	HouseholdID     string
	Name            string
	RemoveChargeIDs []string
	Lines           []ScenarioLine // ID ignored
	Categories      []CategoryOverride
}

// CategoryOverride sets what a category amounts to in the Scenario's what-if comparison, whatever the baseline
// and the charge changes say. The category must belong to the Scenario's tree; Amount is non-negative, in any
// currency (it replaces the category's row in that currency).
type CategoryOverride struct {
	CategoryID string
	Amount     money.Amount
}

// overrides is the stored JSON of a Scenario (add fields, or bump V).
type overrides struct {
	V      int            `json:"v"`
	Remove []string       `json:"remove"`
	Lines  []overrideLine `json:"lines"`
	// Categories were added without a version bump: absent in older rows, which read as none.
	Categories []overrideCategory `json:"categories,omitempty"`
}

type overrideCategory struct {
	CategoryID string       `json:"categoryId"`
	Amount     money.Amount `json:"amount"`
}

type overrideLine struct {
	ID       string       `json:"id"`
	ChargeID string       `json:"chargeId,omitempty"`
	Name     string       `json:"name"`
	Kind     LineKind     `json:"kind"`
	Amount   money.Amount `json:"amount"`
	Every    int          `json:"every"`
	Unit     string       `json:"unit"`
	DayMode  string       `json:"dayMode"`
	Start    string       `json:"start"`
	End      string       `json:"end,omitempty"`
	Count    int          `json:"count,omitempty"`
}

// scenarioOf decodes a stored Scenario; overrides of an unknown version or unreadable are an error (500).
func scenarioOf(r store.ScenarioRow) (Scenario, error) {
	var o overrides
	if err := json.Unmarshal([]byte(r.Overrides), &o); err != nil {
		return Scenario{}, fmt.Errorf("scenario %s: overrides: %w", r.ID, err)
	}
	if o.V != 1 {
		return Scenario{}, fmt.Errorf("scenario %s: overrides version %d", r.ID, o.V)
	}
	sc := Scenario{ID: r.ID, HouseholdID: r.HouseholdID, OwnerUserID: r.OwnerUserID, Name: r.Name,
		RemoveChargeIDs: o.Remove, Lines: []ScenarioLine{}, Categories: []CategoryOverride{}, CreatedBy: r.CreatedBy,
		CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(r.UpdatedAt, 0).UTC()}
	if sc.RemoveChargeIDs == nil {
		sc.RemoveChargeIDs = []string{}
	}
	for _, l := range o.Lines {
		start, _ := schedule.ParseDate(l.Start)
		rule := schedule.Rule{Every: l.Every, Unit: UnitByName(l.Unit), Anchor: start, DayMode: DayModeByName(l.DayMode), Count: l.Count}
		if end, ok := schedule.ParseDate(l.End); ok {
			rule.End = &end
		}
		sc.Lines = append(sc.Lines, ScenarioLine{ID: l.ID, ChargeID: l.ChargeID, Name: l.Name, Kind: l.Kind, Amount: l.Amount, Rule: rule})
	}
	for _, c := range o.Categories {
		sc.Categories = append(sc.Categories, CategoryOverride(c))
	}
	return sc, nil
}

type scenarioSnapshot struct {
	V           int             `json:"v"`
	HouseholdID string          `json:"householdId,omitempty"`
	OwnerUserID string          `json:"ownerUserId,omitempty"`
	Name        string          `json:"name"`
	Overrides   json.RawMessage `json:"overrides"`
	DeletedAt   int64           `json:"deletedAt,omitempty"`
}

func scenarioSnap(r store.ScenarioRow) scenarioSnapshot {
	return scenarioSnapshot{V: 1, HouseholdID: r.HouseholdID, OwnerUserID: r.OwnerUserID, Name: r.Name,
		Overrides: json.RawMessage(r.Overrides), DeletedAt: r.DeletedAt}
}

// scenario reads a Scenario the actor can see (its Household's Members, or its owner), not deleted.
func (sc scope) scenario(ctx context.Context, id string) (store.ScenarioRow, error) {
	r, err := sc.l.Scenario(ctx, id)
	switch {
	case err != nil:
		return r, notFound(err)
	case r.DeletedAt != 0, !sc.seesLine(r.OwnerUserID, r.HouseholdID):
		return r, ErrNotFound
	}
	return r, nil
}

// overridesOf checks in against tree t and encodes it. A new line gets a fresh id; a line replacing a charge
// takes the charge's id.
func overridesOf(ctx context.Context, sc scope, t tree, in ScenarioInput) (string, error) {
	switch {
	case !validText(strings.TrimSpace(in.Name), 100) || strings.TrimSpace(in.Name) == "":
		return "", invalid("name")
	case len(in.Lines) > MaxScenarioLines:
		return "", invalid("lines: at most 200")
	case len(in.RemoveChargeIDs) > maxRemoved:
		return "", invalid("removeChargeIds: at most 1000")
	}
	seen := map[string]bool{}
	ref := func(id string) error {
		if seen[id] {
			return invalid("charge %q appears twice", id)
		}
		seen[id] = true
		c, err := sc.charge(ctx, id, false)
		if err != nil {
			return err
		}
		if !t.ownsLine(c.OwnerUserID, c.HouseholdID) {
			return invalid("charge %q is not of this scenario's household (or personal plan)", id)
		}
		return nil
	}
	o := overrides{V: 1, Remove: []string{}, Lines: []overrideLine{}}
	for _, id := range in.RemoveChargeIDs {
		if err := ref(id); err != nil {
			return "", err
		}
		o.Remove = append(o.Remove, id)
	}
	for i, l := range in.Lines {
		name := strings.TrimSpace(l.Name)
		switch {
		case name == "" || !validText(name, 191):
			return "", invalid("lines[%d].name", i)
		case l.Kind != LineIncome && l.Kind != LineCharge:
			return "", invalid("lines[%d].kind", i)
		case l.Amount == (money.Amount{}) || l.Amount.Minor() <= 0 || l.Amount.Minor() > MaxLineMinor:
			return "", invalid("lines[%d].amount: positive, at most %d minor units", i, int64(MaxLineMinor))
		}
		if err := schedule.Validate(l.Rule); err != nil {
			return "", invalid("lines[%d].schedule: %s", i, strings.TrimPrefix(err.Error(), "schedule: "))
		}
		id := newID()
		if l.ChargeID != "" {
			if err := ref(l.ChargeID); err != nil {
				return "", err
			}
			id = l.ChargeID
		}
		o.Lines = append(o.Lines, overrideLine{ID: id, ChargeID: l.ChargeID, Name: name, Kind: l.Kind, Amount: l.Amount,
			Every: l.Rule.Every, Unit: unitNames[l.Rule.Unit], DayMode: dayModeNames[l.Rule.DayMode],
			Start: l.Rule.Anchor.String(), End: ruleEnd(l.Rule), Count: l.Rule.Count})
	}
	if len(in.Categories) > MaxScenarioLines {
		return "", invalid("categories: at most 200")
	}
	cats := map[string]bool{}
	for i, c := range in.Categories {
		code := ""
		if c.Amount != (money.Amount{}) {
			code = c.Amount.Currency().Code()
		}
		switch {
		case c.Amount == (money.Amount{}) || c.Amount.Minor() < 0 || c.Amount.Minor() > MaxLineMinor:
			return "", invalid("categories[%d].amount: at most %d minor units, not negative", i, int64(MaxLineMinor))
		case cats[c.CategoryID+"/"+code]:
			return "", invalid("categories[%d]: category %q appears twice in %s", i, c.CategoryID, code)
		}
		cats[c.CategoryID+"/"+code] = true
		row, err := sc.category(ctx, c.CategoryID)
		if err != nil {
			return "", err
		}
		if t.householdID != "" && !t.ownsCategory(row) {
			return "", invalid("categories[%d]: category is not of this scenario's household (or personal plan)", i)
		}
		o.Categories = append(o.Categories, overrideCategory(c))
	}
	b, err := json.Marshal(o)
	return string(b), err
}

// CreateScenario creates a Scenario of a Household (any Member) or a personal one (householdID "").
func (s *Service) CreateScenario(ctx context.Context, actor string, in ScenarioInput) (Scenario, error) {
	var row store.ScenarioRow
	err := s.write(ctx, actor, func(sc scope) error {
		t, err := sc.tree(ctx, in.HouseholdID)
		if err != nil {
			return err
		}
		ov, err := overridesOf(ctx, sc, t, in)
		if err != nil {
			return err
		}
		live, total, err := sc.l.CountScenarios(ctx, t.householdID, t.owner)
		if err != nil {
			return err
		}
		if live >= MaxScenarios || total >= MaxScenariosTotal {
			return conflict("too many scenarios (at most 100, and 1000 including deleted ones)")
		}
		now := s.now().Unix()
		row = store.ScenarioRow{ID: newID(), HouseholdID: t.householdID, OwnerUserID: t.owner, Name: strings.TrimSpace(in.Name),
			Overrides: ov, CreatedBy: actor, CreatedAt: now, UpdatedAt: now}
		if err := sc.l.InsertScenario(ctx, row); err != nil {
			return err
		}
		return s.audit(ctx, sc, "scenario", row.ID, "create", nil, scenarioSnap(row))
	})
	if err != nil {
		return Scenario{}, err
	}
	return scenarioOf(row)
}

// GetScenario is one Scenario the actor can see.
func (s *Service) GetScenario(ctx context.Context, actor, id string) (Scenario, error) {
	var row store.ScenarioRow
	err := s.read(ctx, actor, func(sc scope) error {
		var err error
		row, err = sc.scenario(ctx, id)
		return err
	})
	if err != nil {
		return Scenario{}, err
	}
	return scenarioOf(row)
}

// Scenarios lists the Scenarios of a Household (any Member) or the actor's personal ones, by name.
func (s *Service) Scenarios(ctx context.Context, actor, householdID string) ([]Scenario, error) {
	out := []Scenario{}
	err := s.read(ctx, actor, func(sc scope) error {
		t, err := sc.tree(ctx, householdID)
		if err != nil {
			return err
		}
		rows, err := sc.l.Scenarios(ctx, t.householdID, t.owner)
		for _, r := range rows {
			x, err := scenarioOf(r)
			if err != nil {
				return err
			}
			out = append(out, x)
		}
		return err
	})
	return out, err
}

// UpdateScenario replaces a Scenario's name and overrides (any Member for a Household's); its tree stays (a
// different HouseholdID is ErrInvalid).
func (s *Service) UpdateScenario(ctx context.Context, actor, id string, in ScenarioInput) (Scenario, error) {
	var row store.ScenarioRow
	err := s.write(ctx, actor, func(sc scope) error {
		before, err := sc.scenario(ctx, id)
		if err != nil {
			return err
		}
		if in.HouseholdID != "" && in.HouseholdID != before.HouseholdID {
			return invalid("householdId: a scenario stays in its household (or personal plan)")
		}
		t := tree{householdID: before.HouseholdID, owner: before.OwnerUserID}
		ov, err := overridesOf(ctx, sc, t, in)
		if err != nil {
			return err
		}
		row = before
		row.Name, row.Overrides, row.UpdatedAt = strings.TrimSpace(in.Name), ov, s.now().Unix()
		if err := sc.l.UpdateScenario(ctx, row); err != nil {
			return err
		}
		return s.audit(ctx, sc, "scenario", id, "update", scenarioSnap(before), scenarioSnap(row))
	})
	if err != nil {
		return Scenario{}, err
	}
	return scenarioOf(row)
}

// DeleteScenario soft-deletes a Scenario; its History stays.
func (s *Service) DeleteScenario(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		before, err := sc.scenario(ctx, id)
		if err != nil {
			return err
		}
		after := before
		after.DeletedAt, after.UpdatedAt = s.now().Unix(), s.now().Unix()
		if err := sc.l.UpdateScenario(ctx, after); err != nil {
			return err
		}
		return s.audit(ctx, sc, "scenario", id, "delete", scenarioSnap(before), scenarioSnap(after))
	})
}

// ScenarioHistory is the audit trail of a Scenario (deleted ones included), newest first.
func (s *Service) ScenarioHistory(ctx context.Context, actor, id string) ([]AuditEntry, error) {
	return s.ownedHistory(ctx, actor, "scenario", id)
}

// ScenarioEvaluation is a Scenario against its tree's base plan for a month. Ignored lists the charge ids the
// Scenario refers to that are no longer in the plan (deleted, archived or moved since): their overrides are
// left out.
type ScenarioEvaluation struct {
	forecast.ScenarioResult
	Ignored []string
}

// EvaluateScenario evaluates a Scenario for a month (forecast.EvaluateScenario).
func (s *Service) EvaluateScenario(ctx context.Context, actor, id string, month Month) (ScenarioEvaluation, error) {
	out := ScenarioEvaluation{Ignored: []string{}}
	y, m, err := month.parse()
	if err != nil {
		return out, err
	}
	err = s.readTx(ctx, actor, func(sc scope) error {
		row, err := sc.scenario(ctx, id)
		if err != nil {
			return err
		}
		t, err := sc.tree(ctx, row.HouseholdID)
		if err != nil {
			return err
		}
		p, _, err := plan(ctx, sc, t, month)
		if err != nil {
			return err
		}
		inPlan, aside := map[string]bool{}, map[string]bool{}
		for _, l := range p.Lines {
			inPlan[l.ID], aside[l.ID] = true, !l.Whole
		}
		scen, err := scenarioOf(row)
		if err != nil {
			return err
		}
		if err := sc.convertScenario(ctx, t, month, &scen); err != nil {
			return err
		}
		var fs forecast.Scenario
		for _, id := range scen.RemoveChargeIDs {
			if !inPlan[id] {
				out.Ignored = append(out.Ignored, id)
				continue
			}
			fs.Remove = append(fs.Remove, id)
		}
		for _, l := range scen.Lines {
			if l.ChargeID != "" && !inPlan[l.ChargeID] {
				out.Ignored = append(out.Ignored, l.ChargeID)
				continue
			}
			kind := forecast.Income
			if l.Kind == LineCharge {
				kind = forecast.Charge
			}
			// a replaced charge stays set aside if it was; a new line counts where it falls due
			fs.Set = append(fs.Set, forecast.Line{ID: l.ID, Kind: kind, Amount: l.Amount, Rule: l.Rule, Whole: !aside[l.ID]})
		}
		out.ScenarioResult, err = forecast.EvaluateScenario(p, fs, y, m)
		return forecastError(err)
	})
	return out, err
}

// convertScenario converts the amounts typed in a Scenario into its tree's currency, as the month's charges are.
func (sc scope) convertScenario(ctx context.Context, t tree, month Month, s *Scenario) error {
	conv := sc.converter(ctx, t)
	_, rateDay := month.bounds()
	var err error
	for i := range s.Lines {
		if s.Lines[i].Amount, _, err = conv.convert(s.Lines[i].Amount, rateDay); err != nil {
			return err
		}
	}
	// one category may have an amount per currency: they add up once converted
	kept := make([]CategoryOverride, 0, len(s.Categories))
	for _, o := range s.Categories {
		if o.Amount, _, err = conv.convert(o.Amount, rateDay); err != nil {
			return err
		}
		i := slices.IndexFunc(kept, func(k CategoryOverride) bool {
			return k.CategoryID == o.CategoryID && k.Amount.Currency() == o.Amount.Currency()
		})
		if i < 0 {
			kept = append(kept, o)
		} else if kept[i].Amount, err = kept[i].Amount.Add(o.Amount); err != nil {
			return forecastError(err)
		}
	}
	s.Categories = kept
	return nil
}

// forecastError: the plan's inputs are checked when written, so what forecast still refuses (a month's sum
// overflowing int64) is the request's numbers: ErrInvalid.
func forecastError(err error) error {
	if err == nil {
		return nil
	}
	return invalid("%v", err)
}
