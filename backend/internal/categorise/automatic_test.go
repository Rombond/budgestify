package categorise

import "testing"

var (
	iga     = Guess{Label: "groceries", P: 0.92}
	petFood = Guess{Label: "pets", P: 0.7}
)

func TestAutomaticTakesTheMostSpecificEvidence(t *testing.T) {
	set := map[string]string{"groceries": "groc", "restaurants": "rest", "pets": "pets", "income": "inc", "travel": "trav",
		"shopping": "shop", "personal_care": "care", "other": "other", "leisure": "fun", "taxes": "tax", "bank_fees": "fees", "cash": "cash", "pets/vet": "vet"}
	history := Evidence{
		Merchant: map[string]Counts{"MONDOU": {"toys": 1}, "TIED": {"a": 1, "b": 1}, "ETRANSFER TO BOB": {"rent": 9}, "MONEY TRANSFER SENT TO": {"care": 1}},
	}
	for name, c := range map[string]struct {
		q    Query
		ev   Evidence
		want string
	}{
		"one past choice is enough": {Query{MerchantKey: "MONDOU", Sign: "out", Primary: "FOOD_AND_DRINK", Confidence: "HIGH"}, history, "toys"},
		"a sure reading beats the bank's guess": {Query{MerchantKey: "MONDOU", Guess: petFood, Sign: "out", Primary: "FOOD_AND_DRINK",
			Detailed: "FOOD_AND_DRINK_RESTAURANT", Confidence: "HIGH"}, Evidence{}, "pets"},
		"a weak guess of the bank is taken":        {Query{MerchantKey: "X", Sign: "out", Primary: "PERSONAL_CARE", Confidence: "LOW"}, Evidence{}, "care"},
		"a guess without a level is a weak one":    {Query{MerchantKey: "X", Sign: "out", Primary: "PERSONAL_CARE"}, Evidence{}, "care"},
		"a refund goes where the purchases go":     {Query{MerchantKey: "MONDOU", Sign: "in", Primary: "GENERAL_MERCHANDISE", Confidence: "LOW"}, history, "toys"},
		"a refund of an unknown shop":              {Query{MerchantKey: "X", Sign: "in", Primary: "GENERAL_MERCHANDISE", Confidence: "LOW"}, Evidence{}, "shop"},
		"an inflow nobody describes stays":         {Query{MerchantKey: "IGA", Guess: Guess{Label: "groceries", P: 0.7}, Sign: "in"}, Evidence{}, ""},
		"money out is never income":                {Query{MerchantKey: "X", Sign: "out", Primary: "INCOME", Confidence: "HIGH"}, Evidence{}, ""},
		"tied choices fall back on the bank":       {Query{MerchantKey: "TIED", Sign: "out", Primary: "TRAVEL", Confidence: "HIGH"}, history, "trav"},
		"a possible transfer stays":                {Query{MerchantKey: "X", Sign: "out", Primary: "TRANSFER_OUT", Confidence: "HIGH"}, Evidence{}, ""},
		"a transfer always filed the same way":     {Query{MerchantKey: "ETRANSFER TO BOB", Sign: "out", Primary: "TRANSFER_OUT", Confidence: "LOW"}, history, "rent"},
		"a transfer filed once proves nothing":     {Query{MerchantKey: "MONEY TRANSFER SENT TO", Sign: "out", Primary: "TRANSFER_OUT", Confidence: "LOW"}, history, ""},
		"an unsure reading does not":               {Query{Sign: "out", Primary: "TRAVEL", Confidence: "LOW", Guess: Guess{Label: "pets", P: 0.5}}, Evidence{}, "trav"},
		"an unsure reading is better than nothing": {Query{Sign: "out", Guess: Guess{Label: "pets", P: 0.5}}, Evidence{}, "pets"},
		"too unsure is nothing":                    {Query{Sign: "out", Guess: Guess{Label: "pets", P: 0.3}}, Evidence{}, ""},
		"a surely read refund":                     {Query{Sign: "in", Guess: Guess{Label: "pets", P: 0.9}}, Evidence{}, "pets"},
		"a reading never makes a transfer a cost":  {Query{Sign: "out", Primary: "TRANSFER_OUT", Guess: Guess{Label: "pets", P: 0.9}}, Evidence{}, ""},
		"a move read in the text is no category":   {Query{Sign: "out", Guess: Guess{Label: LabelTransfer, P: 0.9}}, Evidence{}, ""},
		"a cash machine tagged as a transfer":      {Query{Sign: "out", Primary: "TRANSFER_OUT", Guess: Guess{Label: "cash", P: 0.9}}, Evidence{}, "cash"},
		"a cash machine by the bank's own code":    {Query{Sign: "out", Primary: "TRANSFER_OUT", Detailed: "TRANSFER_OUT_WITHDRAWAL"}, Evidence{}, "cash"},
		"the subcategory when the set has it":      {Query{Sign: "out", Guess: Guess{Label: "pets", P: 0.9, Sub: "pets/vet", SubP: 0.8}}, Evidence{}, "vet"},
		"the bank's category, split by the reading": {Query{Sign: "out", Primary: "MEDICAL", Detailed: "MEDICAL_VETERINARY_SERVICES", Confidence: "LOW",
			Guess: Guess{Label: "pets", P: 0.5, Sub: "pets/vet", SubP: 0.6}}, Evidence{}, "vet"},
		"nothing known": {Query{MerchantKey: "X", Sign: "out"}, Evidence{}, ""},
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
