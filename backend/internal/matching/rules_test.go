package matching_test

import (
	"testing"

	"github.com/Rombond/budgestify/backend/internal/matching"
)

func p(v int64) *int64 { return &v }

func TestApplyPicksTheFirstMatchingRuleInPriorityOrder(t *testing.T) {
	rules := []matching.Rule{
		{ID: "amazon-prime", Contains: "amazon prime", MaxMinor: p(1500), AmountCurrency: "EUR"},
		{ID: "amazon", Contains: "AMAZON"},
		{ID: "pay", StartsWith: "salary", Sign: matching.SignIn},
	}
	for name, c := range map[string]struct {
		line matching.Line
		want string
	}{
		"first wins":            {matching.Line{Description: "Amazon Prime", Minor: -599, Currency: "EUR"}, "amazon-prime"},
		"bound falls through":   {matching.Line{Description: "AMAZON PRIME", Minor: -2999, Currency: "EUR"}, "amazon"},
		"other currency":        {matching.Line{Description: "amazon prime", Minor: -599, Currency: "USD"}, "amazon"},
		"case-insensitive":      {matching.Line{Description: "aMaZoN EU", Minor: -10, Currency: "EUR"}, "amazon"},
		"starts with, sign":     {matching.Line{Description: "  Salary Oct", Minor: 250000, Currency: "EUR"}, "pay"},
		"starts with wrong way": {matching.Line{Description: "Oct salary", Minor: 250000, Currency: "EUR"}, ""},
		"sign mismatch":         {matching.Line{Description: "Salary reversal", Minor: -100, Currency: "EUR"}, ""},
		"no match":              {matching.Line{Description: "Bakery", Minor: -300, Currency: "EUR"}, ""},
	} {
		got, ok := matching.Apply(rules, c.line)
		if ok != (c.want != "") || got.ID != c.want {
			t.Errorf("%s: got %q (%v), want %q", name, got.ID, ok, c.want)
		}
	}
}

func TestARuleWithoutConditionMatchesNothingAndAccountIsACondition(t *testing.T) {
	l := matching.Line{Description: "x", Minor: -1, Currency: "EUR", AccountID: "a1"}
	if _, ok := matching.Apply([]matching.Rule{{ID: "empty", Sign: matching.SignAny}}, l); ok {
		t.Fatal("an unconstrained rule matched")
	}
	if _, ok := matching.Apply([]matching.Rule{{ID: "acc", AccountID: "a2"}}, l); ok {
		t.Fatal("wrong account matched")
	}
	if _, ok := matching.Apply([]matching.Rule{{ID: "acc", AccountID: "a1"}}, l); !ok {
		t.Fatal("account did not match")
	}
}
