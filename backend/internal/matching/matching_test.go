package matching_test

import (
	"strings"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/matching"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

var rent = matching.Expected{Minor: -90000, Date: schedule.NewDate(2026, 11, 5), GraceDays: 3, AccountID: "joint", CategoryID: "housing"}

func cand(id string, minor int64, day int, account, category string) matching.Candidate {
	return matching.Candidate{ID: id, Minor: minor, Date: schedule.NewDate(2026, 11, day), AccountID: account, CategoryID: category}
}

func TestAPerfectCandidateScoresTheMaximum(t *testing.T) {
	if got := matching.Score(rent, cand("a", -90000, 5, "joint", "housing")); got != matching.MaxScore {
		t.Fatalf("Score = %d, want %d", got, matching.MaxScore)
	}
}

func TestCandidatesOutsideTheGraceWindowOrOfTheOtherSignScoreZero(t *testing.T) {
	for name, c := range map[string]matching.Candidate{
		"four days late":  cand("a", -90000, 9, "joint", "housing"),
		"four days early": cand("a", -90000, 1, "joint", "housing"),
		"income":          cand("a", 90000, 5, "joint", "housing"),
		"zero":            cand("a", 0, 5, "joint", "housing"),
	} {
		if got := matching.Score(rent, c); got != 0 {
			t.Errorf("%s: Score = %d, want 0", name, got)
		}
	}
	if got := matching.Score(rent, cand("a", -90000, 8, "", "")); got <= 0 {
		t.Errorf("last day of grace: Score = %d, want > 0", got)
	}
	if got := matching.Score(rent, cand("a", -90000, 2, "", "")); got <= 0 {
		t.Errorf("first day of the window: Score = %d, want > 0", got)
	}
}

func TestCloserAmountsDatesAndSameAccountOrCategoryScoreHigher(t *testing.T) {
	pairs := []struct{ better, worse matching.Candidate }{
		{cand("a", -90000, 6, "", ""), cand("b", -95000, 6, "", "")},
		{cand("a", -92000, 6, "", ""), cand("b", -84000, 6, "", "")}, // closer in amount wins on either side
		{cand("a", -95000, 6, "", ""), cand("b", -180000, 6, "", "")},
		{cand("a", -90000, 4, "", ""), cand("b", -90000, 7, "", "")},
		{cand("a", -90000, 6, "joint", ""), cand("b", -90000, 6, "other", "")},
		{cand("a", -90000, 6, "", "housing"), cand("b", -90000, 6, "", "food")},
	}
	for i, p := range pairs {
		b, w := matching.Score(rent, p.better), matching.Score(rent, p.worse)
		if b <= w {
			t.Errorf("pair %d: better %d <= worse %d", i, b, w)
		}
	}
}

func TestAnExpectationWithoutAccountOrCategoryIgnoresThem(t *testing.T) {
	e := rent
	e.AccountID, e.CategoryID = "", ""
	if a, b := matching.Score(e, cand("a", -90000, 5, "joint", "housing")), matching.Score(e, cand("b", -90000, 5, "", "")); a != b {
		t.Fatalf("scores differ: %d vs %d", a, b)
	}
}

func TestRankDropsZeroScoresAndSortsBestFirst(t *testing.T) {
	got := matching.Rank(rent, []matching.Candidate{
		cand("far", -90000, 8, "", ""),
		cand("income", 90000, 5, "", ""),
		cand("exact", -90000, 5, "joint", "housing"),
		cand("near", -90000, 6, "", ""),
	})
	ids := []string{}
	for _, r := range got {
		ids = append(ids, r.ID)
	}
	if got, want := strings.Join(ids, " "), "exact near far"; got != want {
		t.Fatalf("Rank = %s, want %s", got, want)
	}
}

func TestEqualScoresRankTheEarlierDateThenTheSmallerIDFirst(t *testing.T) {
	got := matching.Rank(rent, []matching.Candidate{cand("b", -90000, 6, "", ""), cand("c", -90000, 4, "", ""), cand("a", -90000, 6, "", "")})
	if ids := got[0].ID + got[1].ID + got[2].ID; ids != "cab" {
		t.Fatalf("Rank order = %s, want cab", ids)
	}
}
