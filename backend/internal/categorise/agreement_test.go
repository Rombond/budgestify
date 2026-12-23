package categorise

import "testing"

func TestIndependentSourcesAgreeingBoostTheConfidence(t *testing.T) {
	// built-in IGA (60) + Plaid groceries HIGH (70): max + 15
	q := Query{MerchantKey: "IGA", Guess: iga, Sign: "out", Primary: "FOOD_AND_DRINK", Detailed: "FOOD_AND_DRINK_GROCERIES", Confidence: "HIGH"}
	r := Suggest(q, Evidence{}, seeds)
	if r.Best == nil || r.Best.CategoryID != "c-groc" || r.Best.Confidence != 85 {
		t.Fatalf("builtin + connector = %+v", r.Best)
	}
	// a non-learned suggestion never reaches Auto-apply's 90
	q.Confidence = "VERY_HIGH" // 80 + 15
	if r := Suggest(q, Evidence{}, seeds); r.Best == nil || r.Best.Confidence != MaxUnlearned || r.Best.Source == SourceLearned {
		t.Fatalf("capped = %+v", r.Best)
	}
	// learned (2 of 2: 67) + built-in: boosted, still the learned suggestion
	e := Evidence{Merchant: map[string]Counts{"IGA": {"c-groc": 2}}}
	r = Suggest(Query{MerchantKey: "IGA", Guess: iga, Sign: "out"}, e, seeds)
	if r.Best == nil || r.Best.Source != SourceLearned || r.Best.Confidence != 82 {
		t.Fatalf("learned + builtin = %+v", r.Best)
	}
	// agreement on a category does not help another one
	r = Suggest(Query{MerchantKey: "IGA", Guess: iga, Sign: "out", Primary: "FOOD_AND_DRINK", Detailed: "FOOD_AND_DRINK_RESTAURANT", Confidence: "HIGH"}, Evidence{}, seeds)
	if r.Best == nil || r.Best.CategoryID != "c-rest" || r.Best.Confidence != 70 || len(r.Alternatives) != 1 || r.Alternatives[0].Confidence != 60 {
		t.Fatalf("disagreement = %+v", r)
	}
}

func TestDependentSignalsDoNotBoost(t *testing.T) {
	// exact and prefix history are the same kind of evidence
	e := Evidence{Merchant: map[string]Counts{"LA CAVE": {"c-rest": 3}, "LA CAVE BIS": {"c-rest": 3}}}
	r := Suggest(Query{MerchantKey: "LA CAVE", Sign: "out"}, e, seeds)
	if r.Best == nil || r.Best.Confidence != 75 { // 100*3/4
		t.Fatalf("exact + prefix = %+v", r.Best)
	}
}
