package ledger_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/forecast"
	"github.com/Rombond/budgestify/backend/internal/fx"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
)

func usd(t *testing.T, minor int64) money.Amount {
	t.Helper()
	return must[money.Amount](t)(money.New(minor, "USD"))
}

// rates loads the ECB-style rates the fixture's Household (EUR) needs: EUR→USD, 1.10 on 3 November and 1.25 on
// 16 November (the fixture's today is the 18th).
func (f *fixture) rates() {
	f.t.Helper()
	src := &fx.Fake{SourceName: "ecb", Obs: []fx.Observation{
		{Date: "2026-11-03", From: "EUR", To: "USD", Rate: "1.10"},
		{Date: "2026-11-16", From: "EUR", To: "USD", Rate: "1.25"},
	}}
	if err := fx.New(f.st, fx.Options{Sources: []fx.Source{src}, Now: func() time.Time { return f.now }}).Refresh(ctx); err != nil {
		f.t.Fatal(err)
	}
}

func TestForeignLinesAndChargesAreConvertedIntoTheReferenceCurrency(t *testing.T) {
	f := newFixture(t)
	h := f.household() // EUR
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	groceries, salary := seeded(cats, "groceries"), seeded(cats, "salary")
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", groceries, eur(t, 50000)))
	joint := f.account("ann", h.ID, "Joint", "EUR")
	card := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{HouseholdID: h.ID, Name: "Card",
		Type: ledger.Checking, Currency: "USD", OpeningBalance: usd(t, 0)}))
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -42000), Date: "2026-11-03", CategoryID: groceries})
	f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: usd(t, -700), Date: "2026-11-04", CategoryID: groceries})
	f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: usd(t, 11000), Date: "2026-11-05", CategoryID: salary})
	must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: "vpn",
		Amount: usd(t, -1250), AccountID: card.ID, Rule: monthlyFrom(9)}))

	// no rate yet: the USD lines are Unconverted and the USD charge is in no total
	r := must[ledger.CapReport](t)(f.l.CapStatus(ctx, "ann", h.ID, "2026-11"))
	if len(r.Unconverted) != 1 || r.Unconverted[0].Amount.Minor() != 700 || r.Statuses[0].Spent.Minor() != 42000 {
		t.Fatalf("without rates: %+v", r)
	}
	if lt := must[ledger.Left](t)(f.l.LeftToLive(ctx, "ann", h.ID, "2026-11")); len(lt.Totals) != 1 || len(lt.Converted) != 0 ||
		lt.Unconverted["USD"].Charges.Minor() != 1250 {
		t.Fatalf("without rates, left to live = %+v", lt)
	}

	f.rates()
	// 700 USD cents at the 4 November rate (falls back to the 3rd): 7.00 / 1.10 = 6.3636… EUR → 636 cents
	r = must[ledger.CapReport](t)(f.l.CapStatus(ctx, "ann", h.ID, "2026-11"))
	if len(r.Unconverted) != 0 || r.Statuses[0].Spent.Minor() != 42636 {
		t.Fatalf("with rates: %+v", r)
	}
	// cashflow: the USD salary 110.00 / 1.10 = 100.00 EUR, nothing skipped
	c := must[ledger.Cashflow](t)(f.l.Cashflow(ctx, "bob", h.ID, "2026-11", false))
	if c.Currency != "EUR" || c.Income.Minor() != 10000 || c.Expenses.Minor() != 42636 || len(c.Unconverted) != 0 {
		t.Fatalf("cashflow = %+v", c)
	}
	// left to live: the 12.50 USD charge at the 16 November rate (1.25) is 10.00 EUR, in the EUR entry
	lt := must[map[string]ledgerTotals](t)(leftToLive(f, "ann", h.ID, "2026-11"))
	if _, ok := lt["USD"]; ok || lt["EUR"][1] != 1000 {
		t.Fatalf("left to live = %v", lt)
	}
}

