package connections_test

import (
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
)

// jointBank is a login at the bank that shows the holder's own account and the joint one (··4183, folio 023418).
func (f *fixture) jointBank(user, item, ownMask string) connections.Connection {
	f.t.Helper()
	f.bank.AddItem("public-"+item, item, "Example Credit Union",
		connector.Account{ID: item + "-own", Name: "Everyday", Mask: ownMask, Type: "depository", Subtype: "checking", Currency: "CAD"},
		connector.Account{ID: item + "-joint", Name: "Everyday", Mask: "4183", Type: "depository", Subtype: "checking", Currency: "CAD"})
	return ok[connections.Connection](f.t)(f.svc.Create(ctx, user, "public-"+item))
}

// jointLines are the joint account's lines as login item shows them: bob (folio 012492) pays in, twice the same amount
// one day, and takes some back.
func (f *fixture) jointLines(item string) {
	acc := item + "-joint"
	f.bank.Added(item, transfer(item+"1", acc, 75000, "2026-11-02", "Transfer - Internet /from 012492 PCA"),
		transfer(item+"2", acc, 75000, "2026-11-02", "Transfer - Internet /from 012492 PCA"),
		transfer(item+"3", acc, -5000, "2026-11-04", "Transfer - Internet /to 012492 PCA"),
		tx(item+"4", acc, -9000, "2026-11-05", "HYDRO QUEBEC"))
}

func transfer(id, account string, minor int64, date, desc string) connector.Transaction {
	t := tx(id, account, minor, date, desc)
	t.CategoryPrimary, t.CategoryDetailed, t.CategoryConfidence = "TRANSFER_OUT", "TRANSFER_OUT_ACCOUNT_TRANSFER", "LOW"
	if minor > 0 {
		t.CategoryPrimary, t.CategoryDetailed = "TRANSFER_IN", "TRANSFER_IN_ACCOUNT_TRANSFER"
	}
	return t
}

func (f *fixture) home(admin string) ledger.Household {
	return ok[ledger.Household](f.t)(f.led.CreateHousehold(ctx, admin, ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "CAD"}))
}

func (f *fixture) join(h ledger.Household, admin, user string) {
	f.t.Helper()
	if err := f.led.InviteMember(ctx, admin, h.ID, user, ledger.RoleMember, ""); err != nil {
		f.t.Fatal(err)
	}
	inv := ok[[]ledger.HouseholdInvitation](f.t)(f.led.HouseholdInvitations(ctx, user))
	ok[ledger.Household](f.t)(f.led.AcceptHouseholdInvitation(ctx, user, inv[0].ID))
	f.svc.RecogniseShared(ctx, user)
}

func (f *fixture) mapAll(user string, c connections.Connection, item, own, joint string) {
	f.t.Helper()
	ok[connections.Connection](f.t)(f.svc.MapAccounts(ctx, user, c.ID, []connections.Mapping{
		{ExternalID: item + "-own", AccountID: own}, {ExternalID: item + "-joint", AccountID: joint}}))
	ok[connections.SyncResult](f.t)(f.sync(user, c.ID))
}

