package portfolio

import (
	"fmt"
	"math"
	"sort"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
)

// OpKind is the kind of an Operation.
type OpKind string

// Operation kinds.
const (
	Buy          OpKind = "buy"
	Sell         OpKind = "sell"
	Dividend     OpKind = "dividend"
	Interest     OpKind = "interest"
	Fee          OpKind = "fee"
	Contribution OpKind = "contribution"
	Withdrawal   OpKind = "withdrawal"
	Split        OpKind = "split"
)

var opKinds = map[OpKind]bool{Buy: true, Sell: true, Dividend: true, Interest: true, Fee: true, Contribution: true,
	Withdrawal: true, Split: true}

// Operation is a dated event on an investment Account. Quantity and Price are exact decimal text ("" for none);
// for a split, Quantity is the ratio of new units per old unit. Amount is the gross amount (quantity x price for
// a buy or sale, rounded half to even), Fees extra costs of a buy or sale.
type Operation struct {
	ID, AccountID, SecurityID string
	Kind                      OpKind
	Date                      string
	Quantity, Price           string
	Amount, Fees              money.Amount
	ExternalID                string
	// Security is the Security the Operation concerns, filled by the Service on what it returns.
	Security *Security
}

// Holding is the Position of one Security that a list of Operations leads to, at average cost. Closed
// positions (Quantity 0) are kept for their Realized gain.
type Holding struct {
	SecurityID string
	Quantity   decimal.Decimal
	CostBasis  money.Amount // fees included; a sale removes its share proportionally
	Realized   money.Amount // sale proceeds - fees - the cost basis removed, summed over sales
	// CostUnknown: the Connector did not report the cost (CostBasis is zero): no gain, no return (ADR 0017).
	CostUnknown bool
}

// Replay computes the Holdings of Operations given in order (by date, then creation). A buy adds its amount
// and fees to the cost basis; a sale removes quantity/held of it and realises the rest; a split multiplies the
// quantity and leaves the cost basis alone; other kinds do not change a Position. Selling more than is held is
// ErrOversell. Operations without a Security are ignored.
func Replay(ops []Operation) ([]Holding, error) {
	type state struct {
		qty             decimal.Decimal
		basis, realized int64
		cur             string
	}
	by := map[string]*state{}
	// within a day the order of entry does not matter: buys come first, then splits, then sales, so a sale
	// recorded before the buy of the same day is not refused
	ops = append([]Operation(nil), ops...)
	sort.SliceStable(ops, func(i, j int) bool {
		if ops[i].Date != ops[j].Date {
			return ops[i].Date < ops[j].Date
		}
		return dayRank(ops[i].Kind) < dayRank(ops[j].Kind)
	})
	for _, o := range ops {
		if o.SecurityID == "" {
			continue
		}
		st := by[o.SecurityID]
		if st == nil {
			st = &state{cur: o.Amount.Currency().Code()}
			by[o.SecurityID] = st
		}
		if o.Amount.Currency().Code() != st.cur {
			return nil, fmt.Errorf("replay: security %s used in two currencies", o.SecurityID)
		}
		switch o.Kind {
		case Buy:
			q, err := decimal.NewFromString(o.Quantity)
			if err != nil {
				return nil, fmt.Errorf("replay: quantity of %s: %w", o.ID, err)
			}
			st.qty = st.qty.Add(q)
			var ok bool
			if st.basis, ok = sum(st.basis, o.Amount.Minor(), o.Fees.Minor()); !ok {
				return nil, errTooLarge
			}
		case Sell:
			q, err := decimal.NewFromString(o.Quantity)
			if err != nil {
				return nil, fmt.Errorf("replay: quantity of %s: %w", o.ID, err)
			}
			if q.GreaterThan(st.qty) {
				return nil, ErrOversell
			}
			removed := st.basis
			if !q.Equal(st.qty) {
				removed = decimal.NewFromInt(st.basis).Mul(q).Div(st.qty).RoundBank(0).IntPart() // minor units
			}
			st.qty = st.qty.Sub(q)
			var ok bool
			if st.basis, ok = sum(st.basis, -removed); !ok {
				return nil, errTooLarge
			}
			if st.realized, ok = sum(st.realized, o.Amount.Minor(), -o.Fees.Minor(), -removed); !ok {
				return nil, errTooLarge
			}
		case Split:
			r, err := decimal.NewFromString(o.Quantity)
			if err != nil || !r.IsPositive() {
				return nil, fmt.Errorf("replay: ratio of %s", o.ID)
			}
			st.qty = st.qty.Mul(r).Round(maxDecimals) // stays within the column
		}
	}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Holding, 0, len(keys))
	for _, k := range keys {
		st := by[k]
		basis, err := money.New(st.basis, st.cur)
		if err != nil {
			return nil, err
		}
		realized, err := money.New(st.realized, st.cur)
		if err != nil {
			return nil, err
		}
		out = append(out, Holding{SecurityID: k, Quantity: st.qty, CostBasis: basis, Realized: realized})
	}
	return out, nil
}

var errTooLarge = fmt.Errorf("%w: amount too large", ledger.ErrInvalid)

func dayRank(k OpKind) int {
	switch k {
	case Split:
		return 1
	case Sell:
		return 2
	}
	return 0
}

// sum adds int64s, ok false on overflow.
func sum(first int64, rest ...int64) (int64, bool) {
	acc := first
	for _, v := range rest {
		if (v > 0 && acc > math.MaxInt64-v) || (v < 0 && acc < math.MinInt64-v) {
			return 0, false
		}
		acc += v
	}
	return acc, true
}