// Ann's personal budget is in EUR, her home's currency, whatever her Accounts hold: one Left to live, one Cashflow, one
// Scenario comparison, her Caps, each line at the rate of its day.
func TestThePersonalBudgetIsInOneCurrency(t *testing.T) {
	f := newFixture(t)
	f.household() // EUR
	groceries, salary := f.seedID("ann", "", "groceries"), f.seedID("ann", "", "salary")
	own := f.account("ann", "", "Mine", "EUR")
	card := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Card", Type: ledger.Checking, Currency: "USD", OpeningBalance: usd(t, 0)}))
	f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, 100000), Date: "2026-11-03", CategoryID: salary})
	f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: usd(t, -1100), Date: "2026-11-04", CategoryID: groceries})
	f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: usd(t, -1250), Date: "2026-11-17", CategoryID: groceries})
	charge := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: "vpn",
		Amount: usd(t, -2500), AccountID: card.ID, CategoryID: groceries, Rule: monthlyFrom(25)}))
	left := func() ledger.PersonalLeft {
		return must[ledger.PersonalLeft](t)(f.l.PersonalLeftToLive(ctx, "ann", "2026-11"))
	}

	p := left() // no rate yet: said, and in no total
	if len(p.Together) != 1 || p.Together["EUR"].LeftToLive.Minor() != 100000 || len(p.Converted) != 0 ||
		p.Unconverted["USD"].LeftToLive.Minor() != -1100-1250-2500 {
		t.Fatalf("without rates: %+v", p)
	}

	f.rates()
	// 11.00 / 1.10 + 12.50 / 1.25 = 20.00 spent, and a charge of 25.00 / 1.25 = 20.00
	p = left()
	if len(p.Together) != 1 || p.Together["EUR"].SpentOutsideCharges.Minor() != 2000 || p.Together["EUR"].Charges.Minor() != 2000 ||
		p.Together["EUR"].LeftToLive.Minor() != 96000 || len(p.Unconverted) != 0 {
		t.Fatalf("with rates: %+v", p)
	}
	if len(p.Converted) != 1 || p.Converted["USD"].LeftToLive.Minor() != -4850 {
		t.Fatalf("converted = %+v", p.Converted)
	}
	c := must[ledger.Cashflow](t)(f.l.Cashflow(ctx, "ann", "", "2026-11", false))
	if c.Currency != "EUR" || c.Income.Minor() != 100000 || c.Expenses.Minor() != 2000 || len(c.Unconverted) != 0 {
		t.Fatalf("cashflow = %+v", c)
	}

	// a Scenario typed in USD, and a payment of the USD charge
	paid := f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: usd(t, -2500), Date: "2026-11-18", CategoryID: groceries})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", charge.ID, "2026-11-25", paid.ID))
	s := must[ledger.Scenario](t)(f.l.CreateScenario(ctx, "ann", ledger.ScenarioInput{Name: "Less",
		Categories: []ledger.CategoryOverride{{CategoryID: groceries, Amount: usd(t, 1250)}, {CategoryID: groceries, Amount: eur(t, 500)}}}))
	cmp := must[ledger.Comparison](t)(f.l.CompareScenario(ctx, "ann", s.ID, "2026-11", ledger.BaselineInput{}))
	if r := rowOf(t, cmp, forecast.Charge, groceries); cmp.Currency != "EUR" || len(cmp.Totals) != 1 || r.Baseline.Minor() != 4000 || r.Scenario.Minor() != 1500 {
		t.Fatalf("comparison = %+v", cmp)
	}

	// a Cap keeps the currency it was typed in, and the spending comes into it
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", groceries, usd(t, 10000)))
	r := must[ledger.CapReport](t)(f.l.CapStatus(ctx, "ann", "", "2026-11"))
	if r.Currency != "USD" || r.Statuses[0].Spent.Minor() != 4850 {
		t.Fatalf("caps = %+v", r)
	}

	// her own choice wins over her home's currency
	if _, err := f.st.SetProfile(ctx, "ann", "Ann", "en", "USD", "UTC", 1); err != nil {
		t.Fatal(err)
	}
	if p = left(); len(p.Together) != 1 || p.Together["USD"].Income.Minor() != 110000 || p.Converted["EUR"].Income.Minor() != 100000 {
		t.Fatalf("in USD: %+v", p)
	}
}

