package categorise

import (
	"embed"
	"encoding/json"
	"strings"

	"github.com/Rombond/budgestify/backend/internal/merchant"
)

// plaidDetailed maps Plaid's personal_finance_category.detailed to a seeded category key.
var plaidDetailed = map[string]string{
	"FOOD_AND_DRINK_GROCERIES":                       "groceries",
	"FOOD_AND_DRINK_RESTAURANT":                      "restaurants",
	"FOOD_AND_DRINK_FAST_FOOD":                       "restaurants",
	"FOOD_AND_DRINK_COFFEE":                          "restaurants",
	"TRANSPORTATION_GAS":                             "fuel",
	"TRANSPORTATION_PUBLIC_TRANSIT":                  "public_transport",
	"TRANSPORTATION_TAXIS_AND_RIDE_SHARES":           "transport",
	"TRANSPORTATION_PARKING":                         "transport",
	"TRANSPORTATION_TOLLS":                           "transport",
	"RENT_AND_UTILITIES_RENT":                        "rent",
	"RENT_AND_UTILITIES_GAS_AND_ELECTRICITY":         "utilities",
	"RENT_AND_UTILITIES_WATER":                       "utilities",
	"RENT_AND_UTILITIES_SEWAGE_AND_WASTE_MANAGEMENT": "utilities",
	"RENT_AND_UTILITIES_INTERNET_AND_CABLE":          "internet_phone",
	"RENT_AND_UTILITIES_TELEPHONE":                   "internet_phone",
	"GENERAL_SERVICES_INSURANCE":                     "insurance",
	"ENTERTAINMENT_TV_AND_MOVIES":                    "subscriptions",
	"MEDICAL_VETERINARY_SERVICES":                    "pets",
	"GENERAL_MERCHANDISE_PET_SUPPLIES":               "pets",
	"GENERAL_MERCHANDISE_GIFTS_AND_NOVELTIES":        "gifts",
	"GOVERNMENT_AND_NON_PROFIT_DONATIONS":            "gifts",
	"GENERAL_SERVICES_AUTOMOTIVE":                    "transport",
	"LOAN_PAYMENTS_CAR_PAYMENT":                      "transport",
	"LOAN_PAYMENTS_MORTGAGE_PAYMENT":                 "housing",
	"ENTERTAINMENT_MUSIC_AND_AUDIO":                  "subscriptions",
	"TRAVEL_FLIGHTS":                                 "travel",
	"TRAVEL_LODGING":                                 "travel",
	"TRAVEL_RENTAL_CARS_AND_RIDES":                   "travel",
	"INCOME_WAGES":                                   "salary", // taxonomy v1
	"INCOME_SALARY":                                  "salary", // taxonomy v2
}

// plaidPrimary maps the primary category, used when the detailed one is not mapped (a weaker hint).
var plaidPrimary = map[string]string{
	"FOOD_AND_DRINK":      "restaurants",
	"TRANSPORTATION":      "transport",
	"RENT_AND_UTILITIES":  "utilities",
	"MEDICAL":             "health",
	"GENERAL_MERCHANDISE": "shopping",
	"ENTERTAINMENT":       "leisure",
	"TRAVEL":              "travel",
	"INCOME":              "income",
	"HOME_IMPROVEMENT":    "home",
	"PERSONAL_CARE":       "personal_care",
	"BANK_FEES":           "bank_fees",
	"LOAN_PAYMENTS":       "other",
	"GENERAL_SERVICES":    "other",

	"GOVERNMENT_AND_NON_PROFIT": "taxes",
}

// confidence of Plaid's confidence_level, in points.
var plaidConfidence = map[string]int{"VERY_HIGH": 80, "HIGH": 70, "MEDIUM": 50, "LOW": 30}

// PlaidSeed is the seeded category key Plaid's category maps to, with its confidence: the level's points, less 10
// when only the primary category mapped. ok is false when nothing maps (or the level is unknown).
func PlaidSeed(primary, detailed, level string) (seed string, confidence int, ok bool) {
	pts, known := plaidConfidence[level]
	if !known {
		return "", 0, false
	}
	if s, found := plaidDetailed[detailed]; found {
		return s, pts, true
	}
	if s, found := plaidPrimary[primary]; found {
		return s, pts - 10, true
	}
	return "", 0, false
}

// IsTransfer reports whether the Connector tags the line as a possible move between the User's own Accounts.
func IsTransfer(q Query) bool {
	// v1 and v2 name transfers TRANSFER_IN / TRANSFER_OUT (primary) and TRANSFER_IN_* / TRANSFER_OUT_* (detailed:
	// account transfer, wire, deposit...): any of them is a possible move between the User's own Accounts
	return strings.HasPrefix(q.Primary, "TRANSFER_") || strings.HasPrefix(q.Detailed, "TRANSFER_IN_") ||
		strings.HasPrefix(q.Detailed, "TRANSFER_OUT_") || q.Detailed == "LOAN_PAYMENTS_CREDIT_CARD_PAYMENT"
}

//go:embed merchants.json
var merchantsFS embed.FS

// known: normalised merchant key → seeded category key.
var known = func() map[string]string {
	raw, err := merchantsFS.ReadFile("merchants.json")
	if err != nil {
		panic(err)
	}
	var by map[string][]string
	if err := json.Unmarshal(raw, &by); err != nil {
		panic(err)
	}
	out := map[string]string{}
	for seed, names := range by {
		for _, n := range names {
			out[merchant.Key(n)] = seed
		}
	}
	return out
}()

// KnownMerchant is the seeded category key of a built-in Canadian merchant: the key equals the entry or starts
// with it as whole words ("IGA EXTRA MARCHE" is IGA). The longest entry wins.
func KnownMerchant(key string) (seed string, ok bool) {
	for k := key; k != ""; {
		if s, found := known[k]; found {
			return s, true
		}
		i := strings.LastIndexByte(k, ' ')
		if i < 0 {
			break
		}
		k = k[:i]
	}
	return "", false
}
