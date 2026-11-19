package split_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/split"
)

func mustNet(t *testing.T, moves []split.Movement, paid []split.Settlement) map[split.MemberID]int64 {
	t.Helper()
	got, err := split.Net(moves, paid)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func expenseMove(t *testing.T, e split.SharedExpense) split.Movement {
	t.Helper()
	m, err := e.Movement()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestNetMatchesBalancesOnTheWorkedExample(t *testing.T) {
	var moves []split.Movement
	for _, e := range workedExample {
		moves = append(moves, expenseMove(t, e))
	}
	want, err := split.Balances(workedExample, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustNet(t, moves, nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestNetRefundReversesTheExpense(t *testing.T) {
	e := split.SharedExpense{Payer: alice, Total: cadx(100), Shares: shares(map[split.MemberID]int64{alice: 50, bob: 50})}
	m := expenseMove(t, e)
	got := mustNet(t, []split.Movement{m, m.Reversed()}, nil)
	if got[alice] != 0 || got[bob] != 0 {
		t.Fatalf("refund of the whole expense left %v", got)
	}
	// a partial refund of 20: alice was owed 50, now 40
	part := expenseMove(t, split.SharedExpense{Payer: alice, Total: cadx(20), Shares: shares(map[split.MemberID]int64{alice: 10, bob: 10})})
	got = mustNet(t, []split.Movement{m, part.Reversed()}, nil)
	if got[alice] != 40 || got[bob] != -40 {
		t.Fatalf("got %v", got)
	}
}

func TestPersonalChargeOwesTheOthers(t *testing.T) {
	m, err := split.PersonalCharge(bob, cadx(3000), shares(map[split.MemberID]int64{alice: 1500, charlie: 1500}))
	if err != nil {
		t.Fatal(err)
	}
	got := mustNet(t, []split.Movement{m}, nil)
	want := map[split.MemberID]int64{alice: 1500, bob: -3000, charlie: 1500}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, err := split.PersonalCharge(bob, cadx(3000), shares(map[split.MemberID]int64{alice: 1000})); !errors.Is(err, split.ErrSharesMismatch) {
		t.Fatalf("shares not summing: %v", err)
	}
	if _, err := split.PersonalCharge(bob, cadx(3000), shares(map[split.MemberID]int64{bob: 3000})); !errors.Is(err, split.ErrInvalidSharedExpense) {
		t.Fatalf("charged Member among the creditors: %v", err)
	}
}

func TestNetAppliesSettlementsAndRejectsMixedCurrencies(t *testing.T) {
	m := expenseMove(t, split.SharedExpense{Payer: alice, Total: cadx(100), Shares: shares(map[split.MemberID]int64{alice: 50, bob: 50})})
	got := mustNet(t, []split.Movement{m}, []split.Settlement{{From: bob, To: alice, Amount: 50}})
	if got[alice] != 0 || got[bob] != 0 {
		t.Fatalf("got %v", got)
	}
	eur, _ := money.New(100, "EUR")
	other := expenseMove(t, split.SharedExpense{Payer: alice, Total: eur, Shares: map[split.MemberID]money.Amount{alice: eur}})
	if _, err := split.Net([]split.Movement{m, other}, nil); !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Fatalf("mixed currencies: %v", err)
	}
}

func TestNetRejectsUnbalancedMovement(t *testing.T) {
	m := split.Movement{Credits: shares(map[split.MemberID]int64{alice: 100}), Debits: shares(map[split.MemberID]int64{bob: 90})}
	if _, err := split.Net([]split.Movement{m}, nil); !errors.Is(err, split.ErrSharesMismatch) {
		t.Fatalf("got %v", err)
	}
}

func TestRestrictRebasesFixedShares(t *testing.T) {
	r := split.Rule{Kind: split.FixedShares, BasisPoints: map[split.MemberID]int64{alice: 5000, bob: 3000, charlie: 2000}}
	got, err := split.Restrict(r, []split.MemberID{bob, charlie})
	if err != nil {
		t.Fatal(err)
	}
	want := map[split.MemberID]int64{bob: 6000, charlie: 4000}
	if !reflect.DeepEqual(got.BasisPoints, want) {
		t.Fatalf("got %v, want %v", got.BasisPoints, want)
	}
	// a remainder is handed out, and the result always sums to 10000
	r = split.Rule{Kind: split.FixedShares, BasisPoints: map[split.MemberID]int64{alice: 4000, bob: 3000, charlie: 3000}}
	got, err = split.Restrict(r, []split.MemberID{alice, bob, charlie}[1:])
	if err != nil || got.BasisPoints[bob]+got.BasisPoints[charlie] != 10000 {
		t.Fatalf("got %v, %v", got.BasisPoints, err)
	}
	r = split.Rule{Kind: split.FixedShares, BasisPoints: map[split.MemberID]int64{alice: 10000, bob: 0}}
	if _, err := split.Restrict(r, []split.MemberID{bob}); !errors.Is(err, split.ErrInvalidRule) {
		t.Fatalf("everything left has 0%%: %v", err)
	}
}

func TestRestrictKeepsOnlyTheIncomesOfThoseLeft(t *testing.T) {
	r := split.Rule{Kind: split.IncomeProportional, Reference: "CAD",
		Incomes: map[split.MemberID]money.Amount{alice: cadx(100), bob: cadx(300), charlie: cadx(100)}}
	got, err := split.Restrict(r, []split.MemberID{bob, charlie})
	if err != nil {
		t.Fatal(err)
	}
	s := mustShares(t, got, cadx(400), []split.MemberID{bob, charlie})
	if s[bob] != cadx(300) || s[charlie] != cadx(100) {
		t.Fatalf("got %v", s)
	}
	if _, err := split.Restrict(split.Rule{Kind: split.ExactAmounts}, []split.MemberID{bob}); !errors.Is(err, split.ErrInvalidRule) {
		t.Fatalf("exact amounts cannot be restricted: %v", err)
	}
	eq, err := split.Restrict(split.Rule{Kind: split.Equal}, []split.MemberID{bob})
	if err != nil || eq.Kind != split.Equal {
		t.Fatalf("equal: %v %v", eq, err)
	}
}
