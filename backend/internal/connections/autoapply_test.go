package connections_test

import (
	"testing"

	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/ledger"
)

func TestAutoApplyFillsConfidentNewLinesAfterRulesAndNeverWhenOff(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Everyday")
	food := ok[ledger.Category](t)(f.led.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Food"})).ID
	other := ok[ledger.Category](t)(f.led.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Other"})).ID
	// ann always filed this Merchant under Food: 9 lines give a learned confidence of 90
	for i := 0; i < 9; i++ {
		ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: chq.ID, Amount: cad(-500),
			Date: "2026-10-01", Description: "NEWSHOP", CategoryID: food}))
	}
	if _, err := f.led.SetCategorisationSettings(ctx, "ann", ledger.CategorisationSettings{AutoApply: ledger.AutoApplyOff}); err != nil {
		t.Fatal(err)
	}
	c := f.connect("ann", "item-aa", chq.ID)
	f.bank.Added("item-aa", tx("o1", "chq", -700, "2026-11-01", "NEWSHOP"))
	r := ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if r.Categorised != 0 {
		t.Fatalf("auto-apply off categorised: %+v", r.ImportResult)
	}

	if _, err := f.led.SetCategorisationSettings(ctx, "ann", ledger.CategorisationSettings{AutoApply: ledger.AutoApplyHigh}); err != nil {
		t.Fatal(err)
	}
	if s := ok[ledger.CategorisationSettings](t)(f.led.CategorisationSettings(ctx, "bob", "")); s.AutoApply != ledger.AutoApplyAll {
		t.Fatalf("bob's setting = %+v", s)
	}
	f.bank.Added("item-aa", tx("o2", "chq", -700, "2026-11-02", "NEWSHOP"),
		tx("o3", "chq", -700, "2026-11-02", "UNKNOWN PLACE"),
		tx("o4", "chq", 700, "2026-11-02", "NEWSHOP")) // an inflow never learns from purchases
	r = ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if r.Categorised != 1 {
		t.Fatalf("sync = %+v", r.ImportResult)
	}
	for _, l := range f.lines("ann", chq.ID) {
		switch {
		case l.Description == "NEWSHOP" && l.Date >= "2026-11-01" && l.Amount.Minor() < 0: // turning it on sorts the older one too
			if l.CategoryID != food || l.CategorySource != "learned" {
				t.Fatalf("learned line = %+v", l)
			}
		case l.Date >= "2026-11-01" && l.CategoryID != "":
			t.Fatalf("line %q (%s) categorised: %+v", l.Description, l.Date, l)
		}
	}

	// a rule goes first, and user lines are never touched
	ok[ledger.Rule](t)(f.led.CreateRule(ctx, "ann", ledger.RuleInput{Name: "x", MerchantKey: "SHOP TWO", CategoryID: other}))
	for i := 0; i < 9; i++ {
		ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: chq.ID, Amount: cad(-500),
			Date: "2026-10-01", Description: "SHOP TWO", CategoryID: food}))
	}
	f.bank.Added("item-aa", tx("o5", "chq", -700, "2026-11-03", "SHOP TWO"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	for _, l := range f.lines("ann", chq.ID) {
		if l.Date == "2026-11-03" && (l.CategoryID != other || l.CategorySource != "rule") {
			t.Fatalf("rule did not win: %+v", l)
		}
	}
}
