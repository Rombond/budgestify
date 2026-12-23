package categorise

import "testing"

var seeds = map[string]string{"groceries": "c-groc", "restaurants": "c-rest", "fuel": "c-fuel", "salary": "c-sal", "income": "c-inc",
	"public_transport": "c-pt", "utilities": "c-util", "shopping": "c-shop", "subscriptions": "c-sub"}

func ev() Evidence {
	return Evidence{
		Merchant: map[string]Counts{
			"COUCHE TARD":        {"c-fuel": 3, "c-rest": 1},
			"CAFE OLIMPICO":      {"c-rest": 1},
			"BOULANGERIE PAUL":   {"c-rest": 2},
			"BOULANGERIE PAUL 2": {"c-groc": 2},
			"LA CAVE":            {"c-rest": 5},
			"LA CAVE BIS":        {"c-rest": 2},
			"LOTO":               {"c-shop": 2, "c-rest": 2},
		},
		Connector: map[string]Counts{"FOOD_AND_DRINK_GROCERIES": {"c-groc": 4}},
	}
}

func TestLearnedExactMerchantWinsAndScoresByShare(t *testing.T) {
	r := Suggest(Query{MerchantKey: "COUCHE TARD", Sign: "out"}, ev(), seeds)
	if r.Best == nil || r.Best.CategoryID != "c-fuel" || r.Best.Source != SourceLearned || r.Best.Reason != ReasonMerchantHistory {
		t.Fatalf("best = %+v", r.Best)
	}
	if want := 100 * 3 / 5; r.Best.Confidence != want { // round(100*3/(4+1))
		t.Fatalf("confidence = %d, want %d", r.Best.Confidence, want)
	}
	if len(r.Alternatives) != 1 || r.Alternatives[0].CategoryID != "c-rest" {
		t.Fatalf("alternatives = %+v", r.Alternatives)
	}
}

func TestOneExampleOrATieIsOnlyAnAlternative(t *testing.T) {
	if r := Suggest(Query{MerchantKey: "CAFE OLIMPICO", Sign: "out"}, ev(), seeds); r.Best != nil || len(r.Alternatives) != 1 {
		t.Fatalf("one example: %+v", r)
	}
	if r := Suggest(Query{MerchantKey: "LOTO", Sign: "out"}, ev(), seeds); r.Best != nil || len(r.Alternatives) != 2 {
		t.Fatalf("tie: %+v", r)
	}
}

func TestLearnedConnectorCategoryScalesDown(t *testing.T) {
	r := Suggest(Query{MerchantKey: "NEW SHOP", Sign: "out", Detailed: "FOOD_AND_DRINK_GROCERIES", Primary: "FOOD_AND_DRINK", Confidence: "LOW"}, ev(), seeds)
	if r.Best == nil || r.Best.Reason != ReasonConnectorHistory || r.Best.Confidence != 79 { // 100*4/5 = 80, x0.8 = 64, +15: the Plaid category (LOW) agrees
		t.Fatalf("best = %+v", r.Best)
	}
}

func TestConnectorCategoryMapsToASeedOnlyWhenTheSetHasIt(t *testing.T) {
	q := Query{MerchantKey: "X", Sign: "out", Primary: "TRANSPORTATION", Detailed: "TRANSPORTATION_GAS", Confidence: "HIGH"}
	r := Suggest(q, Evidence{}, seeds)
	if r.Best == nil || r.Best.CategoryID != "c-fuel" || r.Best.Source != SourceConnector || r.Best.Confidence != 70 {
		t.Fatalf("best = %+v", r.Best)
	}
	if r := Suggest(q, Evidence{}, map[string]string{}); r.Best != nil {
		t.Fatalf("suggested a seed the set lacks: %+v", r.Best)
	}
	// primary only: 10 less
	r = Suggest(Query{Sign: "out", Primary: "GENERAL_MERCHANDISE", Detailed: "GENERAL_MERCHANDISE_OTHER", Confidence: "VERY_HIGH"}, Evidence{}, seeds)
	if r.Best == nil || r.Best.CategoryID != "c-shop" || r.Best.Confidence != 70 {
		t.Fatalf("primary only = %+v", r.Best)
	}
}

