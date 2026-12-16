package ledger

import (
	"context"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/schedule"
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

// Projection is the expected balance of an Account from today on: its balance and the open Due items of the Recurring
// charges attached to it, nothing else. Points has today, then each day something happens. Lowest is the first lowest
// point after today's. NotIncluded counts the active charges of the same tree that name no Account.
type Projection struct {
	Points      []ProjectionPoint
	Lowest      ProjectionPoint
	Items       []DueItem
	NotIncluded int
}

// project applies due items to a starting balance, day by day. Items of the past are still to be paid: they count today.
func project(start money.Amount, today Date, items []DueItem) ([]ProjectionPoint, ProjectionPoint, error) {
	sort.SliceStable(items, func(i, j int) bool { return items[i].Date < items[j].Date })
	points, bal := []ProjectionPoint{{today, start}}, start
	var err error
	for _, it := range items {
		if bal, err = bal.Add(it.Amount); err != nil {
			return nil, ProjectionPoint{}, err
		}
		day := max(it.Date, today)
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
	for _, it := range items {
		open := it.State == Due || it.State == Overdue || it.State == Upcoming
		if attached[it.ChargeID] && open && it.Amount.Currency() == acc.Balance.Currency() {
			out.Items = append(out.Items, it)
		}
	}
	out.Points, out.Lowest, err = project(acc.Balance, Date(today), out.Items)
	if err != nil {
		return out, forecastError(err)
	}
	return out, nil
}
