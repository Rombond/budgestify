// Package split computes Member balances from Shared expenses and the
// Settlements that clear them. Pure: no DB, no HTTP, one currency, int64 minor units.
package split

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
)

// TODO(#7): Split rules (equal, income-proportional, fixed shares, exact
// amounts) will compute SharedExpense.Shares with money.Split; for now callers
// pass the shares already computed.

// ErrSharesMismatch is returned when a SharedExpense's shares do not sum to its total.
var ErrSharesMismatch = errors.New("split: shares do not sum to total")

// ErrInvalidSharedExpense is returned for an empty Payer, a negative Total or a negative share.
var ErrInvalidSharedExpense = errors.New("split: invalid shared expense")

// ErrInvalidSettlement is returned for a paid Settlement with an empty Member or a negative Amount.
var ErrInvalidSettlement = errors.New("split: invalid settlement")

// ErrOverflow is returned when an amount would overflow int64.
var ErrOverflow = errors.New("split: int64 overflow")

// ErrUnbalanced is returned by Settle when the balances do not sum to 0.
var ErrUnbalanced = errors.New("split: balances do not sum to 0")

// MemberID identifies a Member. Opaque to this package except for ordering,
// which is used to break ties deterministically.
type MemberID string

// SharedExpense is one Shared expense: who paid, the total, and each
// beneficiary's share, already computed in minor units.
type SharedExpense struct {
	Payer  MemberID
	Total  int64
	Shares map[MemberID]int64
}

// Balances returns each Member balance from the Shared expenses, reduced by
// the Settlements already paid (From's balance rises, To's falls by Amount).
// Positive means the Member is owed
// money, negative means they owe. The balances always sum to 0.
func Balances(expenses []SharedExpense, paid []Settlement) (map[MemberID]int64, error) {
	balances := make(map[MemberID]int64)
	for i, e := range expenses {
		if e.Payer == "" || e.Total < 0 {
			return nil, fmt.Errorf("shared expense %d: %w", i, ErrInvalidSharedExpense)
		}
		var sum int64
		for _, share := range e.Shares {
			if share < 0 {
				return nil, fmt.Errorf("shared expense %d: negative share: %w", i, ErrInvalidSharedExpense)
			}
			var ok bool
			if sum, ok = add(sum, share); !ok {
				return nil, fmt.Errorf("shared expense %d: %w", i, ErrOverflow)
			}
		}
		if sum != e.Total {
			return nil, fmt.Errorf("shared expense %d: shares sum to %d, total is %d: %w", i, sum, e.Total, ErrSharesMismatch)
		}
		if err := credit(balances, e.Payer, e.Total); err != nil {
			return nil, fmt.Errorf("shared expense %d: %w", i, err)
		}
		for m, share := range e.Shares {
			if err := credit(balances, m, -share); err != nil {
				return nil, fmt.Errorf("shared expense %d: %w", i, err)
			}
		}
	}
	for i, s := range paid {
		if s.From == "" || s.To == "" || s.Amount < 0 {
			return nil, fmt.Errorf("paid settlement %d: %w", i, ErrInvalidSettlement)
		}
		if err := credit(balances, s.From, s.Amount); err != nil {
			return nil, fmt.Errorf("paid settlement %d: %w", i, err)
		}
		if err := credit(balances, s.To, -s.Amount); err != nil {
			return nil, fmt.Errorf("paid settlement %d: %w", i, err)
		}
	}
	return balances, nil
}

// Settlement is a payment of Amount from the debtor From to the creditor To.
type Settlement struct {
	From   MemberID
	To     MemberID
	Amount int64
}

// Settle returns Settlements that clear balances (which must sum to 0), using
// greedy matching: repeatedly the largest debtor pays the largest creditor
// min(debt, credit). Zero balances are ignored; at most n-1 Settlements result
// for n non-zero balances.
//
// Deterministic: when two debtors (or two creditors) owe (or are owed) the same
// amount, the smaller MemberID goes first. The result is then sorted by
// (From, To), so the list does not depend on matching order. In the worked
// example (Alice +50, Bob -40, Charlie -40, David +30) this gives
// Bob->Alice 40, Charlie->Alice 10, Charlie->David 30.
func Settle(balances map[MemberID]int64) ([]Settlement, error) {
	var sum int64
	for _, b := range balances {
		var ok bool
		if sum, ok = add(sum, b); !ok || b == math.MinInt64 {
			return nil, ErrOverflow
		}
	}
	if sum != 0 {
		return nil, fmt.Errorf("balances sum to %d: %w", sum, ErrUnbalanced)
	}
	var debtors, creditors []party
	for m, b := range balances {
		switch {
		case b < 0:
			debtors = append(debtors, party{m, -b})
		case b > 0:
			creditors = append(creditors, party{m, b})
		}
	}
	var out []Settlement
	for len(debtors) > 0 && len(creditors) > 0 {
		d, c := largest(debtors), largest(creditors)
		amount := min(debtors[d].amount, creditors[c].amount)
		out = append(out, Settlement{From: debtors[d].id, To: creditors[c].id, Amount: amount})
		debtors[d].amount -= amount
		creditors[c].amount -= amount
		if debtors[d].amount == 0 {
			debtors = slices.Delete(debtors, d, d+1)
		}
		if creditors[c].amount == 0 {
			creditors = slices.Delete(creditors, c, c+1)
		}
	}
	slices.SortFunc(out, func(a, b Settlement) int {
		if c := cmp.Compare(a.From, b.From); c != 0 {
			return c
		}
		return cmp.Compare(a.To, b.To)
	})
	return out, nil
}

// add returns a+b and false if it overflows int64.
func add(a, b int64) (int64, bool) {
	s := a + b
	if (b > 0 && s < a) || (b < 0 && s > a) {
		return 0, false
	}
	return s, true
}

// credit adds amount to m's balance (amount may be negative), checking overflow.
func credit(balances map[MemberID]int64, m MemberID, amount int64) error {
	s, ok := add(balances[m], amount)
	if !ok {
		return ErrOverflow
	}
	balances[m] = s
	return nil
}

type party struct {
	id     MemberID
	amount int64
}

// largest returns the index of the party with the largest amount, smallest
// MemberID on ties.
func largest(ps []party) int {
	best := 0
	for i, p := range ps[1:] {
		if p.amount > ps[best].amount || (p.amount == ps[best].amount && p.id < ps[best].id) {
			best = i + 1
		}
	}
	return best
}
