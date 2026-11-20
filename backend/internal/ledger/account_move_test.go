package ledger_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
	"github.com/Rombond/budgestify/backend/internal/store"
)

func movedBecause(t *testing.T, err error, reason ledger.MoveReason) {
	t.Helper()
	var b *ledger.MoveBlockedError
	if !errors.Is(err, ledger.ErrAccountMoveBlocked) || !errors.As(err, &b) || b.Reason != reason {
		t.Errorf("err = %v, want blocked by %s", err, reason)
	}
}

func categoryByKey(t *testing.T, f *fixture, user, householdID, key string) string {
	t.Helper()
	var find func(cs []ledger.Category) string
	find = func(cs []ledger.Category) string {
		for _, c := range cs {
			if c.SeedKey == key {
				return c.ID
			}
			if id := find(c.Children); id != "" {
				return id
			}
		}
		return ""
	}
	id := find(must[[]ledger.Category](t)(f.l.Categories(ctx, user, householdID)))
	if id == "" {
		t.Fatalf("no category %q", key)
	}
	return id
}

func TestMovingAPersonalAccountIntoAHouseholdSharesItsLines(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	acc := f.account("ann", "", "Ann checking", "EUR")
	annGroceries := categoryByKey(t, f, "ann", "", "groceries")
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -500), Date: "2026-11-01", Description: "private", CategoryID: annGroceries})
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -700), Date: "2026-11-02", Description: "own in home", HouseholdID: h.ID})

	if _, err := f.l.Transactions(ctx, "bob", ledger.Filter{AccountID: acc.ID}); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("bob sees the account before the move: %v", err)
	}
	moved := must[ledger.Account](t)(f.l.MoveAccount(ctx, "ann", acc.ID, h.ID))
	if moved.HouseholdID != h.ID || moved.OwnerUserID != "" {
		t.Fatalf("moved = %+v", moved)
	}
	page := must[ledger.Page](t)(f.l.Transactions(ctx, "bob", ledger.Filter{AccountID: acc.ID}))
	if got := descriptions(page); len(got) != 2 {
		t.Errorf("bob sees %v after the move", got)
	}
	homeGroceries := categoryByKey(t, f, "bob", h.ID, "groceries")
	for _, tx := range page.Transactions {
		if tx.OwnerUserID != "" || tx.HouseholdID != h.ID {
			t.Errorf("%s is not Shared: %+v", tx.Description, tx)
		}
		if tx.Description == "private" && tx.CategoryID != homeGroceries {
			t.Errorf("category not matched by key: %q", tx.CategoryID)
		}
	}
	// bob sees the move, but only the after side: what the account was before was never his to see
	if h := must[[]ledger.AuditEntry](t)(f.l.AccountHistory(ctx, "bob", acc.ID)); len(h) != 1 || h[0].Action != "update" || h[0].Before != nil || h[0].After == nil {
		t.Errorf("history = %+v", h)
	}
	if h := must[[]ledger.AuditEntry](t)(f.l.AccountHistory(ctx, "ann", acc.ID)); len(h) != 2 || h[0].Before == nil {
		t.Errorf("ann's history = %+v", h)
	}
}

func TestMovingAnAccountNeedsTheOwnerAndAHouseholdAdmin(t *testing.T) {
	f := newFixture(t)
	h := f.household() // ann admin, bob member
	bobAcc := f.account("bob", "", "Bob checking", "EUR")
	annAcc := f.account("ann", "", "Ann checking", "EUR")

	if _, err := f.l.MoveAccount(ctx, "bob", bobAcc.ID, h.ID); !errors.Is(err, ledger.ErrForbidden) {
		t.Errorf("a plain Member moved their account in: %v", err)
	}
	if _, err := f.l.MoveAccount(ctx, "bob", annAcc.ID, h.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("moving another User's account: %v", err)
	}
	if _, err := f.l.MoveAccount(ctx, "cid", f.account("cid", "", "Cid", "EUR").ID, h.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("a non-Member moved in: %v", err)
	}
	joint := f.account("ann", h.ID, "Joint", "EUR")
	if _, err := f.l.MoveAccount(ctx, "bob", joint.ID, ""); !errors.Is(err, ledger.ErrForbidden) {
		t.Errorf("a plain Member moved a joint account out: %v", err)
	}
	if _, err := f.l.MoveAccount(ctx, "ann", annAcc.ID, ""); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("already personal: %v", err)
	}
	if _, err := f.l.MoveAccount(ctx, "ann", joint.ID, h.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("already joint: %v", err)
	}
}