func TestAConnectedAccountMovesIntoTheHouseholdAndKeepsSyncing(t *testing.T) {
	f := newFixture(t)
	h := f.home("ann")
	own, joint := f.account("ann", "", "Ann"), f.account("ann", "", "Joint")
	c := f.jointBank("ann", "a", "5127")
	f.jointLines("a")
	f.mapAll("ann", c, "a", own.ID, joint.ID)
	for _, l := range f.lines("ann", joint.ID) {
		if l.TransferID != "" {
			t.Fatalf("on a personal account nobody said %q is a transfer", l.Description)
		}
	}

	ok[ledger.Account](t)(f.led.MoveAccount(ctx, "ann", joint.ID, h.ID))
	f.bank.Added("a", tx("a5", "a-joint", -100, "2026-11-06", "IGA"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	lines := f.lines("ann", joint.ID)
	if len(lines) != 5 {
		t.Fatalf("%d lines, want the 4 moved and the new one", len(lines))
	}
	for _, l := range lines {
		// what a Member pays in or takes back is no income nor spending of the Household
		if named := l.Description != "IGA" && l.Description != "HYDRO QUEBEC"; l.HouseholdID != h.ID || (l.TransferID != "") != named {
			t.Errorf("%s = %+v", l.Description, l)
		}
	}
}

func TestTheOtherHolderOfAJointAccountDoesNotCountItTwice(t *testing.T) {
	for name, joinsFirst := range map[string]bool{"joins, then connects": true, "connects, then joins": false} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			h := f.home("ann")
			annOwn, joint := f.account("ann", "", "Ann"), f.account("ann", h.ID, "Joint")
			a := f.jointBank("ann", "a", "5127")
			f.jointLines("a")
			f.mapAll("ann", a, "a", annOwn.ID, joint.ID)

			if joinsFirst {
				f.join(h, "ann", "bob")
			}
			bobOwn := f.account("bob", "", "Bob")
			b := f.jointBank("bob", "b", "4928")
			f.bank.Added("b", transfer("b10", "b-own", -75000, "2026-11-02", "Transfer - Internet /to 023418 PCA"),
				transfer("b11", "b-own", -75000, "2026-11-02", "Transfer - Internet /to 023418 PCA"),
				transfer("b12", "b-own", 5000, "2026-11-04", "Transfer - Internet /from 023418 PCA"))
			f.jointLines("b")
			if joinsFirst {
				// recognised at once: only bob's own account is left to decide
				for _, x := range b.Accounts {
					if isJoint := x.ExternalID == "b-joint"; x.Ignored != isJoint || (x.SharedAccountID == joint.ID) != isJoint {
						t.Fatalf("%s = %+v", x.ExternalID, x)
					}
				}
				ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "bob", b.ID, []connections.Mapping{{ExternalID: "b-own", AccountID: bobOwn.ID}}))
				ok[connections.SyncResult](t)(f.sync("bob", b.ID))
			} else {
				copied := f.account("bob", "", "Bob's joint")
				f.mapAll("bob", b, "b", bobOwn.ID, copied.ID)
				if n := len(f.lines("bob", copied.ID)); n != 4 {
					t.Fatalf("%d lines on bob's own copy", n)
				}
				f.join(h, "ann", "bob")
			}

			accs := ok[[]ledger.Account](t)(f.led.Accounts(ctx, "bob"))
			if len(accs) != 2 {
				t.Fatalf("bob sees %d accounts, want his own and the joint one: %+v", len(accs), accs)
			}
			legs := map[string]int{}
			for _, acc := range []string{bobOwn.ID, joint.ID} {
				for _, l := range f.lines("bob", acc) {
					if l.TransferID != "" {
						legs[l.TransferID]++
					}
				}
			}
			if len(legs) != 3 {
				t.Fatalf("%d transfers between bob's account and the joint one, want 3: %v", len(legs), legs)
			}
			for id, n := range legs {
				if n != 2 {
					t.Errorf("transfer %s has %d legs", id, n)
				}
			}
			// money bob took back before he joined is no debt of his
			bal := ok[ledger.Balances](t)(f.led.Balances(ctx, "bob", h.ID))
			for _, m := range bal.Members {
				if m.Net.Minor() != 0 {
					t.Errorf("%s: balance %d", m.Name, m.Net.Minor())
				}
			}
			f.advance(24 * time.Hour)
			if err := f.svc.SyncAll(ctx); err != nil {
				t.Fatal(err)
			}
			if n := len(f.lines("bob", joint.ID)); n != 4 {
				t.Errorf("%d lines on the joint account after the next sync", n)
			}
		})
	}
}

func TestAUserTakesALineBackFromTheAutomaticPasses(t *testing.T) {
	f := newFixture(t)
	h := f.home("ann")
	own, joint := f.account("ann", "", "Ann"), f.account("ann", h.ID, "Joint")
	c := f.jointBank("ann", "a", "5127")
	f.jointLines("a")
	f.mapAll("ann", c, "a", own.ID, joint.ID)
	var id string
	for _, l := range f.lines("ann", joint.ID) {
		if l.Date == "2026-11-04" {
			id = l.ID
		}
	}
	if err := f.led.UnlinkTransfer(ctx, "ann", id); err != nil {
		t.Fatal(err)
	}
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if l := ok[ledger.Transaction](t)(f.led.Transaction(ctx, "ann", id)); l.TransferID != "" {
		t.Error("the transfer the User undid came back")
	}
}

func (f *fixture) named(user, account, description string) ledger.Transaction {
	f.t.Helper()
	for _, l := range f.lines(user, account) {
		if l.Description == description {
			return l
		}
	}
	f.t.Fatalf("no line %q", description)
	return ledger.Transaction{}
}

