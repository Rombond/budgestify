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

// A settled trip: a User invited with the day they arrived leaves the balances alone.
func TestAnInvitedUserSharesATripFromTheDateGiven(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	trip := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Trip", ReferenceCurrency: "EUR",
		Kind: ledger.KindTrip}))
	mine := f.account("ann", "", "Mine", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -10000), Date: "2026-11-14", HouseholdID: trip.ID, Shared: yes})
	paul := must[ledger.Guest](t)(f.l.CreateGuest(ctx, "ann", trip.ID, "Paul", ""))
	must[ledger.Settlement](t)(f.l.CreateSettlement(ctx, "ann", trip.ID, ledger.SettlementInput{From: paul.ID, To: "ann", Amount: eur(t, 5000)}))
	if err := f.l.InviteMember(ctx, "ann", trip.ID, "bob", ledger.RoleMember, "2026-11-16"); err != nil {
		t.Fatal(err)
	}
	if sent := must[[]ledger.HouseholdInvitation](t)(f.l.SentInvitations(ctx, "ann", trip.ID)); sent[0].From != "2026-11-16" {
		t.Errorf("sent = %+v", sent)
	}
	inv := must[[]ledger.HouseholdInvitation](t)(f.l.HouseholdInvitations(ctx, "bob"))
	must[ledger.Household](t)(f.l.AcceptHouseholdInvitation(ctx, "bob", inv[0].ID))
	net := func() map[string]int64 {
		out := map[string]int64{}
		for _, m := range must[ledger.Balances](t)(f.l.Balances(ctx, "ann", trip.ID)).Members {
			out[m.ID] = m.Net.Minor()
		}
		return out
	}
	if got := net(); got["ann"] != 0 || got[paul.ID] != 0 || got["bob"] != 0 {
		t.Errorf("settled balances moved: %v", got)
	}
	f.record("ann", ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -3000), Date: "2026-11-16", HouseholdID: trip.ID, Shared: yes})
	if got := net(); got["ann"] != 2000 || got[paul.ID] != -1000 || got["bob"] != -1000 {
		t.Errorf("a line of the day they arrived: %v", got)
	}
	home := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "EUR"}))
	if err := f.l.InviteMember(ctx, "ann", home.ID, "bob", ledger.RoleMember, "2026-11-16"); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("a date in a home: %v", err)
	}
}

// Ann and Bob share by income, 3000 each, and November is settled. Bob's raise counts from the day he gives: nothing
// settled moves. Saying it was a mistake all along does rewrite the past, on purpose.
func TestARaiseDoesNotReopenSettledBalances(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	salary := func(user string) ledger.RecurringCharge {
		return must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, user, ledger.RecurringChargeInput{Name: "Salary",
			Amount: eur(t, 300000), Rule: monthly(1), SetAside: yes}))
	}
	salary("ann")
	bob := salary("bob")
	if _, err := f.l.SetHouseholdSplitRule(ctx, "ann", h.ID, ledger.SplitRule{Kind: ledger.SplitIncomeProportional}, "2026-01-01"); err != nil {
		t.Fatal(err)
	}
	mine := f.account("ann", "", "Mine", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -100000), Date: "2026-11-18", HouseholdID: h.ID, Shared: yes})
	net := func(want int64) {
		t.Helper()
		for _, m := range must[ledger.Balances](t)(f.l.Balances(ctx, "ann", h.ID)).Members {
			if m.ID == "ann" && m.Net.Minor() != want {
				t.Errorf("ann is owed %d, want %d", m.Net.Minor(), want)
			}
		}
	}
	net(50000)
	raise := func(minor int64, from ledger.Date) ledger.RecurringCharge {
		return must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "bob", bob.ID, ledger.RecurringChargeInput{Name: "Salary",
			Amount: eur(t, minor), Rule: bob.Rule, AmountFrom: from}))
	}
	if c := raise(600000, ""); len(c.Amounts) != 2 || c.Amounts[1].From != "2026-11-18" { // today, mid-month
		t.Fatalf("amounts = %+v", c.Amounts)
	}
	net(50000)
	f.record("ann", ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -90000), Date: "2026-12-10", HouseholdID: h.ID, Shared: yes})
	net(50000 + 60000) // December is split one third, two thirds
	items := must[[]ledger.DueItem](t)(f.l.DueItems(ctx, "bob", ledger.DueFilter{From: "2026-11-01", To: "2026-12-05", ChargeID: bob.ID}))
	if len(items) != 2 || items[0].Amount.Minor() != 300000 || items[1].Amount.Minor() != 600000 {
		t.Errorf("due items = %+v", items)
	}
	if got := must[map[string]ledgerTotals](t)(leftToLive(f, "bob", "", "2026-11"))["EUR"]; got[0] != 600000 || got[4] != 300000 {
		t.Errorf("November, smoothed at the new amount, cash at the one of its Due item: %v", got)
	}
	if c := raise(400000, "2026-01-01"); len(c.Amounts) != 0 {
		t.Errorf("a correction keeps no history: %+v", c.Amounts)
	}
	net(57143 + 51429)
}

