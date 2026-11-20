package recurrence_test

import (
	"fmt"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/recurrence"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

var today = schedule.NewDate(2026, 11, 20)

func line(id, key, date string, minor int64) recurrence.Line {
	return recurrence.Line{ID: id, MerchantKey: key, Date: date, Minor: minor, Currency: "CAD", AccountID: "a1"}
}

// series makes n lines of key, each step days after the previous one starting at start.
func series(key, start string, n, step int, minor int64) []recurrence.Line {
	d, _ := schedule.ParseDate(start)
	var out []recurrence.Line
	for i := 0; i < n; i++ {
		out = append(out, line(fmt.Sprintf("%s-%d", key, i), key, d.AddDays(i*step).String(), minor))
	}
	return out
}

func only(t *testing.T, got []recurrence.Suggestion) recurrence.Suggestion {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("got %d suggestions: %+v", len(got), got)
	}
	return got[0]
}

func TestDetectFindsEachPeriod(t *testing.T) {
	for name, c := range map[string]struct {
		lines []recurrence.Line
		unit  schedule.Unit
		every int
	}{
		"weekly":   {series("GYM", "2026-09-26", 8, 7, -1500), schedule.Weeks, 1},
		"biweekly": {series("PAY", "2026-08-01", 7, 14, 200000), schedule.Weeks, 2},
		"quarterly": {[]recurrence.Line{line("1", "WATER", "2026-02-10", -9000), line("2", "WATER", "2026-05-10", -9000),
			line("3", "WATER", "2026-08-10", -9000)}, schedule.Months, 3},
		"yearly (two occurrences)": {[]recurrence.Line{line("1", "ANTIVIRUS", "2025-11-03", -6000), line("2", "ANTIVIRUS", "2026-11-03", -6000)}, schedule.Years, 1},
	} {
		s := only(t, recurrence.Detect(c.lines, today))
		if s.Rule.Unit != c.unit || s.Rule.Every != c.every {
			t.Errorf("%s: rule = %+v", name, s.Rule)
		}
	}
}

func TestDetectMonthlyFixedAmountAnchoredOnTheFirstLineWithAGraceFromTheDeviation(t *testing.T) {
	lines := []recurrence.Line{
		line("1", "NETFLIX", "2026-06-05", -1699), line("2", "NETFLIX", "2026-07-05", -1699), line("3", "NETFLIX", "2026-08-06", -1699),
		line("4", "NETFLIX", "2026-09-05", -1699), line("5", "NETFLIX", "2026-10-07", -1699), line("6", "NETFLIX", "2026-11-05", -1699),
	}
	lines[2].CategoryID, lines[3].CategoryID, lines[4].CategoryID = "subs", "subs", "other"
	s := only(t, recurrence.Detect(lines, today))
	if s.Rule.Unit != schedule.Months || s.Rule.Every != 1 || s.Rule.Anchor != schedule.NewDate(2026, 6, 5) {
		t.Fatalf("rule = %+v", s.Rule)
	}
	if !s.Fixed || s.Minor != -1699 || s.CategoryID != "subs" || s.Occurrences != 6 || s.Last != schedule.NewDate(2026, 11, 5) {
		t.Fatalf("suggestion = %+v", s)
	}
	if s.GraceDays != 3 { // the worst line is 2 days off its date: clamped up to 3
		t.Fatalf("grace = %d", s.GraceDays)
	}
	if len(s.LineIDs) != 6 {
		t.Fatalf("lines = %v", s.LineIDs)
	}
}

func TestDetectVaryingAmountsGiveTheIntegerMedianAndNotFixed(t *testing.T) {
	var lines []recurrence.Line
	for i, m := range []int64{-8000, -9500, -7000, -12000} {
		lines = append(lines, line(fmt.Sprint(i), "HYDRO QUEBEC", fmt.Sprintf("2026-%02d-15", 8+i), m))
	}
	s := only(t, recurrence.Detect(lines, today))
	if s.Fixed || s.Minor != -8750 { // median of -12000 -9500 -8000 -7000 = (-9500 + -8000) / 2
		t.Fatalf("suggestion = %+v", s)
	}
}