// The part of a Household in another currency is brought into the User's.
func TestAPartOfAForeignHouseholdIsConverted(t *testing.T) {
	f := newFixture(t)
	f.household() // EUR
	f.now = f.now.Add(time.Minute)
	trip := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Trip", ReferenceCurrency: "USD", Kind: ledger.KindTrip}))
	joint := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{HouseholdID: trip.ID, Name: "Trip",
		Type: ledger.Checking, Currency: "USD", OpeningBalance: usd(t, 0)}))
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: usd(t, -1250), Date: "2026-11-17"})
	p := must[ledger.PersonalLeft](t)(f.l.PersonalLeftToLive(ctx, "ann", "2026-11"))
	if len(p.Together) != 0 || p.Unconverted["USD"].LeftToLive.Minor() != -1250 {
		t.Fatalf("without rates: %+v", p)
	}
	f.rates()
	p = must[ledger.PersonalLeft](t)(f.l.PersonalLeftToLive(ctx, "ann", "2026-11"))
	if len(p.Parts) != 1 || p.Parts[0].Totals["EUR"].LeftToLive.Minor() != -1000 || p.Together["EUR"].LeftToLive.Minor() != -1000 ||
		p.Converted["USD"].LeftToLive.Minor() != -1250 || len(p.Unconverted) != 0 {
		t.Fatalf("with rates: %+v", p)
	}
}

func TestForcedRatesAreSetByAdminsAndOverrideTheAutomaticOnes(t *testing.T) {
	f := newFixture(t)
	h := f.household() // EUR, ann admin, bob member
	f.rates()
	card := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{HouseholdID: h.ID, Name: "Card",
		Type: ledger.Checking, Currency: "USD", OpeningBalance: usd(t, 0)}))
	got := must[[]ledger.FXRate](t)(f.l.HouseholdFX(ctx, "bob", h.ID))
	if len(got) != 1 || got[0].Currency != "USD" || got[0].Reference != "EUR" || got[0].Source != fx.SourceECB ||
		got[0].Rate != "0.8" || got[0].Forced || got[0].Date != "2026-11-16" {
		t.Fatalf("listing = %+v", got)
	}
	if _, err := f.l.SetForcedRate(ctx, "bob", h.ID, "USD", "0.9"); !errors.Is(err, ledger.ErrForbidden) {
		t.Fatalf("member forces: %v", err)
	}
	if _, err := f.l.SetForcedRate(ctx, "cid", h.ID, "USD", "0.9"); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("outsider forces: %v", err)
	}
	for _, bad := range [][2]string{{"EUR", "1"}, {"usd", "1"}, {"USD", "0"}, {"USD", "-1"}, {"USD", "1e3"}, {"USD", "abc"}} {
		if _, err := f.l.SetForcedRate(ctx, "ann", h.ID, bad[0], bad[1]); !errors.Is(err, ledger.ErrInvalid) {
			t.Errorf("force %v: %v, want ErrInvalid", bad, err)
		}
	}
	r := must[ledger.FXRate](t)(f.l.SetForcedRate(ctx, "ann", h.ID, "USD", "0.9"))
	if !r.Forced || r.Rate != "0.9" || r.Source != fx.SourceManual {
		t.Fatalf("forced = %+v", r)
	}
	// the forced rate converts the 4 November line: 7.00 × 0.9 = 6.30 EUR
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	groceries := seeded(cats, "groceries")
	f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: usd(t, -700), Date: "2026-11-04", CategoryID: groceries})
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", groceries, eur(t, 50000)))
	if s := must[ledger.CapReport](t)(f.l.CapStatus(ctx, "bob", h.ID, "2026-11")).Statuses[0].Spent.Minor(); s != 630 {
		t.Fatalf("spent with the forced rate = %d, want 630", s)
	}
	if err := f.l.ClearForcedRate(ctx, "bob", h.ID, "USD"); !errors.Is(err, ledger.ErrForbidden) {
		t.Fatalf("member clears: %v", err)
	}
	if err := f.l.ClearForcedRate(ctx, "ann", h.ID, "USD"); err != nil {
		t.Fatal(err)
	}
	if err := f.l.ClearForcedRate(ctx, "ann", h.ID, "USD"); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("clear twice: %v", err)
	}
	if s := must[ledger.CapReport](t)(f.l.CapStatus(ctx, "bob", h.ID, "2026-11")).Statuses[0].Spent.Minor(); s != 636 {
		t.Fatalf("spent back on the automatic rate = %d, want 636", s)
	}
}

