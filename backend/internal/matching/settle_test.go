package matching_test

import (
	"testing"

	"github.com/Rombond/budgestify/backend/internal/matching"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

func TestSettles(t *testing.T) {
	day := schedule.Date{Year: 2026, Month: 3, Day: 1}
	rent := matching.Expected{Minor: -100000, Date: day, GraceDays: 3, AccountID: "joint", CategoryID: "rent"}
	for name, c := range map[string]struct {
		c     matching.Candidate
		known bool
		want  bool
	}{
		"same amount, expected account":     {matching.Candidate{Minor: -100000, Date: day, AccountID: "joint"}, false, true},
		"same amount, expected category":    {matching.Candidate{Minor: -101000, Date: day, CategoryID: "rent"}, false, true},
		"same amount, nothing else":         {matching.Candidate{Minor: -100000, Date: day}, false, false},
		"another amount":                    {matching.Candidate{Minor: -110000, Date: day, AccountID: "joint"}, false, false},
		"another amount, named":             {matching.Candidate{Minor: -120000, Date: day}, true, true},
		"far from the amount, named":        {matching.Candidate{Minor: -140000, Date: day}, true, false},
		"named, after the grace period":     {matching.Candidate{Minor: -100000, Date: day.AddDays(4)}, true, false},
		"money in does not pay a money out": {matching.Candidate{Minor: 100000, Date: day, AccountID: "joint"}, true, false},
	} {
		if got := matching.Settles(rent, c.c, c.known); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestNames(t *testing.T) {
	for _, c := range []struct {
		charge, text string
		want         bool
	}{{"Hydro-Québec", "PAIEMENT HYDRO QUEBEC 4431", true}, {"Loyer", "Virement LOYER mars", true}, {"Gym", "GYM CLUB", false}, {"Netflix", "NETFLIXSHOP", false}} {
		if got := matching.Names(c.charge, c.text); got != c.want {
			t.Errorf("%s / %s: %v", c.charge, c.text, got)
		}
	}
}
