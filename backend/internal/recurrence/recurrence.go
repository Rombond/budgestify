// Package recurrence detects Recurring charge suggestions in past Transactions (ADR 0016, plan 3.7). Pure: the
// ledger hands it the lines the actor may learn from and creates nothing from the result.
//
// Lines are grouped by Group (an opaque discriminator of the ledger: the category set and ownership), Merchant
// key, sign, Account and currency. A group is a suggestion when it has at least 3 distinct dates (2 for a yearly
// period) and at least 75% of the gaps between consecutive dates fit one period: weekly 6-8 days, every two
// weeks 12-16, monthly 27-35 with the day of month within 3 of the usual one (month ends wrap), quarterly 86-95,
// yearly 360-370, and at least 75% of the amounts within 20% of the median (a weekly grocery run is not a
// subscription). A series whose last line is more than two periods old has ended and is dropped.
package recurrence

import (
	"sort"
	"time"

	"github.com/Rombond/budgestify/backend/internal/schedule"
)

// Thresholds.
const (
	MinOccurrences       = 3
	MinYearlyOccurrences = 2
	// FitPercent is the share of gaps that must fit a period.
	FitPercent = 75
	// MinGrace and MaxGrace bound the suggested grace period (days); a period also caps it below its half, so the
	// grace windows of two Due items never meet.
	MinGrace = 3
	MaxGrace = 7
	// AmountTolerancePercent: an amount within this share of the median counts as stable; StablePercent of the
	// lines must be.
	AmountTolerancePercent = 20
)

// Line is a past Transaction as detection sees it. Date is a civil date (YYYY-MM-DD), Minor signed.
type Line struct {
	ID, Group, MerchantKey, Date string
	Minor                        int64
	Currency, AccountID          string
	CategoryID                   string
}

// Suggestion is a Recurring charge worth proposing. Minor is signed: the fixed amount when every line had the
// same one (Fixed), else the integer median. Rule is anchored on the first line so past lines can be matched to
// its Due items; GraceDays is the worst distance of a line to its Due item, kept between MinGrace and MaxGrace.
type Suggestion struct {
	Group, MerchantKey, Sign, AccountID, Currency string
	Rule                                          schedule.Rule
	Minor                                         int64
	Fixed                                         bool
	CategoryID                                    string
	GraceDays                                     int
	Occurrences                                   int
	First, Last                                   schedule.Date
	// Next is the first Due item of Rule after Last: where a charge starts that does not match past lines.
	Next    schedule.Date
	LineIDs []string
}

type period struct {
	every          int
	unit           schedule.Unit
	minGap, maxGap int
	nominal        int // days, to tell when a series has ended
	dayCheck       bool
	min            int
}

var periods = []period{
	{1, schedule.Weeks, 6, 8, 7, false, MinOccurrences},
	{2, schedule.Weeks, 12, 16, 14, false, MinOccurrences},
	{1, schedule.Months, 27, 35, 31, true, MinOccurrences},
	{3, schedule.Months, 86, 95, 92, false, MinOccurrences},
	{1, schedule.Years, 360, 370, 366, false, MinYearlyOccurrences},
}

type groupKey struct{ group, key, sign, account, currency string }

// Detect returns the suggestions among lines as of today, sorted by Merchant key, group, sign and Account.
func Detect(lines []Line, today schedule.Date) []Suggestion {
	groups := map[groupKey][]Line{}
	for _, l := range lines {
		if l.MerchantKey == "" || l.Minor == 0 {
			continue
		}
		if _, ok := schedule.ParseDate(l.Date); !ok {
			continue
		}
		k := groupKey{l.Group, l.MerchantKey, signOf(l.Minor), l.AccountID, l.Currency}
		groups[k] = append(groups[k], l)
	}
	var out []Suggestion
	for k, ls := range groups {
		if s, ok := detect(k, ls, today); ok {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.MerchantKey != b.MerchantKey:
			return a.MerchantKey < b.MerchantKey
		case a.Group != b.Group:
			return a.Group < b.Group
		case a.Sign != b.Sign:
			return a.Sign < b.Sign
		}
		return a.AccountID < b.AccountID
	})
	return out
}

func signOf(minor int64) string {
	if minor < 0 {
		return "out"
	}
	return "in"
}

