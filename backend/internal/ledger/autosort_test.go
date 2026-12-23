package ledger_test

import (
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

func TestSortingLeavesWhatWasSettledWithAFormerMember(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	acc := f.account("ann", "", "Ann", "EUR")
	shared := true
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -10000), Date: "2026-11-18", HouseholdID: h.ID,
		Shared: &shared, Description: "IGA EXTRA 8421"})
	f.now = f.now.AddDate(0, 0, 1)
	f.forgive(h, "ann", "bob")
	f.now = f.now.AddDate(0, 0, 1)
	if err := f.l.RemoveMember(ctx, "ann", h.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.AddDate(0, 0, 5)
	must[ledger.SortResult](t)(f.l.Sort(ctx, "ann"))
	for _, m := range must[ledger.Balances](t)(f.l.Balances(ctx, "ann", h.ID)).Members {
		if m.Net.Minor() != 0 {
			t.Errorf("%s: balance %d after sorting", m.ID, m.Net.Minor())
		}
	}
}