// Ann earns 4000 and Bob 3000; the rent of 2000 is Shared in proportion. What is left for Ann counts her 1142.86 of it,
// half of nothing she paid for herself, and her part of the groceries Bob paid.
func TestPersonalLeftToLiveCountsMyPartOfTheSharedCosts(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	income := func(user string, minor int64) {
		must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, user, ledger.RecurringChargeInput{Name: "Salary", Amount: eur(t, minor), Rule: monthly(1)}))
	}
	income("ann", 400000)
	income("bob", 300000)
	if _, err := f.l.SetHouseholdSplitRule(ctx, "ann", h.ID, ledger.SplitRule{Kind: ledger.SplitIncomeProportional}, "2026-01-01"); err != nil {
		t.Fatal(err)
	}
	joint, bobs := f.account("ann", h.ID, "Joint", "EUR"), f.account("bob", "", "Bob", "EUR")
	must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: "Rent", Amount: eur(t, -200000), AccountID: joint.ID, Rule: monthly(2)}))
	f.record("bob", ledger.TransactionInput{AccountID: bobs.ID, Amount: eur(t, -7000), Date: "2026-11-18", HouseholdID: h.ID, Shared: yes})

	left := func(user string) (own, together int64) {
		p := must[ledger.PersonalLeft](t)(f.l.PersonalLeftToLive(ctx, user, "2026-11"))
		if len(p.Parts) != 1 || p.Parts[0].Unresolved != 0 {
			t.Fatalf("%s's parts = %+v", user, p.Parts)
		}
		o, all := p.Own["EUR"], p.Together["EUR"]
		return o.LeftToLive.Minor(), all.LeftToLive.Minor()
	}
	if own, all := left("ann"); own != 400000 || all != 400000-114286-4000 {
		t.Errorf("ann: %d alone, %d with her part", own, all)
	}
	if own, all := left("bob"); own != 300000 || all != 300000-85714-3000 {
		t.Errorf("bob: %d alone, %d with his part", own, all)
	}
}

// A trip never decides what the personal view is in, whatever its name; a User's own choice does.
func TestThePersonalZoneIsTheOldestHomesOrTheUsersChoice(t *testing.T) {
	f := newFixture(t)
	f.now = time.Date(2026, 11, 18, 3, 0, 0, 0, time.UTC)
	create := func(name, zone string, kind ledger.HouseholdKind) {
		f.now = f.now.Add(time.Minute)
		must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: name, ReferenceCurrency: "EUR", Kind: kind, Timezone: zone}))
	}
	want := func(day string) {
		t.Helper()
		if got := must[string](t)(f.l.Today(ctx, "ann", "")); got != day {
			t.Errorf("today = %s, want %s", got, day)
		}
	}
	create("Home", "America/Toronto", ledger.KindHome)
	want("2026-11-17")
	create("Barcelona", "Europe/Madrid", ledger.KindTrip)
	create("Another home", "Europe/Paris", ledger.KindHome)
	want("2026-11-17")
	if _, err := f.st.SetProfile(ctx, "ann", "Ann", "en", "CAD", "Asia/Tokyo", 1); err != nil {
		t.Fatal(err)
	}
	want("2026-11-18")
}

func TestArchiveAHouseholdOnceSettledAndDeleteAnUnusedOne(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	in := ledger.HouseholdInput{Name: h.Name, ReferenceCurrency: h.ReferenceCurrency, Archived: yes}
	mine := f.account("ann", "", "Mine", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -1000), Date: "2026-11-18", HouseholdID: h.ID, Shared: yes})
	if _, err := f.l.UpdateHousehold(ctx, "ann", h.ID, in); !errors.Is(err, ledger.ErrBalanceNotSettled) {
		t.Errorf("archived with money owed: %v", err)
	}
	f.forgive(h, "ann", "bob")
	if got := must[ledger.Household](t)(f.l.UpdateHousehold(ctx, "ann", h.ID, in)); !got.Archived {
		t.Error("not archived")
	}
	in.Archived = nil // unchanged
	if got := must[ledger.Household](t)(f.l.UpdateHousehold(ctx, "ann", h.ID, in)); !got.Archived {
		t.Error("an update without it brought it back")
	}
	if err := f.l.DeleteHousehold(ctx, "ann", h.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("deleted a used household: %v", err)
	}
	test := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Test", ReferenceCurrency: "EUR"}))
	if err := f.l.DeleteHousehold(ctx, "ann", test.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.l.Household(ctx, "ann", test.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("still there: %v", err)
	}
}

func TestArchivingAHouseholdWithIncompleteBalancesIsRefused(t *testing.T) { // issue #153
	f := newFixture(t)
	h := f.household() // EUR, and no USD rate is loaded
	// a Shared expense of 100.00 USD paid by one Member, on that Member's own account: it cannot be
	// converted, so it is left out of the balances though every net is zero
	mine := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Mine",
		Type: ledger.Checking, Currency: "USD", OpeningBalance: usd(t, 0)}))
	f.record("ann", ledger.TransactionInput{AccountID: mine.ID, Amount: usd(t, -10000), Date: "2026-11-18", HouseholdID: h.ID, Shared: yes})
	in := ledger.HouseholdInput{Name: h.Name, ReferenceCurrency: h.ReferenceCurrency, Archived: yes}
	if _, err := f.l.UpdateHousehold(ctx, "ann", h.ID, in); !errors.Is(err, ledger.ErrBalanceNotSettled) {
		t.Errorf("archived with incomplete balances: %v", err)
	}
}
