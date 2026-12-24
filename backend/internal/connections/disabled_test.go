package connections_test

import (
	"testing"

	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/store"
)

func (f *fixture) disable(user string, disabled bool) {
	f.t.Helper()
	ok[store.User](f.t)(f.st.SetUserDisabled(ctx, user, disabled, f.clock().Unix()))
}

func (f *fixture) syncAll() {
	f.t.Helper()
	f.advance(connections.SyncInterval + 1)
	if err := f.svc.SyncAll(ctx); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) count(user, account string, want int, when string) {
	f.t.Helper()
	if n := len(f.lines(user, account)); n != want {
		f.t.Fatalf("%s: %d lines, want %d", when, n, want)
	}
}

// A disabled User's banks only feed the joint Accounts; the personal ones catch up once the User is enabled again.
func TestTheBanksOfADisabledUserOnlyFeedJointAccounts(t *testing.T) {
	f := newFixture(t)
	h := f.home("bob")
	f.join(h, "bob", "ann")
	own, alone := f.account("bob", "", "Bob"), f.account("bob", "", "Alone")
	joint := f.account("bob", h.ID, "Joint")
	c := f.jointBank("bob", "b", "5127")
	ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "bob", c.ID, []connections.Mapping{
		{ExternalID: "b-own", AccountID: own.ID}, {ExternalID: "b-joint", AccountID: joint.ID}}))
	f.connect("bob", "item-alone", alone.ID)
	buy := func(n string) {
		f.bank.Added("b", tx("own"+n, "b-own", -100, "2026-11-10", "SHOP "+n), tx("joint"+n, "b-joint", -200, "2026-11-10", "RENT "+n))
		f.bank.Added("item-alone", tx("alone"+n, "chq", -300, "2026-11-10", "BOOK "+n))
	}
	buy("1")
	f.syncAll()
	f.count("ann", joint.ID, 1, "joint, before")
	f.count("bob", own.ID, 1, "personal, before")
	f.count("bob", alone.ID, 1, "alone, before")

	f.disable("bob", true)
	buy("2")
	f.syncAll()
	f.syncAll()
	f.count("ann", joint.ID, 2, "joint, disabled")
	f.count("bob", own.ID, 1, "personal, disabled")
	f.count("bob", alone.ID, 1, "alone, disabled")

	f.disable("bob", false)
	f.syncAll()
	f.count("ann", joint.ID, 2, "joint, enabled again")
	f.count("bob", own.ID, 2, "personal, enabled again")
	f.count("bob", alone.ID, 2, "alone, enabled again")
}