func TestMovingBackToPersonalMakesLinesPrivateToTheActor(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -300), Date: "2026-11-01", Description: "fuel", CategoryID: categoryByKey(t, f, "ann", h.ID, "groceries")})

	back := must[ledger.Account](t)(f.l.MoveAccount(ctx, "ann", joint.ID, ""))
	if back.OwnerUserID != "ann" || back.HouseholdID != "" {
		t.Fatalf("back = %+v", back)
	}
	if _, err := f.l.Account(ctx, "bob", joint.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("bob still sees the account: %v", err)
	}
	page := must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{AccountID: joint.ID}))
	if len(page.Transactions) != 1 || page.Transactions[0].OwnerUserID != "ann" || page.Transactions[0].HouseholdID != "" ||
		page.Transactions[0].CategoryID != categoryByKey(t, f, "ann", "", "groceries") {
		t.Errorf("lines = %+v", page.Transactions)
	}
}

func TestMovingBackIsRefusedWhenOtherMembersRecordedLines(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -300), Date: "2026-11-01", Description: "bob's"})
	_, err := f.l.MoveAccount(ctx, "ann", joint.ID, "")
	movedBecause(t, err, ledger.MoveForeignLines)
}

func TestMovingInIsRefusedWhenLinesAreAlreadyShared(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	acc := f.account("ann", "", "Ann checking", "EUR")
	yes := true
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -900), Date: "2026-11-01", Description: "paid for all", HouseholdID: h.ID, Shared: &yes})
	_, err := f.l.MoveAccount(ctx, "ann", acc.ID, h.ID)
	movedBecause(t, err, ledger.MoveSharedLines)
	got := must[ledger.Account](t)(f.l.Account(ctx, "ann", acc.ID))
	if got.HouseholdID != "" {
		t.Error("the refused move changed the account")
	}
}

func TestMovingInIsRefusedForARegisteredInvestmentAccount(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	tfsa := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "TFSA", Type: ledger.Investment,
		InvestmentSubtype: ledger.TFSA, Currency: "EUR", OpeningBalance: eur(t, 0)}))
	_, err := f.l.MoveAccount(ctx, "ann", tfsa.ID, h.ID)
	movedBecause(t, err, ledger.MoveRegisteredInvestment)
	// and a joint account cannot take a registered subtype, at creation or by edit
	in := ledger.AccountInput{HouseholdID: h.ID, Name: "J", Type: ledger.Investment, InvestmentSubtype: ledger.RRSP, Currency: "EUR", OpeningBalance: eur(t, 0)}
	if _, err := f.l.CreateAccount(ctx, "ann", in); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("create: %v", err)
	}
	in.InvestmentSubtype = ledger.NonRegistered
	joint := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", in))
	in.HouseholdID, in.InvestmentSubtype = "", ledger.TFSA
	if _, err := f.l.UpdateAccount(ctx, "ann", joint.ID, in); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("update: %v", err)
	}
}

func TestAccountsGetADefaultAppearanceAndKeepItUnlessChanged(t *testing.T) {
	f := newFixture(t)
	acc := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Cash", Type: ledger.Cash,
		Currency: "EUR", OpeningBalance: eur(t, 0)}))
	if acc.Color != "#14b8a6" || acc.Icon != "wallet" {
		t.Fatalf("defaults = %q %q", acc.Color, acc.Icon)
	}
	in := ledger.AccountInput{Name: "Cash", Type: ledger.Cash, OpeningBalance: eur(t, 0), Color: "#ABCDEF", Icon: "gift"}
	upd := must[ledger.Account](t)(f.l.UpdateAccount(ctx, "ann", acc.ID, in))
	if upd.Color != "#abcdef" || upd.Icon != "gift" {
		t.Errorf("updated = %q %q", upd.Color, upd.Icon)
	}
	in.Color, in.Icon, in.Name = "", "", "Pocket"
	kept := must[ledger.Account](t)(f.l.UpdateAccount(ctx, "ann", acc.ID, in))
	if kept.Color != "#abcdef" || kept.Icon != "gift" || kept.Name != "Pocket" {
		t.Errorf("kept = %+v", kept)
	}
	for _, bad := range []ledger.AccountInput{{Color: "red"}, {Color: "#12345"}, {Icon: "rocket-launcher"}} {
		bad.Name, bad.Type, bad.OpeningBalance = "x", ledger.Cash, eur(t, 0)
		if _, err := f.l.UpdateAccount(ctx, "ann", acc.ID, bad); !errors.Is(err, ledger.ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestMovingKeepsOrMapsCategoriesOfEveryTreeALineUses(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	h2 := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Cabin", ReferenceCurrency: "EUR"}))
	acc := f.account("ann", "", "Ann checking", "EUR")
	homeFood := categoryByKey(t, f, "ann", h.ID, "groceries")
	cabinFood := categoryByKey(t, f, "ann", h2.ID, "groceries")
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -100), Date: "2026-11-01", Description: "home ctx", HouseholdID: h.ID, CategoryID: homeFood})
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -200), Date: "2026-11-02", Description: "cabin ctx", HouseholdID: h2.ID, CategoryID: cabinFood})
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -300), Date: "2026-11-03", Description: "personal", CategoryID: categoryByKey(t, f, "ann", "", "groceries")})

	must[ledger.Account](t)(f.l.MoveAccount(ctx, "ann", acc.ID, h.ID))
	for _, tx := range must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{AccountID: acc.ID})).Transactions {
		if tx.CategoryID != homeFood {
			t.Errorf("%s: category %q, want the Household's own %q", tx.Description, tx.CategoryID, homeFood)
		}
	}
}

