package categorise

import "testing"

func TestAutomaticTakesTheMostSpecificEvidence(t *testing.T) {
	set := map[string]string{"groceries": "groc", "restaurants": "rest", "pets": "pets", "income": "inc", "travel": "trav",
		"shopping": "shop", "personal_care": "care", "other": "other", "leisure": "fun", "taxes": "tax", "bank_fees": "fees"}
	history := Evidence{
		Merchant: map[string]Counts{"MONDOU": {"toys": 1}, "TIED": {"a": 1, "b": 1}, "ETRANSFER TO BOB": {"rent": 9}, "MONEY TRANSFER SENT TO": {"care": 1}},
	}
	for name, c := range map[string]struct {
		q    Query
		ev   Evidence
		want string
	}{
		"one past choice is enough": {Query{MerchantKey: "MONDOU", Sign: "out", Primary: "FOOD_AND_DRINK", Confidence: "HIGH"}, history, "toys"},
		"built-in knowledge beats the bank's guess": {Query{MerchantKey: "MONDOU", Sign: "out", Primary: "FOOD_AND_DRINK",
			Detailed: "FOOD_AND_DRINK_RESTAURANT", Confidence: "HIGH"}, Evidence{}, "pets"},
		"a weak guess of the bank is taken":        {Query{MerchantKey: "X", Sign: "out", Primary: "PERSONAL_CARE", Confidence: "LOW"}, Evidence{}, "care"},
		"a guess without a level is a weak one":    {Query{MerchantKey: "X", Sign: "out", Primary: "PERSONAL_CARE"}, Evidence{}, "care"},
		"a refund goes where the purchases go":     {Query{MerchantKey: "MONDOU", Sign: "in", Primary: "GENERAL_MERCHANDISE", Confidence: "LOW"}, history, "toys"},
		"a refund of an unknown shop":              {Query{MerchantKey: "X", Sign: "in", Primary: "GENERAL_MERCHANDISE", Confidence: "LOW"}, Evidence{}, "shop"},
		"an inflow nobody describes stays":         {Query{MerchantKey: "IGA", Sign: "in"}, Evidence{}, ""},
		"money out is never income":                {Query{MerchantKey: "X", Sign: "out", Primary: "INCOME", Confidence: "HIGH"}, Evidence{}, ""},
		"tied choices fall back on the bank":       {Query{MerchantKey: "TIED", Sign: "out", Primary: "TRAVEL", Confidence: "HIGH"}, history, "trav"},
		"a possible transfer stays":                {Query{MerchantKey: "X", Sign: "out", Primary: "TRANSFER_OUT", Confidence: "HIGH"}, Evidence{}, ""},
		"a transfer always filed the same way":     {Query{MerchantKey: "ETRANSFER TO BOB", Sign: "out", Primary: "TRANSFER_OUT", Confidence: "LOW"}, history, "rent"},
		"a transfer filed once proves nothing":     {Query{MerchantKey: "MONEY TRANSFER SENT TO", Sign: "out", Primary: "TRANSFER_OUT", Confidence: "LOW"}, history, ""},
		"cash back tagged as a transfer is income": {Query{MerchantKey: "CREDIT REMISES", Sign: "in", Primary: "TRANSFER_IN", Confidence: "LOW"}, Evidence{}, "inc"},
		"nothing known":                            {Query{MerchantKey: "X", Sign: "out"}, Evidence{}, ""},
	} {
		got := ""
		if s := Automatic(c.q, c.ev, set); s != nil {
			got = s.CategoryID
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}
