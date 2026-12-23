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
		c    matching.Candidate
		like matching.Likeness
		want bool
	}{
		"same amount, expected account":     {matching.Candidate{Minor: -100000, Date: day, AccountID: "joint"}, matching.Unlike, true},
		"same amount, expected category":    {matching.Candidate{Minor: -101000, Date: day, CategoryID: "rent"}, matching.Unlike, true},
		"same amount, nothing else":         {matching.Candidate{Minor: -100000, Date: day}, matching.Unlike, false},
		"another amount":                    {matching.Candidate{Minor: -110000, Date: day, AccountID: "joint"}, matching.Unlike, false},
		"another amount, named":             {matching.Candidate{Minor: -120000, Date: day}, matching.Known, true},
		"far from the amount, named":        {matching.Candidate{Minor: -140000, Date: day}, matching.Known, false},
		"same amount, one word":             {matching.Candidate{Minor: -100000, Date: day}, matching.Alike, true},
		"another amount, one word":          {matching.Candidate{Minor: -110000, Date: day}, matching.Alike, false},
		"named, after the grace period":     {matching.Candidate{Minor: -100000, Date: day.AddDays(4)}, matching.Known, false},
		"money in does not pay a money out": {matching.Candidate{Minor: 100000, Date: day, AccountID: "joint"}, matching.Known, false},
	} {
		if got := matching.Settles(rent, c.c, c.like); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestNames(t *testing.T) {
	for _, c := range []struct {
		charge, text string
		want         matching.Likeness
	}{{"Hydro-Québec", "PAIEMENT HYDRO QUEBEC 4431", matching.Known}, {"Loyer", "Virement LOYER mars", matching.Known},
		{"Amazon Prime", "AMAZON MARKETPLACE", matching.Alike}, {"Gym", "GYM CLUB", matching.Unlike}, {"Netflix", "NETFLIXSHOP", matching.Unlike}} {
		if got := matching.Names(c.charge, c.text); got != c.want {
			t.Errorf("%s / %s: %v", c.charge, c.text, got)
		}
	}
}