func TestMovingOutBlocksOnImportedLinesOfAnotherUserOrAGoneConnection(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		return l.InsertTransaction(ctx, store.TransactionRow{ID: "imp1", AccountID: joint.ID, AmountMinor: -100, Currency: "EUR",
			Date: "2026-11-01", Description: "imported", HouseholdID: h.ID, Tags: []string{}, CreatedAt: 1, UpdatedAt: 1,
			ExternalID: "plaid:x", ConnectionID: "gone"})
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.l.MoveAccount(ctx, "ann", joint.ID, "")
	movedBecause(t, err, ledger.MoveForeignLines)
}

func TestMovingOutBlocksOnInvestmentOperationsOfOthers(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	p := portfolio.New(f.st, f.l, portfolio.Options{Now: func() time.Time { return f.now }})
	joint := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{HouseholdID: h.ID, Name: "Joint inv",
		Type: ledger.Investment, InvestmentSubtype: ledger.NonRegistered, Currency: "EUR", OpeningBalance: eur(t, 0)}))
	amt := eur(t, 5000)
	if _, err := p.RecordOperation(ctx, "bob", joint.ID, portfolio.OperationInput{Kind: portfolio.Contribution, Date: "2026-11-01", Amount: &amt}); err != nil {
		t.Fatal(err)
	}
	_, err := f.l.MoveAccount(ctx, "ann", joint.ID, "")
	movedBecause(t, err, ledger.MoveInvestmentOperations)
}

func TestMovingIsBlockedByARuleNamingTheAccount(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	acc := f.account("ann", "", "Ann checking", "EUR")
	must[ledger.Rule](t)(f.l.CreateRule(ctx, "ann", ledger.RuleInput{Name: "r", Contains: "coffee", AccountID: acc.ID, Sign: "any",
		CategoryID: categoryByKey(t, f, "ann", "", "groceries")}))
	_, err := f.l.MoveAccount(ctx, "ann", acc.ID, h.ID)
	movedBecause(t, err, ledger.MoveRules)

	joint := f.account("ann", h.ID, "Joint", "EUR")
	must[ledger.Rule](t)(f.l.CreateRule(ctx, "ann", ledger.RuleInput{HouseholdID: h.ID, Name: "hr", Contains: "gas", AccountID: joint.ID, Sign: "any",
		CategoryID: categoryByKey(t, f, "ann", h.ID, "groceries")}))
	_, err = f.l.MoveAccount(ctx, "ann", joint.ID, "")
	movedBecause(t, err, ledger.MoveRules)
}

func TestMovingDropsLinksOfDeletedLinesAndAuditsThem(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	bob := "bob"
	tx := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -300), Date: "2026-11-01", Description: "gone", PersonalChargeUserID: &bob})
	if err := f.l.Delete(ctx, "ann", tx.ID); err != nil {
		t.Fatal(err)
	}
	must[ledger.Account](t)(f.l.MoveAccount(ctx, "ann", joint.ID, ""))
	hist := must[[]ledger.AuditEntry](t)(f.l.TransactionHistory(ctx, "ann", tx.ID))
	if len(hist) < 3 || hist[0].Action != "update" {
		t.Errorf("history = %+v", hist)
	}
}
