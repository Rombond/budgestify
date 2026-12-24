package ledger

import (
	"context"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/schedule"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Bounds of a projection, in days, and how far back an open Due item still counts as to be paid.
const (
	DefaultProjectionDays = 45
	MaxProjectionDays     = 120
	projectionLookback    = 60
)

// ProjectionPoint is the expected balance at the end of a day.
type ProjectionPoint struct {
	Date    Date
	Balance money.Amount
}

// movement is one amount applied to the projected balance on a date: an open Due item, or a Transaction
// dated to come on the Account.
type movement struct {
	Date   Date
	Amount money.Amount
}

// Projection is the expected balance of an Account from today on: its balance, the open Due items of the Recurring
// charges attached to it and the Transactions dated to come on it. Points has today, then each day something
// happens. Lowest is the first lowest point after today's. NotIncluded counts the active charges of the same tree
// that name no Account. Overdue counts the open Due items of the past that are past their Grace period and that
// no line on the Account could have settled: they are left out of the figure and counted here, the way NotIncluded
// counts charges that name no Account.
type Projection struct {
	Points      []ProjectionPoint
	Lowest      ProjectionPoint
	Items       []DueItem
	NotIncluded int
	Overdue     int
}

// project applies movements to a starting balance, day by day. Movements of the past are still to be paid: they
// count today.
func project(start money.Amount, today Date, movements []movement) ([]ProjectionPoint, ProjectionPoint, error) {
	sort.SliceStable(movements, func(i, j int) bool { return movements[i].Date < movements[j].Date })
	points, bal := []ProjectionPoint{{today, start}}, start
	var err error
	for _, m := range movements {
		if bal, err = bal.Add(m.Amount); err != nil {
			return nil, ProjectionPoint{}, err
		}
		day := max(m.Date, today)
		if last := &points[len(points)-1]; last.Date == day {
			last.Balance = bal
		} else {
			points = append(points, ProjectionPoint{day, bal})
		}
	}
	low := points[0]
	for _, p := range points {
		if p.Balance.Minor() < low.Balance.Minor() {
			low = p
		}
	}
	return points, low, nil
}

// couldSettle reports whether a line on the Account could have settled the item — the prudent reading of a bill
// paid but not matched: matchable (the line exists, is not deleted, is not a Transfer leg, is owned like the
// charge, is in the charge's currency and has the charge's sign) and of the exact amount, within the charge's
// Grace period of the item's date. It is a reading, not a certainty: anything off keeps the item counted.
func couldSettle(t store.TransactionRow, it DueItem, c store.RecurringChargeRow) bool {
	if !matchable(t, c) || t.AmountMinor != it.Amount.Minor() {
		return false
	}
	itemDate, ok := schedule.ParseDate(string(it.Date))
	if !ok {
		return false
	}
	lineDate, ok := schedule.ParseDate(t.Date)
	if !ok {
		return false
	}
	return lineDate.DaysUntil(itemDate) <= c.GraceDays && itemDate.DaysUntil(lineDate) <= c.GraceDays
}

// takeSettling finds the earliest line that could settle the item and is not used yet, and marks it used: a
// Transaction settles one Due item. Items taken by date, oldest first, leave the ones to come counted.
func takeSettling(lines []store.TransactionRow, used map[string]bool, it DueItem, c store.RecurringChargeRow) bool {
	best := -1
	for i, l := range lines {
		if !used[l.ID] && couldSettle(l, it, c) && (best < 0 || l.Date < lines[best].Date) {
			best = i
		}
	}
	if best < 0 {
		return false
	}
	used[lines[best].ID] = true
	return true
}

// ProjectAccount is the Projection of an Account the actor sees, over days. A joint Account only takes Shared charges, so
// nobody reads another Member's plans in it.
func (s *Service) ProjectAccount(ctx context.Context, actor, accountID string, days int) (Projection, error) {
	out := Projection{Items: []DueItem{}}
	if days == 0 {
		days = DefaultProjectionDays
	}
	if days < 1 || days > MaxProjectionDays {
		return out, invalid("days: 1 to %d", MaxProjectionDays)
	}
	acc, err := s.AccountWithBalance(ctx, actor, accountID)
	if err != nil {
		return out, err
	}
	if acc.BalanceIncomplete {
		return out, invalid("the account's lines add up to more than an amount can hold")
	}
	today, err := s.Today(ctx, actor, acc.HouseholdID)
	if err != nil {
		return out, err
	}
	charges, err := s.RecurringCharges(ctx, actor, "", false)
	if err != nil {
		return out, err
	}
	attached := map[string]bool{}
	for _, c := range charges {
		shared := c.OwnerUserID == ""
		switch {
		case acc.HouseholdID != "" && (!shared || c.HouseholdID != acc.HouseholdID):
		case c.AccountID == accountID:
			attached[c.ID] = true
		case c.AccountID == "" && (acc.HouseholdID != "" || !shared):
			out.NotIncluded++
		}
	}
	day, _ := schedule.ParseDate(today)
	items, err := s.DueItems(ctx, actor, DueFilter{From: dateOf(day.AddDays(-projectionLookback)), To: dateOf(day.AddDays(days))})
	if err != nil {
		return out, err
	}
	// The Account's lines around the window, read as the actor sees them — the same lines the balance is made
	// of, so a bill paid but not matched is not taken off twice — and the ones dated to come, which the balance
	// does not hold yet. As far back as twice the longest Grace period: an open item's date can reach back
	// that far when its grace period meets the window, and its line can be that much earlier.
	var chargeRows []store.RecurringChargeRow
	var lines []store.TransactionRow
	var stored []store.DueItemRow
	err = s.read(ctx, actor, func(sc scope) error {
		cr, err := sc.l.RecurringCharges(ctx, chargeFilter(sc))
		if err != nil {
			return err
		}
		q := sc.filter()
		q.AccountID = accountID
		q.From, q.To = string(dateOf(day.AddDays(-projectionLookback-2*MaxGraceDays))), string(dateOf(day.AddDays(days)))
		ls, err := sc.l.Transactions(ctx, q)
		if err != nil {
			return err
		}
		chargeRows, lines = cr, ls
		stored, err = sc.l.DueItems(ctx, chargeFilter(sc), "", "")
		return err
	})
	if err != nil {
		return out, err
	}
	byCharge := map[string]store.RecurringChargeRow{}
	for _, r := range chargeRows {
		byCharge[r.ID] = r
	}
	used := map[string]bool{} // lines that settle a Due item already, by a match or by the reading below
	for i := range stored {
		if c, ok := byCharge[stored[i].ChargeID]; ok && matched(&stored[i], c) {
			used[stored[i].TransactionID] = true
		}
	}
	var movements []movement
	for _, it := range items {
		open := it.State == Due || it.State == Overdue || it.State == Upcoming
		if !attached[it.ChargeID] || !open || it.Amount.Currency() != acc.Balance.Currency() {
			continue
		}
		c, ok := byCharge[it.ChargeID]
		switch {
		case ok && takeSettling(lines, used, it, c):
			// Paid but not matched: the line is on the Account already (in today's balance) or joins the
			// projection at its own date. Counting the item too would take the amount off twice.
		case it.State == Overdue:
			out.Overdue++ // past its Grace period with nothing that could settle it: left out, counted apart
		default:
			out.Items = append(out.Items, it)
			movements = append(movements, movement{Date: it.Date, Amount: it.Amount})
		}
	}
	for _, l := range lines {
		if l.Date > today && l.Currency == acc.Balance.Currency().Code() {
			amt, _ := money.New(l.AmountMinor, l.Currency) // currency validated on write
			movements = append(movements, movement{Date: Date(l.Date), Amount: amt})
		}
	}
	out.Points, out.Lowest, err = project(acc.Balance, Date(today), movements)
	if err != nil {
		return out, forecastError(err)
	}
	return out, nil
}
