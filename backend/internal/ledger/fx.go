package ledger

import (
	"context"
	"errors"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/fx"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Currency conversion of a tree's budget numbers (ADR 0012, 0025). A Household aggregates in its Reference currency, a
// personal tree in its User's (PersonalCurrency):
// each line in another currency is converted at the rate of its own date (a future date uses today's), one
// rounding per line, then summed. A line with no rate stays in its currency and is reported as Unconverted.

// converter converts amounts into a tree's Reference currency, remembering the rates it looked up.
type converter struct {
	ctx   context.Context
	r     fx.Reader
	hh    string
	ref   string
	today string
	cache map[[2]string]*decimal.Decimal // (currency, date); nil value: no rate
	used  *bool                          // set once an amount was converted (nil: nobody asks)
}

// converter is the converter of a tree; without a currency its convert leaves every amount as is.
func (sc scope) converter(ctx context.Context, t tree) *converter {
	return &converter{ctx: ctx, r: fx.StoreReader{L: sc.l}, hh: t.householdID, ref: t.currency, today: sc.clock.in(t.householdID),
		cache: map[[2]string]*decimal.Decimal{}, used: t.converted}
}

// rate is the rate of from into the Reference currency on date (capped at today); ok is false without one.
func (c *converter) rate(from, date string) (decimal.Decimal, bool, error) {
	if date > c.today {
		date = c.today
	}
	k := [2]string{from, date}
	if v, seen := c.cache[k]; seen {
		if v == nil {
			return decimal.Decimal{}, false, nil
		}
		return *v, true, nil
	}
	q, err := fx.Resolve(c.ctx, c.r, c.hh, from, c.ref, date)
	switch {
	case errors.Is(err, fx.ErrNoRate):
		c.cache[k] = nil
		return decimal.Decimal{}, false, nil
	case err != nil:
		return decimal.Decimal{}, false, err
	}
	c.cache[k] = &q.Rate
	return q.Rate, true, nil
}

// convert is a in the Reference currency at the rate of date; ok is false when no rate exists (a unchanged).
func (c *converter) convert(a money.Amount, date string) (money.Amount, bool, error) {
	if c.ref == "" || a.Currency().Code() == c.ref {
		return a, true, nil
	}
	rate, ok, err := c.rate(a.Currency().Code(), date)
	if err != nil || !ok {
		return a, false, err
	}
	out, err := a.Convert(rate, c.ref)
	if errors.Is(err, money.ErrOverflow) {
		return a, false, nil // too big to express: left out as unconverted, never a failure
	}
	if err == nil && c.used != nil {
		*c.used = true
	}
	return out, err == nil, err
}

// convertRows converts the lines of a tree into its Reference currency where a rate exists.
func (c *converter) convertRows(rows []store.SpendingRow) error {
	for i, r := range rows {
		if c.ref == "" || r.Currency == c.ref {
			continue
		}
		a, err := money.New(r.AmountMinor, r.Currency)
		if err != nil {
			return err
		}
		out, ok, err := c.convert(a, r.Date)
		if err != nil {
			return err
		}
		if ok {
			rows[i].AmountMinor, rows[i].Currency = out.Minor(), c.ref
		}
	}
	return nil
}

// --- Household rates

// Bounds of a forced rate.
var (
	MinForcedRate = decimal.New(1, -6)
	MaxForcedRate = decimal.New(1, 6)
)

// FXRate is what converts one currency into a Household's Reference currency today. Rate is "" when none is
// available (the lines in that currency stay Unconverted). Rate is shown to 10 decimals; a forced rate is exact.
type FXRate struct {
	Currency  string
	Reference string
	Rate      string
	Date      string // date of the automatic rate behind it ("" for a forced rate or none)
	Source    string // fx.SourceManual, SourceBoC, SourceECB or SourceCross; "" when none
	Forced    bool
}

// HouseholdFX lists the rates into the Reference currency of every currency the Household's joint Accounts,
// Shared lines and Recurring charges use, or that has a forced rate, by currency (Members).
func (s *Service) HouseholdFX(ctx context.Context, actor, householdID string) ([]FXRate, error) {
	out := []FXRate{}
	err := s.read(ctx, actor, func(sc scope) error {
		if err := sc.member(householdID); err != nil {
			return err
		}
		h, err := sc.l.Household(ctx, householdID)
		if err != nil {
			return notFound(err)
		}
		used, err := sc.l.HouseholdCurrencies(ctx, householdID)
		if err != nil {
			return err
		}
		forced, err := sc.l.HouseholdFXRates(ctx, householdID)
		if err != nil {
			return err
		}
		codes := map[string]bool{}
		for _, c := range used {
			codes[c] = true
		}
		for _, f := range forced {
			if f.To == h.ReferenceCurrency {
				codes[f.From] = true
			}
		}
		delete(codes, h.ReferenceCurrency)
		for _, code := range sortedCodes(codes) {
			e, err := sc.fxRate(ctx, householdID, code, h.ReferenceCurrency)
			if err != nil {
				return err
			}
			out = append(out, e)
		}
		return nil
	})
	return out, err
}

func (sc scope) fxRate(ctx context.Context, householdID, from, ref string) (FXRate, error) {
	e := FXRate{Currency: from, Reference: ref}
	q, err := fx.Resolve(ctx, fx.StoreReader{L: sc.l}, householdID, from, ref, sc.clock.in(householdID))
	switch {
	case errors.Is(err, fx.ErrNoRate):
		return e, nil
	case err != nil:
		return e, err
	}
	e.Rate, e.Date, e.Source, e.Forced = q.Rate.Round(10).String(), q.Date, q.Source, q.Source == fx.SourceManual
	if e.Forced {
		if r, err := sc.l.HouseholdFXRate(ctx, householdID, from, ref); err == nil {
			e.Rate = r.Rate
		}
	}
	return e, nil
}

// SetForcedRate forces the rate of a currency into the Household's Reference currency (Household admins):
// rate is a positive decimal, units of the Reference currency per one unit of currency. It overrides the
// automatic rates for every date.
func (s *Service) SetForcedRate(ctx context.Context, actor, householdID, currency, rate string) (FXRate, error) {
	var out FXRate
	err := s.write(ctx, actor, func(sc scope) error {
		if err := sc.admin(householdID); err != nil {
			return err
		}
		h, err := sc.l.Household(ctx, householdID)
		if err != nil {
			return notFound(err)
		}
		if _, err := money.ParseCurrency(currency); err != nil {
			return invalid("currency")
		}
		if currency == h.ReferenceCurrency {
			return invalid("currency: %s is the Reference currency", currency)
		}
		r, err := money.ParseRate(rate)
		if err != nil {
			return invalid("rate: %v", err)
		}
		if r.LessThan(MinForcedRate) || r.GreaterThan(MaxForcedRate) {
			return invalid("rate: between 0.000001 and 1000000")
		}
		if err := sc.l.PutHouseholdFXRate(ctx, store.HouseholdFXRow{HouseholdID: householdID, From: currency,
			To: h.ReferenceCurrency, Rate: rate, UpdatedBy: actor, UpdatedAt: s.now().Unix()}); err != nil {
			return err
		}
		out, err = sc.fxRate(ctx, householdID, currency, h.ReferenceCurrency)
		return err
	})
	return out, err
}

// ClearForcedRate removes the forced rate of a currency (Household admins); ErrNotFound when none.
func (s *Service) ClearForcedRate(ctx context.Context, actor, householdID, currency string) error {
	return s.write(ctx, actor, func(sc scope) error {
		if err := sc.admin(householdID); err != nil {
			return err
		}
		h, err := sc.l.Household(ctx, householdID)
		if err != nil {
			return notFound(err)
		}
		return notFound(sc.l.DeleteHouseholdFXRate(ctx, householdID, currency, h.ReferenceCurrency))
	})
}
