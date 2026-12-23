package categorise

import "testing"

func TestWeakHistoryConfirmedByOthersStaysBelowAutoApply(t *testing.T) {
	// Connector history (80*4/5 = 64... here 4 lines: ~64) + Plaid VERY_HIGH 80 + built-in IGA
	e := Evidence{Connector: map[string]Counts{"FOOD_AND_DRINK_GROCERIES": {"c-groc": 4}}}
	q := Query{MerchantKey: "IGA", Guess: iga, Sign: "out", Primary: "FOOD_AND_DRINK", Detailed: "FOOD_AND_DRINK_GROCERIES", Confidence: "VERY_HIGH"}
	if r := Suggest(q, e, seeds); r.Best == nil || r.Best.Confidence > MaxUnlearned {
		t.Fatalf("connector history + plaid + builtin = %+v", r.Best)
	}
	// Merchant history 2 of 3 lines (50) + Plaid 80
	e = Evidence{Merchant: map[string]Counts{"NEW SHOP": {"c-groc": 2, "c-rest": 0}}}
	e.Merchant["NEW SHOP"] = Counts{"c-groc": 2}
	e.Merchant["NEW SHOP"]["c-rest"] = 1
	q = Query{MerchantKey: "NEW SHOP", Sign: "out", Primary: "FOOD_AND_DRINK", Detailed: "FOOD_AND_DRINK_GROCERIES", Confidence: "VERY_HIGH"}
	if r := Suggest(q, e, seeds); r.Best == nil || r.Best.CategoryID != "c-groc" || r.Best.Confidence != MaxUnlearned {
		t.Fatalf("weak history + plaid = %+v", r.Best)
	}
	// strong history (80) + built-in still reaches 95
	e = Evidence{Merchant: map[string]Counts{"IGA": {"c-groc": 4}}}
	if r := Suggest(Query{MerchantKey: "IGA", Guess: iga, Sign: "out"}, e, seeds); r.Best == nil || r.Best.Confidence != 95 {
		t.Fatalf("strong history + builtin = %+v", r.Best)
	}
}

func TestConnectorHistoryIsTheSameSignalAsMerchantHistory(t *testing.T) {
	e := Evidence{
		Merchant:  map[string]Counts{"NEW SHOP": {"c-groc": 5}},
		Connector: map[string]Counts{"FOOD_AND_DRINK_GROCERIES": {"c-groc": 5}},
	}
	r := Suggest(Query{MerchantKey: "NEW SHOP", Sign: "out", Detailed: "FOOD_AND_DRINK_GROCERIES"}, e, seeds)
	if r.Best == nil || r.Best.Confidence != 83 { // 100*5/6, no boost
		t.Fatalf("best = %+v", r.Best)
	}
}

func TestBestIsTheStrongestProposableCandidate(t *testing.T) {
	// Plaid says restaurants at 70, built-in says groceries at 60 + history... groceries wins by agreement (60 builtin
	// alone vs restaurants 70): restaurants first. Add Plaid groceries LOW (30): groceries 75 > restaurants 70.
	e := Evidence{Connector: map[string]Counts{"FOOD_AND_DRINK_RESTAURANT": {"c-rest": 2}}}
	q := Query{MerchantKey: "IGA", Guess: iga, Sign: "out", Primary: "FOOD_AND_DRINK", Detailed: "FOOD_AND_DRINK_GROCERIES", Confidence: "HIGH"}
	r := Suggest(q, e, seeds)
	if r.Best == nil || r.Best.CategoryID != "c-groc" || r.Best.Confidence != 85 {
		t.Fatalf("best = %+v", r.Best)
	}
	// ties keep the tier order; alternatives are by confidence
	r = Suggest(Query{MerchantKey: "IGA", Guess: iga, Sign: "out", Primary: "FOOD_AND_DRINK", Detailed: "FOOD_AND_DRINK_RESTAURANT", Confidence: "HIGH"}, Evidence{}, seeds)
	if r.Best == nil || r.Best.CategoryID != "c-rest" || len(r.Alternatives) != 1 || r.Alternatives[0].CategoryID != "c-groc" {
		t.Fatalf("order = %+v", r)
	}
}
