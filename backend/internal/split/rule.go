package split

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Rombond/budgestify/backend/internal/money"
)

// ErrNoParticipants is returned by Shares when no Member takes part.
var ErrNoParticipants = errors.New("split: no participants")

// ErrZeroTotal is returned by Shares for a zero total.
var ErrZeroTotal = errors.New("split: zero total")

// ErrZeroIncomes is returned by Shares when an income-proportional rule has
// only zero incomes, so there is no ratio to split by.
var ErrZeroIncomes = errors.New("split: all incomes are zero")

// ErrPercentagesSum is returned by Shares when fixed shares do not sum to 10000 basis points.
var ErrPercentagesSum = errors.New("split: fixed shares do not sum to 10000 basis points")

// ErrInvalidRule is returned by Shares for an unknown rule kind, a duplicate
// or empty participant, a missing or negative weight or amount, an entry for
// a Member who is not a participant, or a negative total.
var ErrInvalidRule = errors.New("split: invalid split rule")

// RuleKind is the kind of a Split rule.
type RuleKind int

// The Split rule kinds.
const (
	// Equal divides the total equally between participants.
	Equal RuleKind = iota + 1
	// IncomeProportional divides in proportion to each Member's planned
	// monthly income (Rule.Incomes, all in Rule.Reference currency).
	IncomeProportional
	// FixedShares divides by fixed percentages (Rule.BasisPoints, summing to 10000).
	FixedShares
	// ExactAmounts takes the given amounts (Rule.Amounts), which must sum to the total.
	ExactAmounts
)

// Rule is a Split rule. Only the field matching Kind is read.
type Rule struct {
	Kind RuleKind
	// Reference is the Household's Reference currency code (IncomeProportional).
	Reference string
	// Incomes is each participant's planned monthly income (IncomeProportional).
	Incomes map[MemberID]money.Amount
	// BasisPoints is each participant's share in 1/10000 (FixedShares).
	BasisPoints map[MemberID]int64
	// Amounts is each participant's share, in the total's currency (ExactAmounts).
	Amounts map[MemberID]money.Amount
}

// Shares divides a Shared expense's total between participants by rule. The
// shares are in the total's currency and sum exactly to it. Participants are
// taken in MemberID order, so leftover minor units of money.Split go to the
// smaller MemberIDs on ties, whatever order they are given in.
func Shares(rule Rule, total money.Amount, participants []MemberID) (map[MemberID]money.Amount, error) {
	if len(participants) == 0 {
		return nil, ErrNoParticipants
	}
	ps := slices.Sorted(slices.Values(participants))
	if len(slices.Compact(slices.Clone(ps))) != len(ps) {
		return nil, fmt.Errorf("duplicate participant: %w", ErrInvalidRule)
	}
	if ps[0] == "" { // sorted: the empty MemberID comes first
		return nil, fmt.Errorf("empty participant: %w", ErrInvalidRule)
	}
	switch {
	case total.Minor() == 0:
		return nil, ErrZeroTotal
	case total.Minor() < 0:
		return nil, fmt.Errorf("negative total: %w", ErrInvalidRule)
	}
	if rule.Kind == ExactAmounts {
		return exactShares(rule.Amounts, total, ps)
	}
	weights, err := ruleWeights(rule, ps)
	if err != nil {
		return nil, err
	}
	parts, err := money.Split(total, weights)
	if err != nil {
		return nil, err
	}
	out := make(map[MemberID]money.Amount, len(ps))
	for i, m := range ps {
		out[m] = parts[i]
	}
	return out, nil
}

