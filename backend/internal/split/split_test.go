package split_test

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/split"
)

const (
	alice   split.MemberID = "alice"
	bob     split.MemberID = "bob"
	charlie split.MemberID = "charlie"
	david   split.MemberID = "david"
)

// workedExample is the four-Member example from the owner's notes.
var workedExample = []split.SharedExpense{
	{Payer: alice, Total: cadx(120), Shares: shares(map[split.MemberID]int64{alice: 40, bob: 40, charlie: 40})},
	{Payer: bob, Total: cadx(60), Shares: shares(map[split.MemberID]int64{bob: 20, charlie: 20, david: 20})},
	{Payer: charlie, Total: cadx(90), Shares: shares(map[split.MemberID]int64{alice: 30, charlie: 30, david: 30})},
	{Payer: david, Total: cadx(80), Shares: shares(map[split.MemberID]int64{bob: 40, charlie: 40})},
}

// cadx is minor units of CAD.
func cadx(minor int64) money.Amount {
	a, err := money.New(minor, "CAD")
	if err != nil {
		panic(err)
	}
	return a
}

// shares turns minor units into CAD shares.
func shares(m map[split.MemberID]int64) map[split.MemberID]money.Amount {
	out := make(map[split.MemberID]money.Amount, len(m))
	for id, minor := range m {
		out[id] = cadx(minor)
	}
	return out
}

func mustSettle(t *testing.T, balances map[split.MemberID]int64) []split.Settlement {
	t.Helper()
	s, err := split.Settle(balances)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSettleRejectsUnbalanced(t *testing.T) {
	cases := map[string]map[split.MemberID]int64{
		"off by one": {alice: 50, bob: -49},
		"wraps to 0": {alice: math.MaxInt64, bob: math.MaxInt64, charlie: 2},
	}
	for name, b := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := split.Settle(b); !errors.Is(err, split.ErrUnbalanced) && !errors.Is(err, split.ErrOverflow) {
				t.Fatalf("got %v, want ErrUnbalanced or ErrOverflow", err)
			}
		})
	}
}

