package connections_test

import (
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/secretbox"
	"github.com/Rombond/budgestify/backend/internal/store"
)

func enriched(id, desc, merchant, detailed string) connector.Transaction {
	t := tx(id, "chq", -1500, "2026-11-01", desc)
	t.MerchantName, t.MerchantEntityID = merchant, "ent-"+id
	t.CategoryPrimary, t.CategoryDetailed, t.CategoryConfidence = "FOOD_AND_DRINK", detailed, "HIGH"
	return t
}

func (f *fixture) details(txID string) (merchantName, detailed string, found bool) {
	d, err := f.st.LedgerRead().TransactionDetails(ctx, txID)
	if err != nil {
		return "", "", false
	}
	return d.MerchantName, d.CategoryDetailed, true
}

func TestSyncKeepsConnectorDetailsAndPrefersTheMerchantNameForTheKey(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-d", chq.ID)
	f.bank.Added("item-d", enriched("d1", "IGA EXTRA MARCHE 8421 LAVAL QC", "IGA", "FOOD_AND_DRINK_GROCERIES"),
		tx("d2", "chq", -300, "2026-11-01", "SQ *PLAIN SHOP"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	var d1, d2 ledger.Transaction
	for _, l := range f.lines("ann", chq.ID) {
		if l.Description == "SQ *PLAIN SHOP" {
			d2 = l
		} else {
			d1 = l
		}
	}
	if d1.MerchantKey != "IGA" {
		t.Fatalf("merchant key = %q, want the merchant name's", d1.MerchantKey)
	}
	if d2.MerchantKey != "PLAIN SHOP" {
		t.Fatalf("key without merchant name = %q", d2.MerchantKey)
	}
	if m, cat, found := f.details(d1.ID); !found || m != "IGA" || cat != "FOOD_AND_DRINK_GROCERIES" {
		t.Fatalf("details = %q %q %v", m, cat, found)
	}
	if _, _, found := f.details(d2.ID); found {
		t.Fatal("details stored for a line with none")
	}
	// no History row for details: only the creation
	if h := ok[[]ledger.AuditEntry](t)(f.led.TransactionHistory(ctx, "ann", d1.ID)); len(h) != 1 {
		t.Fatalf("history = %d entries", len(h))
	}
	// editing the note keeps the merchant-name key
	u := ok[ledger.Transaction](t)(f.led.Update(ctx, "ann", d1.ID, ledger.TransactionInput{AccountID: chq.ID, Amount: d1.Amount,
		Date: d1.Date, Description: d1.Description, Note: "weekly"}))
	if u.MerchantKey != "IGA" {
		t.Fatalf("key after note edit = %q", u.MerchantKey)
	}
}

func TestOriginalDescriptionAloneNeverBlanksOtherDetailsNorMovesTheMerchant(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-o", chq.ID)
	f.bank.Added("item-o", enriched("o1", "IGA EXTRA MARCHE 8421 LAVAL QC", "IGA", "FOOD_AND_DRINK_GROCERIES"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	f.advance(time.Minute)
	bare := tx("o1", "chq", -1500, "2026-11-01", "IGA EXTRA MARCHE 8421 LAVAL QC")
	bare.OriginalDescription = "BANK NOTE"
	f.bank.Modified("item-o", bare)
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	l := f.lines("ann", chq.ID)[0]
	if l.MerchantKey != "IGA" {
		t.Fatalf("merchant key = %q, the merchant name's was lost", l.MerchantKey)
	}
	d, err := f.st.LedgerRead().TransactionDetails(ctx, l.ID)
	if err != nil || d.MerchantName != "IGA" || d.CategoryDetailed != "FOOD_AND_DRINK_GROCERIES" || d.OriginalDescription != "BANK NOTE" {
		t.Fatalf("details = %+v, %v", d, err)
	}
}

func TestAnAdoptedLineGetsDetails(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Everyday")
	typed := ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: chq.ID, Amount: cad(-1500),
		Date: "2026-11-01", Description: "IGA"}))
	c := f.connect("ann", "item-a", chq.ID)
	f.bank.Added("item-a", enriched("a1", "IGA", "IGA Extra", "FOOD_AND_DRINK_GROCERIES"))
	if r := ok[connections.SyncResult](t)(f.sync("ann", c.ID)); r.Adopted != 1 {
		t.Fatalf("sync = %+v", r.ImportResult)
	}
	if m, _, found := f.details(typed.ID); !found || m != "IGA Extra" {
		t.Fatalf("details = %q %v", m, found)
	}
}

func TestRefreshReplaysTheHistoryInBoundedStepsWithoutMovingTheCursor(t *testing.T) {
	f := newFixture(t)
	box, err := secretbox.New(key(1))
	if err != nil {
		t.Fatal(err)
	}
	svc := connections.New(f.st, f.led, f.bank, box, connections.Options{Now: f.clock, ResyncPages: 1}) // 2 changes a step
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-r", chq.ID)
	ids := []string{"r1", "r2", "r3", "r4", "r5"}
	for _, id := range ids {
		f.bank.Added("item-r", tx(id, "chq", -100, "2026-11-01", "SQ *SHOP "+id))
	}
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	for _, l := range f.lines("ann", chq.ID) {
		if _, _, found := f.details(l.ID); found {
			t.Fatal("details before the provider knew them")
		}
	}
	before := ok[store.BankConnectionRow](t)(f.st.BankConnection(ctx, c.ID)).Cursor
	for _, id := range ids { // the provider now reports details for its history
		f.bank.Replace("item-r", enriched(id, "SQ *SHOP "+id, "Shop "+id, "GENERAL_MERCHANDISE_OTHER"))
	}
	if err := svc.Refresh(ctx, "bob", c.ID); err == nil {
		t.Fatal("bob refreshed ann's connection")
	}
	if err := svc.Refresh(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	if got := ok[connections.Connection](t)(svc.Connection(ctx, "ann", c.ID)); !got.Resyncing {
		t.Fatal("not resyncing after refresh")
	}
	steps := 0
	for ; steps < 10; steps++ {
		f.advance(time.Minute)
		if err := svc.SyncAll(ctx); err != nil {
			t.Fatal(err)
		}
		if !ok[connections.Connection](t)(svc.Connection(ctx, "ann", c.ID)).Resyncing {
			break
		}
	}
	if steps != 2 { // 5 changes at 2 per step: the third step ends it
		t.Fatalf("finished after %d extra steps", steps)
	}
	n := 0
	for _, l := range f.lines("ann", chq.ID) {
		if m, _, found := f.details(l.ID); found && m == "Shop "+l.Description[len("SQ *SHOP "):] {
			n++
		}
		if len(f.lines("ann", chq.ID)) != len(ids) {
			t.Fatalf("lines duplicated: %d", len(f.lines("ann", chq.ID)))
		}
	}
	if n != len(ids) {
		t.Fatalf("%d of %d lines have details", n, len(ids))
	}
	if after := ok[store.BankConnectionRow](t)(f.st.BankConnection(ctx, c.ID)).Cursor; after != before {
		t.Fatalf("cursor moved: %q -> %q", before, after)
	}
}

func TestRefreshOnlyAddsDetailsAndNeverRewritesWhatAUserEditedOrImportsNewHistory(t *testing.T) {
	f := newFixture(t)
	box, err := secretbox.New(key(1))
	if err != nil {
		t.Fatal(err)
	}
	svc := connections.New(f.st, f.led, f.bank, box, connections.Options{Now: f.clock, ResyncPages: 10})
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-e", chq.ID)
	f.bank.Added("item-e", tx("e1", "chq", -1500, "2026-11-01", "IGA 8421"), tx("e2", "chq", -300, "2026-11-01", "SHOP TWO"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	var e1, e2 ledger.Transaction
	for _, l := range f.lines("ann", chq.ID) {
		if l.Description == "IGA 8421" {
			e1 = l
		} else {
			e2 = l
		}
	}
	f.advance(time.Minute)
	edited := ok[ledger.Transaction](t)(f.led.Update(ctx, "ann", e1.ID, ledger.TransactionInput{AccountID: chq.ID, Amount: cad(-1700),
		Date: "2026-11-02", Description: "Groceries with Bob", Note: "mine"}))
	// the provider's history now differs, reports details, removes e2 and knows a line never imported
	e1new := enriched("e1", "IGA EXTRA", "IGA", "FOOD_AND_DRINK_GROCERIES")
	e1new.OriginalDescription = "BANK WORDING e1"
	f.bank.Replace("item-e", e1new)
	f.bank.RemovedTx("item-e", "e2")
	f.bank.Added("item-e", tx("e9", "chq", -999, "2026-01-05", "OLD HISTORY"))
	if err := svc.Refresh(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5 && ok[connections.Connection](t)(svc.Connection(ctx, "ann", c.ID)).Resyncing; i++ {
		f.advance(time.Minute)
		if err := svc.SyncAll(ctx); err != nil {
			t.Fatal(err)
		}
	}
	after := f.lines("ann", chq.ID)
	if len(after) != 2 {
		t.Fatalf("%d lines after the refresh: the new past line was imported, or one removed", len(after))
	}
	for _, l := range after {
		switch l.ID {
		case e1.ID:
			if l.Description != edited.Description || l.Amount.Minor() != -1700 || l.Date != "2026-11-02" || l.Note != "mine" || !l.UpdatedAt.Equal(edited.UpdatedAt) {
				t.Fatalf("a User's edit was rewritten: %+v", l)
			}
		case e2.ID:
		default:
			t.Fatalf("unexpected line %+v", l)
		}
	}
	if m, _, found := f.details(e1.ID); !found || m != "IGA" {
		t.Fatalf("details = %q %v", m, found)
	}
	if d, err := f.st.LedgerRead().TransactionDetails(ctx, e1.ID); err != nil || d.OriginalDescription != "BANK WORDING e1" {
		t.Fatalf("original description = %q, %v", d.OriginalDescription, err)
	}
	if got := ok[ledger.Transaction](t)(f.led.Transaction(ctx, "ann", e1.ID)); got.BankDescription != "BANK WORDING e1" {
		t.Fatalf("bank description = %q", got.BankDescription)
	}
	if h := ok[[]ledger.AuditEntry](t)(f.led.TransactionHistory(ctx, "ann", e1.ID)); len(h) != 2 {
		t.Fatalf("history = %d entries, want create and the User's update only", len(h))
	}
	if got := ok[connections.Connection](t)(svc.Connection(ctx, "ann", c.ID)); got.Status != connections.StatusOK {
		t.Fatalf("status = %v", got.Status)
	}
}

func TestAFailedResyncStepNeverMarksTheConnection(t *testing.T) {
	f := newFixture(t)
	box, err := secretbox.New(key(1))
	if err != nil {
		t.Fatal(err)
	}
	svc := connections.New(f.st, f.led, f.bank, box, connections.Options{Now: f.clock})
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-f", chq.ID)
	f.bank.Added("item-f", tx("f1", "chq", -100, "2026-11-01", "X"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	before := ok[store.BankConnectionRow](t)(f.st.BankConnection(ctx, c.ID))
	if err := svc.Refresh(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	f.bank.Fail("item-f", &connector.Error{Code: "INTERNAL_SERVER_ERROR"})
	f.advance(time.Minute)
	if err := svc.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	got := ok[store.BankConnectionRow](t)(f.st.BankConnection(ctx, c.ID))
	if got.Status != connections.StatusOK || got.ErrorCode != "" || got.LastAttemptAt != before.LastAttemptAt || !got.FullResync {
		t.Fatalf("connection after a failed re-sync step = %+v (before %+v)", got, before)
	}
}

func TestEditingTheDescriptionKeepsTheConnectorsMerchantName(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-k", chq.ID)
	f.bank.Added("item-k", enriched("k1", "IGA EXTRA MARCHE 8421 LAVAL QC", "IGA", "FOOD_AND_DRINK_GROCERIES"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	l := f.lines("ann", chq.ID)[0]
	u := ok[ledger.Transaction](t)(f.led.Update(ctx, "ann", l.ID, ledger.TransactionInput{AccountID: chq.ID, Amount: l.Amount,
		Date: l.Date, Description: "Weekly groceries"}))
	if u.MerchantKey != "IGA" {
		t.Fatalf("key after a description edit = %q, want the merchant name's", u.MerchantKey)
	}
}