func TestPlaidSeedTable(t *testing.T) {
	for _, c := range []struct {
		primary, detailed, level, seed string
		conf                           int
		ok                             bool
	}{
		{"FOOD_AND_DRINK", "FOOD_AND_DRINK_GROCERIES", "VERY_HIGH", "groceries", 80, true},
		{"FOOD_AND_DRINK", "FOOD_AND_DRINK_GROCERIES", "HIGH", "groceries", 70, true},
		{"FOOD_AND_DRINK", "FOOD_AND_DRINK_GROCERIES", "MEDIUM", "groceries", 50, true},
		{"FOOD_AND_DRINK", "FOOD_AND_DRINK_GROCERIES", "LOW", "groceries", 30, true},
		{"FOOD_AND_DRINK", "FOOD_AND_DRINK_VENDING", "HIGH", "restaurants", 60, true},
		{"RENT_AND_UTILITIES", "RENT_AND_UTILITIES_INTERNET_AND_CABLE", "HIGH", "internet_phone", 70, true},
		{"INCOME", "INCOME_WAGES", "VERY_HIGH", "salary", 80, true},
		{"INCOME", "INCOME_SALARY", "VERY_HIGH", "salary", 80, true}, // taxonomy v2
		{"INCOME", "INCOME_DIVIDENDS", "VERY_HIGH", "income", 70, true},
		{"BANK_FEES", "BANK_FEES_ATM_FEES", "VERY_HIGH", "bank_fees", 70, true},
		{"NEW_PRIMARY", "NEW_PRIMARY_THING", "VERY_HIGH", "", 0, false},
		{"FOOD_AND_DRINK", "FOOD_AND_DRINK_GROCERIES", "UNKNOWN", "", 0, false},
		{"FOOD_AND_DRINK", "FOOD_AND_DRINK_GROCERIES", "", "", 0, false},
	} {
		seed, conf, ok := PlaidSeed(c.primary, c.detailed, c.level)
		if seed != c.seed || conf != c.conf || ok != c.ok {
			t.Errorf("PlaidSeed(%s,%s,%s) = %q %d %v, want %q %d %v", c.primary, c.detailed, c.level, seed, conf, ok, c.seed, c.conf, c.ok)
		}
	}
}

func TestTransfersAreFlaggedAndGetNoConnectorCategory(t *testing.T) {
	for _, q := range []Query{
		{Primary: "TRANSFER_OUT", Detailed: "TRANSFER_OUT_ACCOUNT_TRANSFER", Confidence: "VERY_HIGH", Sign: "out"},
		{Primary: "TRANSFER_OUT", Detailed: "TRANSFER_OUT_WIRE_TRANSFER", Confidence: "HIGH", Sign: "out"}, // taxonomy v2
		{Primary: "TRANSFER_IN", Detailed: "TRANSFER_IN_DEPOSIT", Confidence: "HIGH", Sign: "in"},
		{Primary: "TRANSFER_OUT", Detailed: "TRANSFER_OUT_ACCOUNT_TRANSFER", Confidence: "LOW", Sign: "out"}, // any confidence
		{Primary: "TRANSFER_IN", Sign: "in"}, // primary alone
		{Primary: "LOAN_PAYMENTS", Detailed: "LOAN_PAYMENTS_CREDIT_CARD_PAYMENT", Confidence: "HIGH", Sign: "out"},
	} {
		r := Suggest(q, Evidence{}, seeds)
		if !r.PossibleTransfer || r.Best != nil || len(r.Alternatives) != 0 {
			t.Fatalf("%+v → %+v", q, r)
		}
	}
}

func TestBuiltinCanadianMerchants(t *testing.T) {
	for key, want := range map[string]string{"IGA EXTRA MARCHE": "c-groc", "IGA": "c-groc", "SUPER C": "c-groc", "HYDRO QUEBEC": "c-util",
		"STM": "c-pt", "NETFLIX": "c-sub", "NETFLIX COM": "c-sub", "AMAZON": "c-shop", "PETRO CANADA": "c-fuel"} {
		r := Suggest(Query{MerchantKey: key, Sign: "out"}, Evidence{}, seeds)
		if r.Best == nil || r.Best.CategoryID != want || r.Best.Source != SourceBuiltin || r.Best.Confidence != 60 {
			t.Errorf("%s → %+v", key, r.Best)
		}
	}
	if r := Suggest(Query{MerchantKey: "IGAMEZ", Sign: "out"}, Evidence{}, seeds); r.Best != nil {
		t.Fatalf("matched inside a word: %+v", r.Best)
	}
}

