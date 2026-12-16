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
