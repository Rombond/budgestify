// Package fx resolves exchange rates (ADR 0012). Rate(from, to, date) answers with an exact decimal: a forced
// rate of the Household first, then the automatic history (Bank of Canada for CAD pairs, ECB for EUR pairs) on
// the date or the closest earlier one, then a cross rate through CAD or EUR. Converting an amount is
// money.Amount.Convert (one rounding, half to even); fx never rounds a rate except when inverting it.
package fx

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// ErrNoRate is returned when no rate can be found (or built) for a pair and date.
var ErrNoRate = errors.New("no exchange rate available")

// MaxStaleDays is how far back from a date an automatic rate is still taken (weekends and bank holidays).
const MaxStaleDays = 10

// InverseDecimals is the precision of an inverted rate (1 / rate), the only place a rate is rounded.
const InverseDecimals = 16

// Sources of a Quote.
const (
	SourceManual   = "manual" // a forced rate of the Household
	SourceBoC      = "boc"
	SourceECB      = "ecb"
	SourceCross    = "cross" // built from two rates through CAD or EUR
	SourceIdentity = "identity"
)

// pivots are the currencies cross rates go through, in order of preference.
var pivots = []string{"CAD", "EUR"}

// Observation is one published rate: Rate units of To per one From on Date ("YYYY-MM-DD").
type Observation struct {
	Date, From, To, Rate, Source string
}

// Quote is a resolved rate. Date is the date of the (oldest) automatic observation behind it, "" for a forced
// rate or the identity.
type Quote struct {
	Rate   decimal.Decimal
	Date   string
	Source string
}

// Reader is where Resolve finds stored rates.
type Reader interface {
	// Automatic is the stored rate of from→to on the latest date in [notBefore, onOrBefore].
	Automatic(ctx context.Context, from, to, onOrBefore, notBefore string) (Observation, bool, error)
	// Forced is the forced rate of from→to of a Household.
	Forced(ctx context.Context, householdID, from, to string) (string, bool, error)
}

// Resolve is the rate converting from into to on date for a Household (householdID "" uses automatic rates
// only). Same currency is 1. A forced rate applies whatever the date, in either direction.
func Resolve(ctx context.Context, r Reader, householdID, from, to, date string) (Quote, error) {
	if from == to {
		return Quote{Rate: decimal.NewFromInt(1), Source: SourceIdentity}, nil
	}
	day, err := time.Parse("2006-01-02", date)
	if err != nil {
		return Quote{}, fmt.Errorf("fx: bad date %q", date)
	}
	notBefore := day.AddDate(0, 0, -MaxStaleDays).Format("2006-01-02")
	if householdID != "" {
		if q, ok, err := forced(ctx, r, householdID, from, to); err != nil || ok {
			return q, err
		}
	}
	if q, ok, err := leg(ctx, r, from, to, date, notBefore); err != nil || ok {
		return q, err
	}
	for _, p := range pivots {
		if p == from || p == to {
			continue
		}
		a, ok, err := leg(ctx, r, from, p, date, notBefore)
		if err != nil || !ok {
			if err != nil {
				return Quote{}, err
			}
			continue
		}
		b, ok, err := leg(ctx, r, p, to, date, notBefore)
		if err != nil {
			return Quote{}, err
		}
		if !ok {
			continue
		}
		d := a.Date
		if b.Date < d {
			d = b.Date
		}
		return Quote{Rate: a.Rate.Mul(b.Rate), Date: d, Source: SourceCross}, nil
	}
	return Quote{}, fmt.Errorf("%w: %s to %s on %s", ErrNoRate, from, to, date)
}

func forced(ctx context.Context, r Reader, hh, from, to string) (Quote, bool, error) {
	if s, ok, err := r.Forced(ctx, hh, from, to); err != nil || ok {
		if err != nil {
			return Quote{}, false, err
		}
		d, err := money.ParseRate(s)
		return Quote{Rate: d, Source: SourceManual}, err == nil, err
	}
	s, ok, err := r.Forced(ctx, hh, to, from)
	if err != nil || !ok {
		return Quote{}, false, err
	}
	d, err := money.ParseRate(s)
	if err != nil {
		return Quote{}, false, err
	}
	return Quote{Rate: invert(d), Source: SourceManual}, true, nil
}

// leg is the stored rate of from→to, or the inverse of to→from.
func leg(ctx context.Context, r Reader, from, to, date, notBefore string) (Quote, bool, error) {
	o, ok, err := r.Automatic(ctx, from, to, date, notBefore)
	if err != nil {
		return Quote{}, false, err
	}
	if ok {
		d, err := money.ParseRate(o.Rate)
		return Quote{Rate: d, Date: o.Date, Source: o.Source}, err == nil, err
	}
	o, ok, err = r.Automatic(ctx, to, from, date, notBefore)
	if err != nil || !ok {
		return Quote{}, false, err
	}
	d, err := money.ParseRate(o.Rate)
	if err != nil {
		return Quote{}, false, err
	}
	return Quote{Rate: invert(d), Date: o.Date, Source: o.Source}, true, nil
}

func invert(d decimal.Decimal) decimal.Decimal {
	return decimal.NewFromInt(1).DivRound(d, InverseDecimals)
}

// StoreReader reads rates from the database.
type StoreReader struct{ L store.Ledger }

// Automatic implements Reader.
func (s StoreReader) Automatic(ctx context.Context, from, to, onOrBefore, notBefore string) (Observation, bool, error) {
	r, err := s.L.FXRateOnOrBefore(ctx, from, to, onOrBefore, notBefore)
	if errors.Is(err, store.ErrNotFound) {
		return Observation{}, false, nil
	}
	return Observation{Date: r.Date, From: r.From, To: r.To, Rate: r.Rate, Source: r.Source}, err == nil, err
}

// Forced implements Reader.
func (s StoreReader) Forced(ctx context.Context, householdID, from, to string) (string, bool, error) {
	r, err := s.L.HouseholdFXRate(ctx, householdID, from, to)
	if errors.Is(err, store.ErrNotFound) {
		return "", false, nil
	}
	return r.Rate, err == nil, err
}
