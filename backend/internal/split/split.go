// Package split turns Split rules into the Shares of a Shared expense and
// computes Member balances from Shared expenses and the Settlements that clear
// them. Pure: no DB, no HTTP. Balances and Settle work in one currency, int64 minor units.
//
// Totals and shares are never negative: Shares and Balances reject them. Money
// a merchant gives back on a Shared expense is not a negative Shared expense;
// the caller nets it into the Shared expense it reverses (total minus the
// money given back) and computes its Shares again on the net total. When
// nothing is left (ErrZeroTotal), the Shared expense is dropped from Balances.
// A payment between Members is a Settlement, never a Shared expense.
package split

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/Rombond/budgestify/backend/internal/money"
)

// ErrSharesMismatch is returned when a SharedExpense's shares do not sum to its total.
var ErrSharesMismatch = errors.New("split: shares do not sum to total")

// ErrInvalidSharedExpense is returned for an empty Payer, a Total with no
// currency, a negative Total, or a share with an empty Member or a negative amount.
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
// beneficiary's share (from Shares), all in the total's currency.
type SharedExpense struct {
	Payer  MemberID
	Total  money.Amount
	Shares map[MemberID]money.Amount
}

// Balances returns each Member balance, in minor units of the expenses' one
// currency (else money.ErrCurrencyMismatch), from the Shared expenses, reduced by
// the Settlements already paid (From's balance rises, To's falls by Amount).
// Positive means the Member is owed
// money, negative means they owe. The balances always sum to 0.
func Balances(expenses []SharedExpense, paid []Settlement) (map[MemberID]int64, error) {
	balances := make(map[MemberID]int64)
	var currency money.Currency
	for i, e := range expenses {
		if err := checkExpense(e, currency); err != nil {
			return nil, fmt.Errorf("shared expense %d: %w", i, err)
		}
		currency = e.Total.Currency()
		if err := adjust(balances, e.Payer, e.Total.Minor()); err != nil {
			return nil, fmt.Errorf("shared expense %d: %w", i, err)
		}
		for m, share := range e.Shares {
			if err := adjust(balances, m, -share.Minor()); err != nil {
				return nil, fmt.Errorf("shared expense %d: %w", i, err)
			}
		}
	}
	for i, s := range paid {
		if s.From == "" || s.To == "" || s.Amount < 0 {
			return nil, fmt.Errorf("paid settlement %d: %w", i, ErrInvalidSettlement)
		}
		if err := adjust(balances, s.From, s.Amount); err != nil {
			return nil, fmt.Errorf("paid settlement %d: %w", i, err)
		}
		if err := adjust(balances, s.To, -s.Amount); err != nil {
			return nil, fmt.Errorf("paid settlement %d: %w", i, err)
		}
	}
	return balances, nil
}

// Settlement is a payment of Amount from From (negative Member balance) to
// To (positive Member balance).
type Settlement struct {
	From   MemberID
	To     MemberID
	Amount int64
}

// Settle returns Settlements that clear balances (which must sum to 0, else
// ErrUnbalanced), using greedy matching: repeatedly the Member who owes the
// most pays the Member who is owed the most, the smaller of the two amounts.
// Zero balances are ignored; at most n-1 Settlements result for n non-zero
// balances.
//
// Deterministic: when two Members owe (or are owed) the same amount, the smaller MemberID goes first. The result is then sorted by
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
	var owing, owed []party
	for m, b := range balances {
		switch {
		case b < 0:
			owing = append(owing, party{m, -b})
		case b > 0:
			owed = append(owed, party{m, b})
		}
	}
	var out []Settlement
	for len(owing) > 0 && len(owed) > 0 {
		d, c := largest(owing), largest(owed)
		amount := min(owing[d].amount, owed[c].amount)
		out = append(out, Settlement{From: owing[d].id, To: owed[c].id, Amount: amount})
		owing[d].amount -= amount
		owed[c].amount -= amount
		if owing[d].amount == 0 {
			owing = slices.Delete(owing, d, d+1)
		}
		if owed[c].amount == 0 {
			owed = slices.Delete(owed, c, c+1)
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

// checkExpense validates e, whose currency must be currency unless that is
// still the zero Currency (first expense).
func checkExpense(e SharedExpense, currency money.Currency) error {
	if e.Payer == "" || e.Total.Currency().Code() == "" || e.Total.Minor() < 0 {
		return ErrInvalidSharedExpense
	}
	if currency.Code() != "" && e.Total.Currency() != currency {
		return fmt.Errorf("%s, not %s: %w", e.Total.Currency().Code(), currency.Code(), money.ErrCurrencyMismatch)
	}
	sum, err := money.New(0, e.Total.Currency().Code())
	if err != nil {
		return err
	}
	for m, share := range e.Shares {
		if m == "" || share.Minor() < 0 {
			return fmt.Errorf("empty Member or negative share: %w", ErrInvalidSharedExpense)
		}
		if sum, err = sum.Add(share); errors.Is(err, money.ErrOverflow) {
			return fmt.Errorf("%w: %w", ErrOverflow, err)
		} else if err != nil {
			return err
		}
	}
	if sum != e.Total {
		return fmt.Errorf("shares sum to %v, total is %v: %w", sum, e.Total, ErrSharesMismatch)
	}
	return nil
}

// add returns a+b and false if it overflows int64.
func add(a, b int64) (int64, bool) {
	s := a + b
	if (b > 0 && s < a) || (b < 0 && s > a) {
		return 0, false
	}
	return s, true
}

// adjust adds amount to m's balance (amount may be negative), checking overflow.
func adjust(balances map[MemberID]int64, m MemberID, amount int64) error {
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
