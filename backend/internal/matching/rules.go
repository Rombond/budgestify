package matching

import "strings"

// Signs a Rule may require of a line's amount.
const (
	SignAny = "any"
	SignIn  = "in"  // inflow: positive amount
	SignOut = "out" // outflow: negative amount
)

// Rule is a Categorisation rule's condition as matching sees it. Every set condition must hold (a rule with no
// condition set matches nothing: Constrains reports it). Text conditions are case-insensitive plain text, never
// patterns. MinMinor and MaxMinor bound the amount's absolute value in minor units, in AmountCurrency; a line in
// another currency never matches a rule with an amount bound.
type Rule struct {
	ID             string
	Contains       string
	StartsWith     string
	MerchantKey    string // exact match on the line's Merchant key (internal/merchant)
	AccountID      string
	Sign           string
	AmountCurrency string
	MinMinor       *int64
	MaxMinor       *int64
}

// Line is a Transaction as the rules see it.
type Line struct {
	Description string
	MerchantKey string
	Minor       int64
	Currency    string
	AccountID   string
}

// Constrains is true when the rule has at least one condition.
func (r Rule) Constrains() bool {
	return r.Contains != "" || r.StartsWith != "" || r.MerchantKey != "" || r.AccountID != "" || (r.Sign != "" && r.Sign != SignAny) ||
		r.MinMinor != nil || r.MaxMinor != nil
}

// Matches reports whether l satisfies every condition of r.
func (r Rule) Matches(l Line) bool {
	if !r.Constrains() || l.Minor == 0 {
		return false
	}
	desc := strings.ToLower(l.Description)
	switch {
	case r.Contains != "" && !strings.Contains(desc, strings.ToLower(r.Contains)):
		return false
	case r.StartsWith != "" && !strings.HasPrefix(strings.TrimSpace(desc), strings.ToLower(r.StartsWith)):
		return false
	case r.MerchantKey != "" && r.MerchantKey != l.MerchantKey:
		return false
	case r.AccountID != "" && r.AccountID != l.AccountID:
		return false
	case r.Sign == SignIn && l.Minor < 0, r.Sign == SignOut && l.Minor > 0:
		return false
	}
	if r.MinMinor != nil || r.MaxMinor != nil {
		if r.AmountCurrency != l.Currency {
			return false
		}
		abs := l.Minor
		if abs < 0 {
			abs = -abs // a minor-unit magnitude comparison, no arithmetic on money
		}
		if (r.MinMinor != nil && abs < *r.MinMinor) || (r.MaxMinor != nil && abs > *r.MaxMinor) {
			return false
		}
	}
	return true
}

// Apply returns the first rule of rules, in the order given (priority order), that matches l.
func Apply(rules []Rule, l Line) (Rule, bool) {
	for _, r := range rules {
		if r.Matches(l) {
			return r, true
		}
	}
	return Rule{}, false
}