func TestInflowsNeverGetExpenseSeedsAndOutflowsNeverIncome(t *testing.T) {
	if r := Suggest(Query{MerchantKey: "IGA", Sign: "in"}, Evidence{}, seeds); r.Best != nil {
		t.Fatalf("refund of IGA got %+v", r.Best)
	}
	q := Query{Sign: "in", Primary: "FOOD_AND_DRINK", Detailed: "FOOD_AND_DRINK_RESTAURANT", Confidence: "HIGH"}
	if r := Suggest(q, Evidence{}, seeds); r.Best != nil {
		t.Fatalf("inflow got %+v", r.Best)
	}
	if r := Suggest(Query{Sign: "out", Primary: "INCOME", Detailed: "INCOME_WAGES", Confidence: "HIGH"}, Evidence{}, seeds); r.Best != nil {
		t.Fatalf("outflow got %+v", r.Best)
	}
	if r := Suggest(Query{Sign: "in", Primary: "INCOME", Detailed: "INCOME_WAGES", Confidence: "HIGH"}, Evidence{}, seeds); r.Best == nil || r.Best.CategoryID != "c-sal" {
		t.Fatalf("salary = %+v", r.Best)
	}
	// learned history is allowed on an inflow (a User's own refund habit)
	e := Evidence{MerchantIn: map[string]Counts{"IGA": {"c-groc": 3}}}
	if r := Suggest(Query{MerchantKey: "IGA", Sign: "in"}, e, seeds); r.Best == nil || r.Best.Source != SourceLearned {
		t.Fatalf("learned inflow = %+v", r.Best)
	}
}

func TestPrefixLearningRanksBelowEverythingElse(t *testing.T) {
	// "BOULANGERIE PAUL 3": nothing exact; the prefix BOULANGERIE sees PAUL (restaurants 2) and PAUL 2 (groceries 2): a tie
	r := Suggest(Query{MerchantKey: "BOULANGERIE PAUL 3", Sign: "out"}, ev(), seeds)
	if r.Best != nil || len(r.Alternatives) != 2 {
		t.Fatalf("prefix tie = %+v", r)
	}
	// LA CAVE PLAZA: prefix LA sees LA CAVE (5) and LA CAVE BIS (2): restaurants 7, x0.6 of 100*7/8 = 88 -> 53
	r = Suggest(Query{MerchantKey: "LA CAVE PLAZA", Sign: "out"}, ev(), seeds)
	if r.Best == nil || r.Best.CategoryID != "c-rest" || r.Best.Reason != ReasonSimilarMerchant || r.Best.Confidence != 53 {
		t.Fatalf("prefix = %+v", r.Best)
	}
	// a built-in outranks a prefix guess
	e := Evidence{Merchant: map[string]Counts{"IGA SOMETHING": {"c-rest": 9}}}
	if r := Suggest(Query{MerchantKey: "IGA OTHER", Sign: "out"}, e, seeds); r.Best == nil || r.Best.Source != SourceBuiltin {
		t.Fatalf("builtin vs prefix = %+v", r.Best)
	}
}

func TestTiersOrderAndDeduplicate(t *testing.T) {
	e := Evidence{Merchant: map[string]Counts{"IGA": {"c-groc": 4}}}
	q := Query{MerchantKey: "IGA", Sign: "out", Primary: "FOOD_AND_DRINK", Detailed: "FOOD_AND_DRINK_RESTAURANT", Confidence: "HIGH"}
	r := Suggest(q, e, seeds)
	if r.Best == nil || r.Best.CategoryID != "c-groc" || r.Best.Source != SourceLearned {
		t.Fatalf("best = %+v", r.Best)
	}
	if len(r.Alternatives) != 1 || r.Alternatives[0].CategoryID != "c-rest" { // the builtin groceries duplicate is dropped
		t.Fatalf("alternatives = %+v", r.Alternatives)
	}
}

func TestEvidenceIsKeptPerSign(t *testing.T) {
	// a Merchant seen as income (a refund) teaches nothing about its purchases, and the other way round
	e := Evidence{MerchantIn: map[string]Counts{"ACME": {"c-sal": 5}}, Merchant: map[string]Counts{"SHOPCO": {"c-groc": 5}}}
	if r := Suggest(Query{MerchantKey: "ACME", Sign: "out"}, e, seeds); r.Best != nil || len(r.Alternatives) != 0 {
		t.Fatalf("outflow learned from income: %+v", r)
	}
	if r := Suggest(Query{MerchantKey: "ACME", Sign: "in"}, e, seeds); r.Best == nil || r.Best.CategoryID != "c-sal" {
		t.Fatalf("inflow = %+v", r)
	}
	if r := Suggest(Query{MerchantKey: "SHOPCO", Sign: "in"}, e, seeds); r.Best != nil {
		t.Fatalf("inflow learned from purchases: %+v", r)
	}
}
