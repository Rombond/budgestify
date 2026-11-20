package ledger_test

import (
	"fmt"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/merchant"
	"github.com/Rombond/budgestify/backend/internal/store"
)

func TestMerchantKeyIsWrittenOnRecordAndUpdateAndFiltersTheList(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	in := func(desc string, minor int64) ledger.TransactionInput {
		return ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, minor), Date: "2026-11-02", Description: desc}
	}
	a := f.record("ann", in("ACHAT PAR CARTE: COUCHE-TARD #1234 MONTREAL QC", -450))
	f.record("ann", in("Couche-Tard 88 LAVAL", -300))
	b := f.record("ann", in("garage", -9000))
	if a.MerchantKey != "COUCHE TARD" || a.Merchant != "Couche Tard" {
		t.Fatalf("record: key %q label %q", a.MerchantKey, a.Merchant)
	}
	got := must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{MerchantKey: "COUCHE TARD"}))
	if len(got.Transactions) != 2 {
		t.Fatalf("merchant filter = %d lines, want 2", len(got.Transactions))
	}
	// an update that changes the description changes the key
	u := must[ledger.Transaction](t)(f.l.Update(ctx, "ann", b.ID, in("SQ *BLUE BOTTLE COFFEE", -9000)))
	if u.MerchantKey != "BLUE BOTTLE COFFEE" {
		t.Fatalf("update key = %q", u.MerchantKey)
	}
	// another User never sees the lines through the filter
	if p := must[ledger.Page](t)(f.l.Transactions(ctx, "bob", ledger.Filter{MerchantKey: "COUCHE TARD"})); len(p.Transactions) != 0 {
		t.Fatalf("bob sees %d lines", len(p.Transactions))
	}
}

func TestUncategorisedFilterSkipsCategorisedLinesAndTransferLegs(t *testing.T) {
	f := newFixture(t)
	a, b := f.account("ann", "", "A", "EUR"), f.account("ann", "", "B", "EUR")
	cat := f.newCategory("ann", "", "Food")
	f.record("ann", ledger.TransactionInput{AccountID: a.ID, Amount: eur(t, -100), Date: "2026-11-02", Description: "x", CategoryID: cat})
	open := f.record("ann", ledger.TransactionInput{AccountID: a.ID, Amount: eur(t, -200), Date: "2026-11-02", Description: "y"})
	must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", ledger.TransferInput{FromAccountID: a.ID, ToAccountID: b.ID, Amount: eur(t, 500), Date: "2026-11-02"}))
	p := must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{Uncategorised: true}))
	if len(p.Transactions) != 1 || p.Transactions[0].ID != open.ID {
		t.Fatalf("uncategorised = %+v", p.Transactions)
	}
}

func TestRekeyRecomputesKeysOnAVersionChangeInPages(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	const n = 1005 // more than one page
	err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		for i := 0; i < n; i++ {
			row := store.TransactionRow{ID: fmt.Sprintf("t%05d", i), AccountID: acc.ID, AmountMinor: -100, Currency: "EUR",
				Date: "2026-11-02", Description: fmt.Sprintf("SQ *BLUE BOTTLE #%d", i), OwnerUserID: "ann", Tags: []string{},
				CreatedAt: 1, UpdatedAt: 1} // no key: as lines before migration 018
			if err := l.InsertTransaction(ctx, row); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := must[int](t)(f.l.RekeyMerchants(ctx)); got != n {
		t.Fatalf("changed = %d, want %d", got, n)
	}
	if p := must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{MerchantKey: "BLUE BOTTLE", Limit: 200})); len(p.Transactions) != 200 {
		t.Fatalf("filter after re-key = %d", len(p.Transactions))
	}
	l := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", "t00000"))
	if l.UpdatedAt.Unix() != 1 {
		t.Fatalf("re-key moved updated_at: %v", l.UpdatedAt)
	}
	// same version: nothing to do
	if got := must[int](t)(f.l.RekeyMerchants(ctx)); got != 0 {
		t.Fatalf("second run changed %d", got)
	}
	// an older recorded version re-runs, and finds nothing to change once keys are right
	if err := f.st.LedgerWrite(ctx, func(l store.Ledger) error { return l.SetDerivedVersion(ctx, "merchant", merchant.Version-1, 1) }); err != nil {
		t.Fatal(err)
	}
	if got := must[int](t)(f.l.RekeyMerchants(ctx)); got != 0 {
		t.Fatalf("rerun changed %d", got)
	}
	if v := must[int](t)(f.st.LedgerRead().DerivedVersion(ctx, "merchant")); v != merchant.Version {
		t.Fatalf("version = %d", v)
	}
}
