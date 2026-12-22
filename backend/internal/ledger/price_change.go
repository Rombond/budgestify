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

// priceChange is the change the matched Due items of a charge show on the civil date of now, oldest first in items;
// nil for none.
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
	// against the plan of today: a plan already updated has nothing left to say
	plan := c.AmountOn(now.Format(time.DateOnly))
	same := func(d store.DueItemRow) bool { return !apart(d.Tx.AmountMinor, price, samePricePerMille) }
	repeated := len(paid) > 1 && same(paid[len(paid)-2])
	differs := func(planned int64) bool {
		return apart(price, planned, jumpPerMille) || (repeated && apart(price, planned, changedPerMille))
	}
	// a payment of what was planned on its date says nothing of an amount that started since
	if !differs(plan) || !differs(c.AmountOn(last.Date)) {
		return nil
	}
	for _, a := range c.Amounts {
		if a.From > last.Date && !apart(price, a.Minor, changedPerMille) {
			return nil // a planned amount, paid early
		}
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
		out[i].PriceChange = priceChange(byID[out[i].ID], of[out[i].ID], sc.clock.local(out[i].HouseholdID))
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
		ch := priceChange(c, items, sc.clock.local(c.HouseholdID))
		if ch == nil {
			return conflict("the charge has no price change")
		}
		return sc.l.SetIgnoredPrice(ctx, id, ch.Amount.Minor())
	})
}

// AcceptPriceChange makes the price a charge now has its planned amount, from the Due item it was first paid on. The
// amounts planned for later dates stay.
func (s *Service) AcceptPriceChange(ctx context.Context, actor, id string) (RecurringCharge, error) {
	var out RecurringCharge
	err := s.write(ctx, actor, func(sc scope) error {
		before, err := sc.charge(ctx, id, false)
		if err != nil {
			return err
		}
		items, err := sc.l.AllDueItems(ctx, id)
		if err != nil {
			return err
		}
		ch := priceChange(before, items, sc.clock.local(before.HouseholdID))
		if ch == nil {
			return conflict("the charge has no price change")
		}
		today := sc.clock.in(before.HouseholdID)
		row := before
		row.Amounts = acceptedAmounts(before, ch.Amount.Minor(), string(ch.Since), today)
		row.AmountMinor = ch.Amount.Minor()
		if n := len(row.Amounts); n > 0 {
			row.AmountMinor = row.Amounts[n-1].Minor
		}
		row.UpdatedAt = s.now().Unix()
		if err := sc.l.UpdateRecurringCharge(ctx, row); err != nil {
			return err
		}
		if err := sc.l.SetChargeAmounts(ctx, id, row.Amounts); err != nil {
			return err
		}
		// History tells the amount that changed, not the last planned one
		was, is := before, row
		was.AmountMinor, is.AmountMinor = before.AmountOn(today), ch.Amount.Minor()
		out = chargeOf(row, today)
		return s.audit(ctx, sc, "recurring_charge", id, "update", chargeSnap(was), chargeSnap(is))
	})
	return out, err
}

// acceptedAmounts is the history of c once price applies from since on, up to the next amount planned after today;
// nil when a single amount is left.
func acceptedAmounts(c store.RecurringChargeRow, price int64, since, today string) []store.ChargeAmountRow {
	hist := c.Amounts
	if len(hist) == 0 {
		hist = []store.ChargeAmountRow{{Minor: c.AmountMinor}}
	}
	var out []store.ChargeAmountRow
	add := func(a store.ChargeAmountRow) {
		if len(out) == 0 {
			a.From = ""
		} else if out[len(out)-1].Minor == a.Minor {
			return
		}
		out = append(out, a)
	}
	for _, a := range hist {
		if since > c.StartDate && a.From < since {
			add(a)
		}
	}
	add(store.ChargeAmountRow{From: since, Minor: price})
	for _, a := range hist {
		if a.From > today && a.From > since {
			add(a)
		}
	}
	if len(out) == 1 {
		return nil
	}
	return out
}
