package fx_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/fx"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

var ctx = context.Background()

func newService(t *testing.T, sources ...fx.Source) (*fx.Service, *store.Store) {
	t.Helper()
	st, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := func() time.Time { return time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC) }
	return fx.New(st, fx.Options{Sources: sources, Now: now}), st
}

func boc(obs ...fx.Observation) *fx.Fake { return &fx.Fake{SourceName: "boc", Obs: obs} }
func o(date, from, to, rate string) fx.Observation {
	return fx.Observation{Date: date, From: from, To: to, Rate: rate}
}

func rate(t *testing.T, s *fx.Service, hh, from, to, date string) fx.Quote {
	t.Helper()
	q, err := s.Rate(ctx, hh, from, to, date)
	if err != nil {
		t.Fatalf("Rate(%s, %s, %s): %v", from, to, date, err)
	}
	return q
}

func TestRateDirectInverseAndFallbackToThePreviousBusinessDay(t *testing.T) {
	s, _ := newService(t, boc(o("2026-11-13", "USD", "CAD", "1.4257"), o("2026-11-16", "USD", "CAD", "1.4200")))
	if err := s.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if q := rate(t, s, "", "USD", "CAD", "2026-11-16"); q.Rate.String() != "1.42" || q.Date != "2026-11-16" || q.Source != "boc" {
		t.Fatalf("direct = %v", q)
	}
	// Saturday 14 falls back to Friday 13
	if q := rate(t, s, "", "USD", "CAD", "2026-11-14"); q.Rate.String() != "1.4257" || q.Date != "2026-11-13" {
		t.Fatalf("weekend = %v", q)
	}
	// the inverse is rounded to 16 decimals
	if q := rate(t, s, "", "CAD", "USD", "2026-11-16"); q.Rate.String() != "0.7042253521126761" {
		t.Fatalf("inverse = %v", q.Rate)
	}
	if q := rate(t, s, "", "CAD", "CAD", "2026-11-16"); q.Rate.String() != "1" || q.Source != "identity" {
		t.Fatalf("identity = %v", q)
	}
	// older than the 10 days of fallback, or before any data
	if _, err := s.Rate(ctx, "", "USD", "CAD", "2026-12-01"); !errors.Is(err, fx.ErrNoRate) {
		t.Fatalf("stale err = %v", err)
	}
	if _, err := s.Rate(ctx, "", "USD", "CAD", "2020-01-01"); !errors.Is(err, fx.ErrNoRate) {
		t.Fatalf("early err = %v", err)
	}
	if _, err := s.Rate(ctx, "", "USD", "GBP", "2026-11-16"); !errors.Is(err, fx.ErrNoRate) {
		t.Fatalf("unknown pair err = %v", err)
	}
}

func TestRateCrossThroughCADOrEUR(t *testing.T) {
	ecb := &fx.Fake{SourceName: "ecb", Obs: []fx.Observation{o("2026-11-16", "EUR", "CAD", "9"),
		o("2026-11-16", "EUR", "GBP", "0.8"), o("2026-11-16", "EUR", "JPY", "160")}}
	// the ECB's EUR/CAD is ignored: CAD pairs come from the Bank of Canada
	s, _ := newService(t, boc(o("2026-11-13", "USD", "CAD", "1.5"), o("2026-11-16", "EUR", "CAD", "1.5")), ecb)
	if err := s.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	// USD → EUR: through CAD (USD→CAD × CAD→EUR): 1.5 × (1/1.5 rounded to 16 decimals), exact product
	q := rate(t, s, "", "USD", "EUR", "2026-11-16")
	if q.Source != "cross" || q.Date != "2026-11-13" || q.Rate.String() != "1.00000000000000005" {
		t.Fatalf("cross CAD = %v", q)
	}
	// GBP → JPY: through EUR, exact: (1/0.8) × 160 = 1.25 × 160
	q = rate(t, s, "", "GBP", "JPY", "2026-11-16")
	if q.Source != "cross" || q.Rate.String() != "200" {
		t.Fatalf("cross EUR = %v", q)
	}
}