func TestChangingTheReferenceCurrencyDropsTheForcedRates(t *testing.T) {
	f := newFixture(t)
	h := f.household() // EUR
	must[ledger.FXRate](t)(f.l.SetForcedRate(ctx, "ann", h.ID, "USD", "0.9"))
	must[ledger.Household](t)(f.l.UpdateHousehold(ctx, "ann", h.ID, ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "CAD"}))
	for _, r := range must[[]ledger.FXRate](t)(f.l.HouseholdFX(ctx, "ann", h.ID)) {
		if r.Forced {
			t.Fatalf("forced rate survived the change: %+v", r)
		}
	}
	if err := f.l.ClearForcedRate(ctx, "ann", h.ID, "USD"); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("clear after the change: %v", err)
	}
}

func TestTheListingCoversSharedLinesAndChargesAndAdminsMayForceAnyCurrency(t *testing.T) {
	f := newFixture(t)
	h := f.household() // EUR
	f.account("ann", h.ID, "Joint", "EUR")
	// a Shared line and a charge on a GBP joint Account
	gbpAcc := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{HouseholdID: h.ID, Name: "UK",
		Type: ledger.Checking, Currency: "GBP", OpeningBalance: must[money.Amount](t)(money.New(0, "GBP"))}))
	gbp := must[money.Amount](t)(money.New(-500, "GBP"))
	f.record("ann", ledger.TransactionInput{AccountID: gbpAcc.ID, Amount: gbp, Date: "2026-11-03"})
	must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: "gym", Amount: gbp,
		AccountID: gbpAcc.ID, Rule: monthlyFrom(9)}))
	if got := must[[]ledger.FXRate](t)(f.l.HouseholdFX(ctx, "bob", h.ID)); len(got) != 1 || got[0].Currency != "GBP" {
		t.Fatalf("listing = %+v", got)
	}
	// forcing a currency nothing uses yet is allowed and listed
	must[ledger.FXRate](t)(f.l.SetForcedRate(ctx, "ann", h.ID, "JPY", "0.006"))
	if got := must[[]ledger.FXRate](t)(f.l.HouseholdFX(ctx, "bob", h.ID)); len(got) != 2 || got[1].Currency != "JPY" || !got[1].Forced {
		t.Fatalf("listing = %+v", got)
	}
}

func TestForcedRatesAreBoundedAndAnOverflowLeavesTheLineUnconverted(t *testing.T) {
	f := newFixture(t)
	h := f.household() // EUR
	for _, bad := range []string{"0.0000001", "1000001"} {
		if _, err := f.l.SetForcedRate(ctx, "ann", h.ID, "USD", bad); !errors.Is(err, ledger.ErrInvalid) {
			t.Errorf("rate %s: %v, want ErrInvalid", bad, err)
		}
	}
	must[ledger.FXRate](t)(f.l.SetForcedRate(ctx, "ann", h.ID, "USD", "1000000"))
	groceries := seeded(must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID)), "groceries")
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", groceries, eur(t, 1)))
	card := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{HouseholdID: h.ID, Name: "Card",
		Type: ledger.Checking, Currency: "USD", OpeningBalance: usd(t, 0)}))
	f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: usd(t, -10_000_000_000_000), Date: "2026-11-04", CategoryID: groceries})
	r, err := f.l.CapStatus(ctx, "ann", h.ID, "2026-11")
	if err != nil || len(r.Unconverted) != 1 || r.Unconverted[0].Amount.Currency().Code() != "USD" {
		t.Fatalf("report = %+v, %v", r, err)
	}
}
