// Package matching scores how well a Transaction could settle a Due item, for match suggestions. It is pure: no
// DB, no HTTP. The score is a ranking heuristic, never an amount: no money arithmetic happens here.
package matching

import (
	"math"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/schedule"
)

// Score weights. A perfect candidate scores MaxScore.
const (
	amountPoints   = 50
	datePoints     = 30
	accountPoints  = 10
	categoryPoints = 10
	// MaxScore is the score of a candidate with the exact amount and date, on the expected Account and category.
	MaxScore = amountPoints + datePoints + accountPoints + categoryPoints
)

// Expected is a Due item as matching sees it. Minor is the Recurring charge's expected amount in minor units
// (negative for spending); AccountID and CategoryID are "" when the charge has none.
type Expected struct {
	Minor      int64
	Date       schedule.Date
	GraceDays  int
	AccountID  string
	CategoryID string
}

// Candidate is a Transaction that might settle the Due item, in the same currency.
type Candidate struct {
	ID         string
	Minor      int64
	Date       schedule.Date
	AccountID  string
	CategoryID string
}

// Ranked is a Candidate with its score.
type Ranked struct {
	Candidate
	Score int
}

// Score is 0 (not a candidate) when c's amount has not the expected sign or is zero, or when its date is more
// than GraceDays away from the Due item's date (either side). Otherwise it is 1..MaxScore:
//   - amount: amountPoints, down linearly to 0 at a difference of 100% of the expected amount;
//   - date: datePoints on the day, down linearly across the grace window;
//   - accountPoints for the expected Account, categoryPoints for the expected category (only when set).
func Score(e Expected, c Candidate) int {
	if c.Minor == 0 || (c.Minor < 0) != (e.Minor < 0) {
		return 0
	}
	days := daysBetween(e.Date, c.Date)
	if days > e.GraceDays {
		return 0
	}
	score := max(1, datePoints*(e.GraceDays+1-days)/(e.GraceDays+1))
	// a ratio of two int64 as float: a heuristic weight, not money
	want, got := math.Abs(float64(e.Minor)), math.Abs(float64(c.Minor))
	if ratio := math.Abs(got-want) / want; ratio < 1 {
		score += int(math.Round(amountPoints * (1 - ratio)))
	}
	if e.AccountID != "" && c.AccountID == e.AccountID {
		score += accountPoints
	}
	if e.CategoryID != "" && c.CategoryID == e.CategoryID {
		score += categoryPoints
	}
	return min(score, MaxScore)
}

// Rank scores every candidate, drops those scoring 0 and sorts the rest best first; equal scores put the earlier
// date first, then the smaller id.
func Rank(e Expected, cs []Candidate) []Ranked {
	out := []Ranked{}
	for _, c := range cs {
		if s := Score(e, c); s > 0 {
			out = append(out, Ranked{Candidate: c, Score: s})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.Score != b.Score:
			return a.Score > b.Score
		case a.Date != b.Date:
			return a.Date.Before(b.Date)
		}
		return a.ID < b.ID
	})
	return out
}

func daysBetween(a, b schedule.Date) int {
	d := a.DaysUntil(b)
	if d < 0 {
		return -d
	}
	return d
}