func TestDetectDropsWhatDoesNotRepeatRegularlyOrHasEnded(t *testing.T) {
	var all []recurrence.Line
	// two monthly lines only
	all = append(all, series("TWICE", "2026-09-01", 2, 30, -500)...)
	// irregular
	for i, d := range []string{"2026-01-03", "2026-02-20", "2026-03-02", "2026-06-15", "2026-09-30"} {
		all = append(all, line(fmt.Sprint("irr", i), "SHOP", d, -500))
	}
	// ended: monthly until April
	all = append(all, series("OLDSUB", "2025-11-01", 6, 30, -500)...)
	// no key
	all = append(all, series("", "2026-06-01", 5, 30, -500)...)
	if got := recurrence.Detect(all, today); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestDetectToleratesAMissedMonthAndSeparatesSignsAndAccounts(t *testing.T) {
	// 4 of 5 intervals fit (a skipped month gives 60 days): 80% >= 75%
	lines := []recurrence.Line{line("1", "RENT", "2026-04-01", -100000), line("2", "RENT", "2026-05-01", -100000),
		line("3", "RENT", "2026-06-01", -100000), line("4", "RENT", "2026-07-31", -100000), line("5", "RENT", "2026-08-31", -100000),
		line("6", "RENT", "2026-10-01", -100000), line("7", "RENT", "2026-10-31", -100000)}
	_ = only(t, recurrence.Detect(lines, today))

	// the same Merchant paid in and out, or from two Accounts, is never mixed: each side has only 2 lines here
	mixed := series("ACME", "2026-08-01", 2, 30, -500)
	mixed = append(mixed, series("ACME", "2026-08-05", 2, 30, 500)...)
	other := series("ACME", "2026-08-09", 2, 30, -500)
	for i := range other {
		other[i].AccountID = "a2"
	}
	mixed = append(mixed, other...)
	if got := recurrence.Detect(mixed, today); len(got) != 0 {
		t.Fatalf("mixed groups detected: %+v", got)
	}
}

func TestDetectIsDeterministicAndSortedByMerchant(t *testing.T) {
	lines := append(series("ZED", "2026-08-01", 4, 30, -500), series("ALPHA", "2026-08-02", 4, 30, -700)...)
	got := recurrence.Detect(lines, today)
	if len(got) != 2 || got[0].MerchantKey != "ALPHA" || got[1].MerchantKey != "ZED" {
		t.Fatalf("got %+v", got)
	}
}

func TestDetectIgnoresWeeklyGroceriesWhoseAmountsVary(t *testing.T) {
	var lines []recurrence.Line
	// a steady weekly rhythm, but nothing like a fixed amount
	for i, m := range []int64{-3000, -8700, -4500, -12000, -6100, -2500, -9900, -5200} {
		d, _ := schedule.ParseDate("2026-09-26")
		lines = append(lines, line(fmt.Sprint(i), "IGA", d.AddDays(i*7).String(), m))
	}
	if got := recurrence.Detect(lines, today); len(got) != 0 {
		t.Fatalf("groceries suggested: %+v", got)
	}
}

func TestDetectWeeklyGraceStaysUnderHalfAPeriodAndMonthlyAnchorsOnTheUsualDay(t *testing.T) {
	// weekly lines drifting by a day or two: grace never above 3
	lines := []recurrence.Line{line("1", "GYM", "2026-10-01", -1500), line("2", "GYM", "2026-10-09", -1500), line("3", "GYM", "2026-10-15", -1500),
		line("4", "GYM", "2026-10-23", -1500), line("5", "GYM", "2026-10-29", -1500), line("6", "GYM", "2026-11-06", -1500), line("7", "GYM", "2026-11-12", -1500)}
	if s := only(t, recurrence.Detect(lines, today)); s.GraceDays > 3 {
		t.Fatalf("weekly grace = %d", s.GraceDays)
	}
	// monthly on the 3rd, 4th, 4th, 4th: the Rule is anchored on the 4th of the first month, Next follows the last line
	m := []recurrence.Line{line("1", "RENT", "2026-07-03", -5000), line("2", "RENT", "2026-08-04", -5000),
		line("3", "RENT", "2026-09-04", -5000), line("4", "RENT", "2026-10-04", -5000)}
	s := only(t, recurrence.Detect(m, today))
	if s.Rule.Anchor != schedule.NewDate(2026, 7, 4) || s.Next != schedule.NewDate(2026, 11, 4) {
		t.Fatalf("anchor %v, next %v", s.Rule.Anchor, s.Next)
	}
}

func TestDetectQuarterlyAllowsAWiderGapThanBefore(t *testing.T) {
	q := []recurrence.Line{line("1", "WATER", "2026-02-10", -9000), line("2", "WATER", "2026-05-15", -9000), line("3", "WATER", "2026-08-10", -9000)}
	if s := only(t, recurrence.Detect(q, today)); s.Rule.Every != 3 || s.Rule.Unit != schedule.Months {
		t.Fatalf("rule = %+v", s.Rule)
	}
}