func detect(k groupKey, ls []Line, today schedule.Date) (Suggestion, bool) {
	sort.SliceStable(ls, func(i, j int) bool {
		if ls[i].Date != ls[j].Date {
			return ls[i].Date < ls[j].Date
		}
		return ls[i].ID < ls[j].ID
	})
	var dates []schedule.Date
	for _, l := range ls {
		d, _ := schedule.ParseDate(l.Date)
		if len(dates) == 0 || dates[len(dates)-1] != d { // two lines on one day are one occurrence
			dates = append(dates, d)
		}
	}
	for _, p := range periods {
		if len(dates) < p.min || !fits(dates, p) {
			continue
		}
		last := dates[len(dates)-1]
		if last.DaysUntil(today) > 2*p.nominal {
			return Suggestion{}, false // ended
		}
		s := Suggestion{Group: k.group, MerchantKey: k.key, Sign: k.sign, AccountID: k.account, Currency: k.currency}
		s.Minor, s.Fixed = amount(ls)
		if !stable(ls, s.Minor) {
			return Suggestion{}, false
		}
		// anchored on the first line (so past lines fit its Due items), on the usual day of the month for monthly
		// and quarterly periods
		anchor := dates[0]
		if p.unit == schedule.Months {
			anchor = onDay(anchor, medianDay(dates))
		}
		rule := schedule.Rule{Every: p.every, Unit: p.unit, Anchor: anchor}
		s.Rule, s.Occurrences, s.First, s.Last = rule, len(dates), dates[0], last
		s.GraceDays = grace(rule, dates, p)
		if next, err := schedule.Occurrences(rule, last.AddDays(1), last.AddDays(400)); err == nil && len(next) > 0 {
			s.Next = next[0]
		}
		s.CategoryID = commonCategory(ls)
		for _, l := range ls {
			s.LineIDs = append(s.LineIDs, l.ID)
		}
		return s, true
	}
	return Suggestion{}, false
}

// fits: at least FitPercent of the gaps are in the period's range (and, for monthly, the days of month agree).
func fits(dates []schedule.Date, p period) bool {
	gaps, ok := len(dates)-1, 0
	for i := 1; i < len(dates); i++ {
		if g := dates[i-1].DaysUntil(dates[i]); g >= p.minGap && g <= p.maxGap {
			ok++
		}
	}
	if ok*100 < FitPercent*gaps {
		return false
	}
	if !p.dayCheck {
		return true
	}
	median := medianDay(dates)
	days := make([]int, len(dates))
	for i, d := range dates {
		days[i] = d.Day
	}
	near := 0
	for _, d := range days {
		diff := d - median
		if diff < 0 {
			diff = -diff
		}
		if diff > 31-diff { // days wrap at the end of the month
			diff = 31 - diff
		}
		if diff <= 3 {
			near++
		}
	}
	return near*100 >= FitPercent*len(days)
}

// medianDay is the usual day of month of dates (the lower median).
func medianDay(dates []schedule.Date) int {
	days := make([]int, len(dates))
	for i, d := range dates {
		days[i] = d.Day
	}
	sort.Ints(days)
	return days[(len(days)-1)/2]
}

// onDay is d moved to the given day of its month, clamped to the month's length.
func onDay(d schedule.Date, day int) schedule.Date {
	last := time.Date(d.Year, d.Month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return schedule.NewDate(d.Year, int(d.Month), min(day, last))
}

// stable: at least FitPercent of the lines have an amount within AmountTolerancePercent of the median.
func stable(ls []Line, median int64) bool {
	limit := abs(median) * AmountTolerancePercent / 100
	ok := 0
	for _, l := range ls {
		if abs(l.Minor-median) <= limit {
			ok++
		}
	}
	return ok*100 >= FitPercent*len(ls)
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// grace is the largest distance of a line date to the nearest Due item of rule, within [MinGrace, cap], where
// cap is MaxGrace and less than half the period (3 for weekly).
func grace(rule schedule.Rule, dates []schedule.Date, p period) int {
	worst := 0
	for _, d := range dates {
		occ, err := schedule.Occurrences(rule, d.AddDays(-MaxGrace-1), d.AddDays(MaxGrace+1))
		if err != nil {
			continue
		}
		best := MaxGrace + 1
		for _, o := range occ {
			dist := o.DaysUntil(d)
			if dist < 0 {
				dist = -dist
			}
			best = min(best, dist)
		}
		worst = max(worst, best)
	}
	return min(max(worst, MinGrace), min(MaxGrace, (p.nominal-1)/2))
}

// amount is the common amount when all lines have it, else the integer median (the mean of the two middle ones
// for an even count (a + (b-a)/2: no overflow), truncated toward zero).
func amount(ls []Line) (int64, bool) {
	ms := make([]int64, len(ls))
	same := true
	for i, l := range ls {
		ms[i] = l.Minor
		same = same && l.Minor == ls[0].Minor
	}
	if same {
		return ls[0].Minor, true
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i] < ms[j] })
	n := len(ms)
	if n%2 == 1 {
		return ms[n/2], false
	}
	return ms[n/2-1] + (ms[n/2]-ms[n/2-1])/2, false
}

// commonCategory is the category most lines have (ties: the lowest id), "" when none has one.
func commonCategory(ls []Line) string {
	counts := map[string]int{}
	for _, l := range ls {
		if l.CategoryID != "" {
			counts[l.CategoryID]++
		}
	}
	best, n := "", 0
	for id, c := range counts {
		if c > n || (c == n && id < best) {
			best, n = id, c
		}
	}
	return best
}
