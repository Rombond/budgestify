package ledger

import (
	"context"
	"math/big"
	"time"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/schedule"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// A charge changed price when its last two payments agree with each other (within samePricePerMille) and differ from the
// plan by more than changedPerMille, or at once when the last one differs by more than jumpPerMille: two in a row keep
// the noise of a variable bill out.
const (
	samePricePerMille = 10
	changedPerMille   = 20
	jumpPerMille      = 150
)

// PriceChange is what a charge now really costs, against its plan: Amount (its sign is the charge's) since the Due item
// of Since, and the difference over a year (positive: more money in, or less out).
type PriceChange struct {
	Amount money.Amount
	Since  Date
	Yearly money.Amount
}

// apart reports whether a and b differ by more than perMille of b.
func apart(a, b int64, perMille int64) bool {
	diff := new(big.Int).Abs(new(big.Int).Sub(big.NewInt(a), big.NewInt(b)))
	return diff.Mul(diff, big.NewInt(1000)).Cmp(new(big.Int).Mul(new(big.Int).Abs(big.NewInt(b)), big.NewInt(perMille))) > 0
}

// priceChange is the change the matched Due items of a charge show, oldest first in items; nil for none.
func priceChange(c store.RecurringChargeRow, items []store.DueItemRow, now time.Time) *PriceChange {
	if c.AmountVaries || c.Archived {
		return nil
	}
	var paid []store.DueItemRow
	for i := range items {
		if matched(&items[i], c) {
			paid = append(paid, items[i])
		}
	}
	if len(paid) == 0 {
		return nil
	}
	last := paid[len(paid)-1]
	price := last.Tx.AmountMinor
	// against the plan as it is now: a plan already updated has nothing left to say
	plan := c.AmountMinor
	same := func(d store.DueItemRow) bool { return !apart(d.Tx.AmountMinor, price, samePricePerMille) }
	repeated := len(paid) > 1 && same(paid[len(paid)-2])
	if !apart(price, plan, jumpPerMille) && (!repeated || !apart(price, plan, changedPerMille)) {
		return nil
	}
	if c.IgnoredPriceMinor != 0 && !apart(price, c.IgnoredPriceMinor, samePricePerMille) {
		return nil
	}
	since := last
	for i := len(paid) - 2; i >= 0 && same(paid[i]); i-- {
		since = paid[i]
	}
	a, err := money.New(price, c.Currency)
	if err != nil {
		return nil
	}
	p, _ := money.New(plan, c.Currency)
	diff, err := a.Sub(p)
	if err != nil {
		return nil
	}
	num, den, err := schedule.PerMonth(ruleOf(c), now.Year(), now.Month())
	if err != nil {
		return nil
	}
	yearly, err := money.MulRatio(diff, 12*num, den)
	if err != nil {
		return nil
	}
	return &PriceChange{Amount: a, Since: Date(since.Date), Yearly: yearly}
}

// withPriceChanges sets PriceChange on charges read with filter f.
func (s *Service) withPriceChanges(ctx context.Context, sc scope, f store.ChargeFilter, rows []store.RecurringChargeRow, out []RecurringCharge) error {
	items, err := sc.l.DueItems(ctx, f, "", "")
	if err != nil {
		return err
	}
	of := map[string][]store.DueItemRow{}
	for _, d := range items { // by charge then date
		of[d.ChargeID] = append(of[d.ChargeID], d)
	}
	byID := map[string]store.RecurringChargeRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	for i := range out {
		out[i].PriceChange = priceChange(byID[out[i].ID], of[out[i].ID], s.now())
	}
	return nil
}

// IgnorePriceChange stops flagging the price a charge now has; another one is flagged again.
func (s *Service) IgnorePriceChange(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		c, err := sc.charge(ctx, id, false)
		if err != nil {
			return err
		}
		items, err := sc.l.AllDueItems(ctx, id)
		if err != nil {
			return err
		}
		ch := priceChange(c, items, s.now())
		if ch == nil {
			return conflict("the charge has no price change")
		}
		return sc.l.SetIgnoredPrice(ctx, id, ch.Amount.Minor())
	})
}