func TestForcedRateOverridesAutomaticForItsHouseholdOnly(t *testing.T) {
	s, st := newService(t, boc(o("2026-11-16", "USD", "CAD", "1.42")))
	if err := s.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(ctx, store.NewUser{User: store.User{ID: "u", Login: "u", DisplayName: "u", Locale: "en",
		CreatedAt: 1, UpdatedAt: 1}, SkipInvitation: true}); err != nil {
		t.Fatal(err)
	}
	err := st.LedgerWrite(ctx, func(l store.Ledger) error {
		for _, id := range []string{"h1", "h2"} {
			if err := l.InsertHousehold(ctx, store.HouseholdRow{ID: id, Name: id, ReferenceCurrency: "CAD", CreatedAt: 1, UpdatedAt: 1}); err != nil {
				return err
			}
		}
		return l.PutHouseholdFXRate(ctx, store.HouseholdFXRow{HouseholdID: "h1", From: "USD", To: "CAD", Rate: "1.40", UpdatedAt: 1})
	})
	if err != nil {
		t.Fatal(err)
	}
	if q := rate(t, s, "h1", "USD", "CAD", "2026-11-16"); q.Rate.String() != "1.4" || q.Source != "manual" {
		t.Fatalf("forced = %v", q)
	}
	// forced rates have no date: also a date with no automatic rate, and in the other direction
	if q := rate(t, s, "h1", "USD", "CAD", "2030-01-01"); q.Rate.String() != "1.4" {
		t.Fatalf("forced undated = %v", q)
	}
	if q := rate(t, s, "h1", "CAD", "USD", "2026-11-16"); q.Rate.String() != "0.7142857142857143" || q.Source != "manual" {
		t.Fatalf("forced inverse = %v", q)
	}
	if q := rate(t, s, "h2", "USD", "CAD", "2026-11-16"); q.Rate.String() != "1.42" || q.Source != "boc" {
		t.Fatalf("other household = %v", q)
	}
}

func TestConvertRoundsOnceHalfToEven(t *testing.T) {
	s, _ := newService(t, boc(o("2026-11-16", "USD", "CAD", "1.5")))
	if err := s.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	q := rate(t, s, "", "USD", "CAD", "2026-11-16")
	for _, c := range []struct{ minor, want int64 }{{1, 2}, {3, 4}, {5, 8}, {-3, -4}, {-1, -2}, {10000, 15000}} {
		a, _ := money.New(c.minor, "USD")
		got, err := a.Convert(q.Rate, "CAD")
		if err != nil || got.Minor() != c.want || got.Currency().Code() != "CAD" {
			t.Errorf("%d USD cents × 1.5 = %v, %v; want %d", c.minor, got, err, c.want)
		}
	}
	// the exact rate decides: 1.4181 × 100.00 = 141.81, no drift from float
	q2, _ := money.ParseRate("1.4181")
	a, _ := money.New(10000, "USD")
	if got, _ := a.Convert(q2, "CAD"); got.Minor() != 14181 {
		t.Errorf("got %v", got)
	}
}

func TestRefreshBackfillsThenOnlyAsksForTheRecentDaysAndSurvivesAFailingSource(t *testing.T) {
	b := boc(o("2026-11-16", "USD", "CAD", "1.42"), o("2026-11-17", "USD", "CAD", "1.43"),
		o("2026-11-25", "USD", "CAD", "9")) // in the future: ignored
	bad := &fx.Fake{SourceName: "ecb", Err: errors.New("down")}
	s, _ := newService(t, b, bad)
	err := s.Refresh(ctx)
	if err == nil {
		t.Fatal("want the ecb error")
	}
	if q := rate(t, s, "", "USD", "CAD", "2026-11-17"); q.Rate.String() != "1.43" {
		t.Fatalf("boc not stored despite ecb failing: %v", q)
	}
	if q := rate(t, s, "", "USD", "CAD", "2026-11-25"); q.Date != "2026-11-17" {
		t.Fatalf("future rate stored: %v", q)
	}
	b.Obs[1].Rate = "1.44" // a correction inside the overlap window replaces the stored rate
	_ = s.Refresh(ctx)
	if q := rate(t, s, "", "USD", "CAD", "2026-11-17"); q.Rate.String() != "1.44" {
		t.Fatalf("not refreshed: %v", q)
	}
	if b.Since[0] != fx.BackfillFrom || b.Since[1] != "2026-11-10" {
		t.Fatalf("since = %v", b.Since)
	}
}