func TestATransferNeverTakesAPurchaseOfTheSameAmount(t *testing.T) {
	f := newFixture(t)
	h := f.home("ann")
	own, joint := f.account("ann", "", "Ann"), f.account("ann", h.ID, "Joint")
	c := f.jointBank("ann", "a", "4928")
	f.mapAll("ann", c, "a", own.ID, joint.ID)
	f.bank.Added("a", tx("p1", "a-own", -5000, "2026-11-02", "IGA"),
		transfer("p2", "a-own", -5000, "2026-11-03", "Transfer - Internet /to 023418 PCA"),
		transfer("p3", "a-joint", 5000, "2026-11-02", "Transfer - Internet /from 012492 PCA"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if l := f.named("ann", own.ID, "IGA"); l.TransferID != "" {
		t.Error("the purchase became a transfer")
	}
	in, out := f.named("ann", joint.ID, "Transfer - Internet /from 012492 PCA"), f.named("ann", own.ID, "Transfer - Internet /to 023418 PCA")
	if in.TransferID == "" || in.TransferID != out.TransferID {
		t.Errorf("transfer = %q and %q", in.TransferID, out.TransferID)
	}

	// nor, going over past lines, one the User gave a category
	f.bank.Added("a", transfer("p4", "a-joint", 7000, "2026-11-05", "Deposit"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	food := ok[ledger.Category](t)(f.led.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Food"})).ID
	mine := ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: own.ID, Amount: cad(-7000),
		Date: "2026-11-05", Description: "market", CategoryID: food}))
	ok[ledger.SortResult](t)(f.led.Sort(ctx, "ann"))
	if l := ok[ledger.Transaction](t)(f.led.Transaction(ctx, "ann", mine.ID)); l.CategoryID != food || l.TransferID != "" {
		t.Errorf("line = %+v", l)
	}
}

func TestACopyOfAJointAccountStaysWhileALineOfItWouldBeLost(t *testing.T) {
	f := newFixture(t)
	h := f.home("ann")
	annOwn, joint := f.account("ann", "", "Ann"), f.account("ann", h.ID, "Joint")
	a := f.jointBank("ann", "a", "5127")
	f.jointLines("a")
	f.mapAll("ann", a, "a", annOwn.ID, joint.ID)
	bobOwn, copied := f.account("bob", "", "Bob"), f.account("bob", "", "Bob's joint")
	b := f.jointBank("bob", "b", "4928")
	f.jointLines("b")
	f.bank.Added("b", tx("b9", "b-joint", -4200, "2026-03-05", "OLDER"))
	f.mapAll("bob", b, "b", bobOwn.ID, copied.ID)
	f.join(h, "ann", "bob")
	if n := len(f.lines("bob", copied.ID)); n != 5 {
		t.Errorf("%d lines left on bob's copy, want its 5", n)
	}
	// the screen can still say what it is
	for _, x := range ok[connections.Connection](t)(f.svc.Connection(ctx, "bob", b.ID)).Accounts {
		if x.ExternalID == "b-joint" && (x.SharedAccountID != joint.ID || x.Ignored) {
			t.Errorf("bank account = %+v", x)
		}
	}
}

func TestADeletedCopyOfAJointAccountDoesNotStopTheSync(t *testing.T) {
	f := newFixture(t)
	h := f.home("ann")
	annOwn, joint := f.account("ann", "", "Ann"), f.account("ann", h.ID, "Joint")
	a := f.jointBank("ann", "a", "5127")
	f.jointLines("a")
	f.mapAll("ann", a, "a", annOwn.ID, joint.ID)
	bobOwn, copied := f.account("bob", "", "Bob"), f.account("bob", "", "Bob's joint")
	b := f.jointBank("bob", "b", "4928")
	f.mapAll("bob", b, "b", bobOwn.ID, copied.ID)
	if err := f.led.DeleteAccount(ctx, "bob", copied.ID); err != nil {
		t.Fatal(err)
	}
	f.join(h, "ann", "bob")
	f.bank.Added("b", tx("n1", "b-own", -100, "2026-11-10", "NEW"))
	for range 3 { // the first ones may only drop the mapping to what is gone
		_, _ = f.sync("bob", b.ID)
	}
	f.named("bob", bobOwn.ID, "NEW")
}
