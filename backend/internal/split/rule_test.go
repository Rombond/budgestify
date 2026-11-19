package split_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/split"
)

func cad(t *testing.T, minor int64) money.Amount {
	t.Helper()
	a, err := money.New(minor, "CAD")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func mustShares(t *testing.T, r split.Rule, total money.Amount, ps []split.MemberID) map[split.MemberID]money.Amount {
	t.Helper()
	got, err := split.Shares(r, total, ps)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestSharesEqualGivesRemainderInMemberIDOrder(t *testing.T) {
	// Participants given out of order: the remainder cent still goes by MemberID.
	got := mustShares(t, split.Rule{Kind: split.Equal}, cad(t, 10000), []split.MemberID{charlie, alice, bob})
	want := map[split.MemberID]money.Amount{alice: cad(t, 3334), bob: cad(t, 3333), charlie: cad(t, 3333)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSharesIncomeProportionalSampleHousehold(t *testing.T) {
	// A sample Household budget: incomes 4000 and 3000 CAD a month, rent 2400.00 CAD.
	// By hand: 2400.00 × 4000/7000 = 1371.4285… → 1371.43; 2400.00 − 1371.43 = 1028.57.
	r := split.Rule{
		Kind:      split.IncomeProportional,
		Reference: "CAD",
		Incomes:   map[split.MemberID]money.Amount{alice: cad(t, 400000), bob: cad(t, 300000)},
	}
	got := mustShares(t, r, cad(t, 240000), []split.MemberID{alice, bob})
	want := map[split.MemberID]money.Amount{alice: cad(t, 137143), bob: cad(t, 102857)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSharesFixedShares7030(t *testing.T) {
	r := split.Rule{Kind: split.FixedShares, BasisPoints: map[split.MemberID]int64{alice: 7000, bob: 3000}}
	got := mustShares(t, r, cad(t, 12345), []split.MemberID{bob, alice})
	// 12345 cents × 70% = 8641.5, × 30% = 3703.5: one leftover cent, tied
	// remainders, so it goes to the smaller MemberID (alice).
	want := map[split.MemberID]money.Amount{alice: cad(t, 8642), bob: cad(t, 3703)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSharesRejectsInvalidInput(t *testing.T) {
	usd, err := money.New(1000, "USD")
	if err != nil {
		t.Fatal(err)
	}
	two := []split.MemberID{alice, bob}
	cases := map[string]struct {
		rule  split.Rule
		total money.Amount
		ps    []split.MemberID
		want  error
	}{
		"no participants":       {split.Rule{Kind: split.Equal}, cad(t, 1000), nil, split.ErrNoParticipants},
		"duplicate participant": {split.Rule{Kind: split.Equal}, cad(t, 1000), []split.MemberID{alice, alice}, split.ErrInvalidRule},
		"zero total":            {split.Rule{Kind: split.Equal}, cad(t, 0), two, split.ErrZeroTotal},
		"negative total":        {split.Rule{Kind: split.Equal}, cad(t, -1000), two, split.ErrInvalidRule},
		"unknown kind":          {split.Rule{}, cad(t, 1000), two, split.ErrInvalidRule},
		"incomes all zero": {split.Rule{Kind: split.IncomeProportional, Reference: "CAD",
			Incomes: map[split.MemberID]money.Amount{alice: cad(t, 0), bob: cad(t, 0)}}, cad(t, 1000), two, split.ErrZeroIncomes},
		"income missing": {split.Rule{Kind: split.IncomeProportional, Reference: "CAD",
			Incomes: map[split.MemberID]money.Amount{alice: cad(t, 100)}}, cad(t, 1000), two, split.ErrInvalidRule},
		"negative income": {split.Rule{Kind: split.IncomeProportional, Reference: "CAD",
			Incomes: map[split.MemberID]money.Amount{alice: cad(t, 500), bob: cad(t, -100)}}, cad(t, 1000), two, split.ErrInvalidRule},
		"income not in Reference currency": {split.Rule{Kind: split.IncomeProportional, Reference: "CAD",
			Incomes: map[split.MemberID]money.Amount{alice: cad(t, 500), bob: usd}}, cad(t, 1000), two, money.ErrCurrencyMismatch},
		"percentages not 10000": {split.Rule{Kind: split.FixedShares,
			BasisPoints: map[split.MemberID]int64{alice: 7000, bob: 2999}}, cad(t, 1000), two, split.ErrPercentagesSum},
		"negative percentage": {split.Rule{Kind: split.FixedShares,
			BasisPoints: map[split.MemberID]int64{alice: 11000, bob: -1000}}, cad(t, 1000), two, split.ErrInvalidRule},
		"exact amounts mismatched": {split.Rule{Kind: split.ExactAmounts,
			Amounts: map[split.MemberID]money.Amount{alice: cad(t, 400), bob: cad(t, 500)}}, cad(t, 1000), two, split.ErrSharesMismatch},
		"negative exact amount": {split.Rule{Kind: split.ExactAmounts,
			Amounts: map[split.MemberID]money.Amount{alice: cad(t, 1100), bob: cad(t, -100)}}, cad(t, 1000), two, split.ErrInvalidRule},
		"empty MemberID": {split.Rule{Kind: split.Equal}, cad(t, 1000), []split.MemberID{alice, ""}, split.ErrInvalidRule},
		"percentage over 10000": {split.Rule{Kind: split.FixedShares,
			BasisPoints: map[split.MemberID]int64{alice: 10001}}, cad(t, 1000), []split.MemberID{alice}, split.ErrInvalidRule},
		"income of non-participant": {split.Rule{Kind: split.IncomeProportional, Reference: "CAD",
			Incomes: map[split.MemberID]money.Amount{alice: cad(t, 500), bob: cad(t, 500), charlie: cad(t, 500)}}, cad(t, 1000), two, split.ErrInvalidRule},
		"share of non-participant": {split.Rule{Kind: split.FixedShares,
			BasisPoints: map[split.MemberID]int64{alice: 7000, bob: 3000, charlie: 0}}, cad(t, 1000), two, split.ErrInvalidRule},
		"exact amount of non-participant": {split.Rule{Kind: split.ExactAmounts,
			Amounts: map[split.MemberID]money.Amount{alice: cad(t, 400), bob: cad(t, 600), charlie: cad(t, 0)}}, cad(t, 1000), two, split.ErrInvalidRule},
		"exact amount in other currency": {split.Rule{Kind: split.ExactAmounts,
			Amounts: map[split.MemberID]money.Amount{alice: cad(t, 0), bob: usd}}, cad(t, 1000), two, money.ErrCurrencyMismatch},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := split.Shares(c.rule, c.total, c.ps); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}

func TestSharesExactAmounts(t *testing.T) {
	r := split.Rule{Kind: split.ExactAmounts, Amounts: map[split.MemberID]money.Amount{alice: cad(t, 2500), bob: cad(t, 7500)}}
	got := mustShares(t, r, cad(t, 10000), []split.MemberID{alice, bob})
	want := map[split.MemberID]money.Amount{alice: cad(t, 2500), bob: cad(t, 7500)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