// ruleWeights returns the money.Split weights of ps (sorted) under rule.
func ruleWeights(rule Rule, ps []MemberID) ([]int64, error) {
	weights := make([]int64, len(ps))
	switch rule.Kind {
	case Equal:
		for i := range weights {
			weights[i] = 1
		}
	case IncomeProportional:
		ref, err := money.ParseCurrency(rule.Reference)
		if err != nil {
			return nil, fmt.Errorf("reference currency: %w", err)
		}
		var positive bool
		for i, m := range ps {
			income, ok := rule.Incomes[m]
			if !ok || income.Minor() < 0 {
				return nil, fmt.Errorf("income of %s missing or negative: %w", m, ErrInvalidRule)
			}
			if income.Currency() != ref {
				return nil, fmt.Errorf("income of %s in %s, not %s: %w", m, income.Currency().Code(), ref.Code(), money.ErrCurrencyMismatch)
			}
			weights[i] = income.Minor()
			positive = positive || weights[i] > 0
		}
		if err := onlyParticipants(rule.Incomes, ps); err != nil {
			return nil, err
		}
		if !positive {
			return nil, ErrZeroIncomes
		}
	case FixedShares:
		var sum int64
		for i, m := range ps {
			bp, ok := rule.BasisPoints[m]
			if !ok || bp < 0 || bp > 10000 {
				return nil, fmt.Errorf("share of %s missing or out of range: %w", m, ErrInvalidRule)
			}
			weights[i] = bp
			sum += bp // each ≤ 10000, cannot overflow
		}
		if err := onlyParticipants(rule.BasisPoints, ps); err != nil {
			return nil, err
		}
		if sum != 10000 {
			return nil, fmt.Errorf("fixed shares sum to %d: %w", sum, ErrPercentagesSum)
		}
	default:
		return nil, fmt.Errorf("unknown kind %d: %w", rule.Kind, ErrInvalidRule)
	}
	return weights, nil
}

// exactShares checks that amounts covers ps exactly and sums to total.
func exactShares(amounts map[MemberID]money.Amount, total money.Amount, ps []MemberID) (map[MemberID]money.Amount, error) {
	out := make(map[MemberID]money.Amount, len(ps))
	sum, err := money.New(0, total.Currency().Code())
	if err != nil {
		return nil, err
	}
	for _, m := range ps {
		a, ok := amounts[m]
		if !ok || a.Minor() < 0 {
			return nil, fmt.Errorf("amount of %s missing or negative: %w", m, ErrInvalidRule)
		}
		if sum, err = sum.Add(a); err != nil {
			return nil, err
		}
		out[m] = a
	}
	if err := onlyParticipants(amounts, ps); err != nil {
		return nil, err
	}
	if sum != total {
		return nil, fmt.Errorf("exact amounts sum to %v, total is %v: %w", sum, total, ErrSharesMismatch)
	}
	return out, nil
}

// onlyParticipants rejects a rule map with a key outside ps. Callers have
// already found every participant in m, so equal lengths mean no extra key.
func onlyParticipants[V any](m map[MemberID]V, ps []MemberID) error {
	if len(m) != len(ps) {
		return fmt.Errorf("%d entries for %d participants, some for non-participants: %w", len(m), len(ps), ErrInvalidRule)
	}
	return nil
}

// Restrict is rule limited to the Members in keep, for a Personal charge that only the other Members share.
// Equal is unchanged; IncomeProportional keeps the incomes of keep; FixedShares keeps their shares, rebased
// to 10000 basis points (leftovers by largest remainder, smaller MemberID first on ties; ErrInvalidRule when
// they all are 0). ExactAmounts depends on a total and cannot be restricted (ErrInvalidRule). A Member of keep
// with no entry is left out; Shares then refuses the rule.
func Restrict(rule Rule, keep []MemberID) (Rule, error) {
	out := Rule{Kind: rule.Kind, Reference: rule.Reference}
	switch rule.Kind {
	case Equal:
	case IncomeProportional:
		out.Incomes = make(map[MemberID]money.Amount, len(keep))
		for _, m := range keep {
			if a, ok := rule.Incomes[m]; ok {
				out.Incomes[m] = a
			}
		}
	case FixedShares:
		ps := slices.Sorted(slices.Values(keep))
		weights := make([]int64, 0, len(ps))
		kept := make([]MemberID, 0, len(ps))
		for _, m := range ps {
			if bp, ok := rule.BasisPoints[m]; ok && bp >= 0 && bp <= 10000 {
				weights, kept = append(weights, bp), append(kept, m)
			}
		}
		total, err := money.New(10000, "EUR") // only a carrier for the integer split
		if err != nil {
			return Rule{}, err
		}
		parts, err := money.Split(total, weights)
		if err != nil {
			return Rule{}, fmt.Errorf("remaining shares are all 0: %w", ErrInvalidRule)
		}
		out.BasisPoints = make(map[MemberID]int64, len(kept))
		for i, m := range kept {
			out.BasisPoints[m] = parts[i].Minor()
		}
	default:
		return Rule{}, fmt.Errorf("rule kind %d cannot be restricted: %w", rule.Kind, ErrInvalidRule)
	}
	return out, nil
}
