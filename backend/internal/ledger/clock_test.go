package ledger_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

// At 9 pm on November 30 in Toronto it is already December 1 in UTC: a Household there is still on the 30th, one
// without a zone follows the server's (UTC here).
func TestTodayFollowsTheHouseholdsTimeZone(t *testing.T) {
	f := newFixture(t)
	f.now = time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	h := f.household()
	if h.Timezone != "UTC" {
		t.Fatalf("default zone = %q", h.Timezone)
	}
	acc := f.account("ann", h.ID, "Joint", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -100), Date: "2026-11-30"})
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -7), Date: "2026-12-01"})
	check := func(day string, balance int64) {
		t.Helper()
		if got := must[string](t)(f.l.Today(ctx, "ann", h.ID)); got != day {
			t.Errorf("today = %s, want %s", got, day)
		}
		for _, a := range must[[]ledger.Account](t)(f.l.AccountsWithBalance(ctx, "ann")) {
			if a.ID == acc.ID && a.Balance.Minor() != balance {
				t.Errorf("balance on %s = %d, want %d", day, a.Balance.Minor(), balance)
			}
		}
	}
	check("2026-12-01", -107)

	in := ledger.HouseholdInput{Name: h.Name, ReferenceCurrency: h.ReferenceCurrency, Timezone: "America/Toronto"}
	if got := must[ledger.Household](t)(f.l.UpdateHousehold(ctx, "ann", h.ID, in)); got.Timezone != "America/Toronto" {
		t.Fatalf("zone = %q", got.Timezone)
	}
	check("2026-11-30", -100)
	if got := must[string](t)(f.l.Today(ctx, "ann", "")); got != "2026-11-30" {
		t.Errorf("the personal tree follows the first Household, got %s", got)
	}

	in.Timezone = "" // unchanged
	if got := must[ledger.Household](t)(f.l.UpdateHousehold(ctx, "ann", h.ID, in)); got.Timezone != "America/Toronto" {
		t.Errorf("zone after an update without one = %q", got.Timezone)
	}
	for _, bad := range []string{"Mars/Olympus", "Local"} {
		in.Timezone = bad
		if _, err := f.l.UpdateHousehold(ctx, "ann", h.ID, in); !errors.Is(err, ledger.ErrInvalid) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

// At 8:30 pm in Toronto it is the next day in UTC: a Guest added then shares that evening's dinner, and someone who
// leaves that evening does not block a Split rule "from today".
func TestMembershipDaysFollowTheHouseholdsTimeZone(t *testing.T) {
	f := newFixture(t)
	f.now = time.Date(2026, 12, 1, 1, 30, 0, 0, time.UTC)
	trip := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Trip", ReferenceCurrency: "EUR",
		Kind: ledger.KindTrip, Timezone: "America/Toronto"}))
	paul := must[ledger.Guest](t)(f.l.CreateGuest(ctx, "ann", trip.ID, "Paul", ""))
	mine := f.account("ann", "", "Mine", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -10000), Date: "2026-11-30", HouseholdID: trip.ID, Shared: yes})
	b := must[ledger.Balances](t)(f.l.Balances(ctx, "ann", trip.ID))
	for _, m := range b.Members {
		if want := map[string]int64{"ann": 5000, paul.ID: -5000}[m.ID]; m.Net.Minor() != want {
			t.Errorf("%s = %d, want %d", m.Name, m.Net.Minor(), want)
		}
	}
	other := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Other", ReferenceCurrency: "EUR",
		Kind: ledger.KindTrip, Timezone: "America/Toronto"}))
	gone := must[ledger.Guest](t)(f.l.CreateGuest(ctx, "ann", other.ID, "Gone", ""))
	if err := f.l.RemoveGuest(ctx, "ann", other.ID, gone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.l.SetHouseholdSplitRule(ctx, "ann", other.ID, ledger.SplitRule{Kind: ledger.SplitEqual}, ""); err != nil {
		t.Errorf("a rule from today, after a departure the same evening: %v", err)
	}
}

// The chalet was paid before anyone thought of the app: a Guest added afterwards shares it, unless they say they came
// later. Once someone has left, nobody can be added before that day.
func TestGuestsCountFromTheBeginningOfATrip(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	trip := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Trip", ReferenceCurrency: "EUR",
		Kind: ledger.KindTrip}))
	mine := f.account("ann", "", "Mine", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -10000), Date: "2026-11-14", HouseholdID: trip.ID, Shared: yes})
	paul := must[ledger.Guest](t)(f.l.CreateGuest(ctx, "ann", trip.ID, "Paul", ""))
	late := must[ledger.Guest](t)(f.l.CreateGuest(ctx, "ann", trip.ID, "Late", "2026-11-16"))
	net := func() map[string]int64 {
		out := map[string]int64{}
		for _, m := range must[ledger.Balances](t)(f.l.Balances(ctx, "ann", trip.ID)).Members {
			out[m.ID] = m.Net.Minor()
		}
		return out
	}
	if got := net(); got["ann"] != 5000 || got[paul.ID] != -5000 || got[late.ID] != 0 {
		t.Fatalf("balances = %v", got)
	}
	if err := f.l.RemoveGuest(ctx, "ann", trip.ID, late.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.l.CreateGuest(ctx, "ann", trip.ID, "Zoe", "2026-11-10"); !errors.Is(err, ledger.ErrRuleBeforeDeparture) {
		t.Errorf("added before a departure: %v", err)
	}
	must[ledger.Guest](t)(f.l.CreateGuest(ctx, "ann", trip.ID, "Zoe", ""))
	if got := net(); got["ann"] != 5000 || got[paul.ID] != -5000 {
		t.Errorf("after a departure the past is kept: %v", got)
	}
}