func TestBalancesWorkedExample(t *testing.T) {
	got, err := split.Balances(workedExample, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[split.MemberID]int64{alice: 50, bob: -40, charlie: -40, david: 30}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSettleWorkedExample(t *testing.T) {
	got := mustSettle(t, map[split.MemberID]int64{alice: 50, bob: -40, charlie: -40, david: 30})
	want := []split.Settlement{
		{From: bob, To: alice, Amount: 40},
		{From: charlie, To: alice, Amount: 10},
		{From: charlie, To: david, Amount: 30},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSettleAlreadySettled(t *testing.T) {
	if got := mustSettle(t, map[split.MemberID]int64{alice: 0, bob: 0}); len(got) != 0 {
		t.Fatalf("got %v, want no Settlements", got)
	}
}

func TestSettleTwoMembers(t *testing.T) {
	balances, err := split.Balances([]split.SharedExpense{
		{Payer: alice, Total: cadx(1001), Shares: shares(map[split.MemberID]int64{alice: 500, bob: 501})},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := mustSettle(t, balances)
	want := []split.Settlement{{From: bob, To: alice, Amount: 501}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestBalancesCountsPaidSettlements(t *testing.T) {
	balances, err := split.Balances(
		[]split.SharedExpense{{Payer: alice, Total: cadx(1001), Shares: shares(map[split.MemberID]int64{alice: 500, bob: 501})}},
		[]split.Settlement{{From: bob, To: alice, Amount: 501}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustSettle(t, balances); len(got) != 0 {
		t.Fatalf("got %v, want no Settlements", got)
	}
}

func TestSettleIsDeterministicWithTies(t *testing.T) {
	balances := map[split.MemberID]int64{
		"m1": 30, "m2": 30, "m3": 30, "m4": 10,
		"m5": -25, "m6": -25, "m7": -25, "m8": -25,
	}
	first := mustSettle(t, balances)
	for range 100 {
		if got := mustSettle(t, maps.Clone(balances)); !reflect.DeepEqual(got, first) {
			t.Fatalf("got %v, first run gave %v", got, first)
		}
	}
}

func TestSettleClearsRandomBalances(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 7))
	for range 1000 {
		n := 1 + rng.IntN(10)
		balances := make(map[split.MemberID]int64, n)
		var sum int64
		for i := range n - 1 {
			b := rng.Int64N(20001) - 10000
			if rng.IntN(4) == 0 {
				b = 0
			}
			balances[split.MemberID(fmt.Sprintf("m%02d", i))] = b
			sum += b
		}
		balances[split.MemberID(fmt.Sprintf("m%02d", n-1))] = -sum

		nonZero := 0
		for _, b := range balances {
			if b != 0 {
				nonZero++
			}
		}
		got := mustSettle(t, balances)
		if nonZero > 0 && len(got) > nonZero-1 {
			t.Fatalf("%v: %d Settlements, want <= %d", balances, len(got), nonZero-1)
		}
		left := maps.Clone(balances)
		for _, s := range got {
			if s.Amount <= 0 {
				t.Fatalf("%v: non-positive Settlement %v", balances, s)
			}
			left[s.From] += s.Amount
			left[s.To] -= s.Amount
		}
		for m, b := range left {
			if b != 0 {
				t.Fatalf("%v: %s left at %d after %v", balances, m, b, got)
			}
		}
	}
}

func TestBalancesRejectsInvalidSharedExpense(t *testing.T) {
	cases := map[string]split.SharedExpense{
		"negative total":  {Payer: alice, Total: cadx(-10), Shares: shares(map[split.MemberID]int64{alice: -10})},
		"negative share":  {Payer: alice, Total: cadx(10), Shares: shares(map[split.MemberID]int64{alice: 20, bob: -10})},
		"empty payer":     {Payer: "", Total: cadx(10), Shares: shares(map[split.MemberID]int64{alice: 10})},
		"empty share key": {Payer: alice, Total: cadx(10), Shares: shares(map[split.MemberID]int64{"": 10})},
		"no currency":     {Payer: alice},
	}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := split.Balances([]split.SharedExpense{e}, nil)
			if !errors.Is(err, split.ErrInvalidSharedExpense) {
				t.Fatalf("got %v, want ErrInvalidSharedExpense", err)
			}
		})
	}
}

func TestBalancesRejectsOverflow(t *testing.T) {
	big := int64(math.MaxInt64)
	cases := map[string][]split.SharedExpense{
		"shares sum": {{Payer: alice, Total: cadx(big), Shares: shares(map[split.MemberID]int64{alice: big, bob: 1})}},
		"balance": {
			{Payer: alice, Total: cadx(big), Shares: shares(map[split.MemberID]int64{bob: big})},
			{Payer: alice, Total: cadx(big), Shares: shares(map[split.MemberID]int64{bob: big})},
		},
	}
	for name, es := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := split.Balances(es, nil)
			if !errors.Is(err, split.ErrOverflow) {
				t.Fatalf("got %v, want ErrOverflow", err)
			}
		})
	}
}

func TestBalancesRejectsSharesNotSummingToTotal(t *testing.T) {
	_, err := split.Balances([]split.SharedExpense{
		{Payer: alice, Total: cadx(100), Shares: shares(map[split.MemberID]int64{alice: 50, bob: 49})},
	}, nil)
	if !errors.Is(err, split.ErrSharesMismatch) {
		t.Fatalf("got %v, want ErrSharesMismatch", err)
	}
}

func TestBalancesRejectsMixedCurrencies(t *testing.T) {
	usd, err := money.New(10, "USD")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]split.SharedExpense{
		"share": {{Payer: alice, Total: cadx(10), Shares: map[split.MemberID]money.Amount{alice: usd}}},
		"expenses": {
			{Payer: alice, Total: cadx(10), Shares: shares(map[split.MemberID]int64{bob: 10})},
			{Payer: alice, Total: usd, Shares: map[split.MemberID]money.Amount{bob: usd}},
		},
	}
	for name, es := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := split.Balances(es, nil); !errors.Is(err, money.ErrCurrencyMismatch) {
				t.Fatalf("got %v, want ErrCurrencyMismatch", err)
			}
		})
	}
}
