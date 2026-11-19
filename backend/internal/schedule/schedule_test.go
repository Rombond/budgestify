package schedule_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/schedule"
)

func d(y, m, day int) schedule.Date { return schedule.NewDate(y, m, day) }

func occ(t *testing.T, r schedule.Rule, from, to schedule.Date, opts ...schedule.Option) []schedule.Date {
	t.Helper()
	got, err := schedule.Occurrences(r, from, to, opts...)
	if err != nil {
		t.Fatalf("Occurrences: %v", err)
	}
	return got
}

func assertDates(t *testing.T, got []schedule.Date, want ...schedule.Date) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestMonthlyFixedDayClampsToMonthLength(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2027, 1, 31)}
	assertDates(t, occ(t, r, d(2027, 1, 1), d(2027, 4, 30)),
		d(2027, 1, 31), d(2027, 2, 28), d(2027, 3, 31), d(2027, 4, 30))
	assertDates(t, occ(t, r, d(2028, 2, 1), d(2028, 3, 31)),
		d(2028, 2, 29), d(2028, 3, 31))
}

func TestLastBusinessDayOfMonth(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 8, 1), DayMode: schedule.LastBusinessDay}
	// Aug 2026 ends on Mon 31; Oct 2026 ends on Sat 31 -> Fri 30.
	assertDates(t, occ(t, r, d(2026, 8, 1), d(2026, 10, 31)),
		d(2026, 8, 31), d(2026, 9, 30), d(2026, 10, 30))
}

func TestLastBusinessDaySkipsHolidaysFromCalendar(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 8, 1), DayMode: schedule.LastBusinessDay}
	cal := schedule.WithCalendar(func(x schedule.Date) bool { return x == d(2026, 8, 31) })
	assertDates(t, occ(t, r, d(2026, 8, 1), d(2026, 8, 31), cal), d(2026, 8, 28))
}

func TestLastBusinessDayNeverLeavesTheMonth(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 8, 1), DayMode: schedule.LastBusinessDay}
	cal := schedule.WithCalendar(func(schedule.Date) bool { return true })
	// Every day is a holiday: fall back to the last weekday, Mon 31 Aug.
	assertDates(t, occ(t, r, d(2026, 8, 1), d(2026, 8, 31), cal), d(2026, 8, 31))
}

func TestOccurrenceBeforeAnchorIsDropped(t *testing.T) {
	// Oct 2026's last business day is Fri 30, before the anchor Sat 31.
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 10, 31), DayMode: schedule.LastBusinessDay}
	assertDates(t, occ(t, r, d(2026, 10, 1), d(2026, 11, 30)), d(2026, 11, 30))
}

func TestLastDayOfMonth(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2028, 1, 15), DayMode: schedule.LastDay}
	assertDates(t, occ(t, r, d(2028, 1, 1), d(2028, 3, 31)),
		d(2028, 1, 31), d(2028, 2, 29), d(2028, 3, 31))
}

func TestEveryTwoYears(t *testing.T) {
	r := schedule.Rule{Every: 2, Unit: schedule.Years, Anchor: d(2026, 3, 15)}
	assertDates(t, occ(t, r, d(2026, 1, 1), d(2032, 12, 31)),
		d(2026, 3, 15), d(2028, 3, 15), d(2030, 3, 15), d(2032, 3, 15))
}

func TestYearlyFixedDayFeb29Clamps(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Years, Anchor: d(2028, 2, 29)}
	assertDates(t, occ(t, r, d(2028, 1, 1), d(2032, 12, 31)),
		d(2028, 2, 29), d(2029, 2, 28), d(2030, 2, 28), d(2031, 2, 28), d(2032, 2, 29))
}

func TestWeeklyAcrossYearBoundary(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Weeks, Anchor: d(2026, 1, 2)}
	assertDates(t, occ(t, r, d(2026, 12, 20), d(2027, 1, 10)),
		d(2026, 12, 25), d(2027, 1, 1), d(2027, 1, 8))
}

func TestEveryTenDays(t *testing.T) {
	r := schedule.Rule{Every: 10, Unit: schedule.Days, Anchor: d(2026, 2, 20)}
	assertDates(t, occ(t, r, d(2026, 2, 25), d(2026, 3, 20)),
		d(2026, 3, 2), d(2026, 3, 12))
}

func TestEndDateCutsSeries(t *testing.T) {
	end := d(2026, 3, 15)
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 1, 15), End: &end}
	assertDates(t, occ(t, r, d(2026, 1, 1), d(2026, 12, 31)),
		d(2026, 1, 15), d(2026, 2, 15), d(2026, 3, 15))
}

func TestCountCutsSeriesEvenWhenRangeStartsLater(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Weeks, Anchor: d(2026, 1, 1), Count: 3}
	assertDates(t, occ(t, r, d(2026, 1, 10), d(2026, 12, 31)), d(2026, 1, 15))
}

func TestFarPastStartSkipsStraightToTheWindow(t *testing.T) {
	monthly := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(1900, 1, 31)}
	assertDates(t, occ(t, monthly, d(2199, 2, 1), d(2199, 3, 31)), d(2199, 2, 28), d(2199, 3, 31))
	yearly := schedule.Rule{Every: 3, Unit: schedule.Years, Anchor: d(1900, 2, 28), DayMode: schedule.LastDay}
	assertDates(t, occ(t, yearly, d(2196, 1, 1), d(2200, 12, 31)), d(2197, 2, 28), d(2200, 2, 28))
	every5 := schedule.Rule{Every: 5, Unit: schedule.Months, Anchor: d(1900, 3, 15), Count: 3}
	assertDates(t, occ(t, every5, d(1900, 8, 1), d(2100, 1, 1)), d(1900, 8, 15), d(1901, 1, 15))
}

func TestValidateBoundsDatesTo1900Through2200(t *testing.T) {
	end := d(2201, 1, 1)
	for name, r := range map[string]schedule.Rule{
		"anchor": {Every: 1, Unit: schedule.Days, Anchor: d(1899, 12, 31)},
		"end":    {Every: 1, Unit: schedule.Days, Anchor: d(2000, 1, 1), End: &end},
	} {
		if schedule.Validate(r) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	last := d(2200, 12, 31)
	if err := schedule.Validate(schedule.Rule{Every: 1, Unit: schedule.Days, Anchor: d(1900, 1, 1), End: &last}); err != nil {
		t.Errorf("bounds rejected: %v", err)
	}
}

func TestRangeBeforeAnchorIsEmpty(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Days, Anchor: d(2026, 5, 1)}
	assertDates(t, occ(t, r, d(2026, 4, 1), d(2026, 4, 30)))
}

func TestPerMonth(t *testing.T) {
	cases := []struct {
		name     string
		r        schedule.Rule
		num, den int64
	}{
		{"monthly", schedule.Rule{Every: 1, Unit: schedule.Months}, 1, 1},
		{"every 3 months", schedule.Rule{Every: 3, Unit: schedule.Months}, 1, 3},
		{"yearly", schedule.Rule{Every: 1, Unit: schedule.Years}, 1, 12},
		{"every 2 years", schedule.Rule{Every: 2, Unit: schedule.Years}, 1, 24},
		{"weekly", schedule.Rule{Every: 1, Unit: schedule.Weeks}, 6957, 1600},        // = 146097/33600 reduced
		{"every 2 weeks", schedule.Rule{Every: 2, Unit: schedule.Weeks}, 6957, 3200}, // = 146097/67200 reduced
		{"daily", schedule.Rule{Every: 1, Unit: schedule.Days}, 48699, 1600},         // = 146097/4800 reduced
	}
	for _, c := range cases {
		c.r.Anchor = d(2026, 1, 1)
		num, den, err := schedule.PerMonth(c.r, 2026, time.June)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if num != c.num || den != c.den {
			t.Errorf("%s: got %d/%d, want %d/%d", c.name, num, den, c.num, c.den)
		}
	}
}

func TestValidateRejectsNonsense(t *testing.T) {
	before := d(2025, 12, 31)
	badEnd := d(2026, 13, 1)
	if err := schedule.Validate(schedule.Rule{Every: 1000, Unit: schedule.Years, Anchor: d(2026, 1, 1)}); err != nil {
		t.Fatalf("Every 1000 rejected: %v", err)
	}
	ok := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 1, 1)}
	if err := schedule.Validate(ok); err != nil {
		t.Fatalf("valid rule rejected: %v", err)
	}
	bad := map[string]schedule.Rule{
		"zero every":         {Every: 0, Unit: schedule.Months, Anchor: d(2026, 1, 1)},
		"no unit":            {Every: 1, Anchor: d(2026, 1, 1)},
		"invalid anchor":     {Every: 1, Unit: schedule.Months, Anchor: d(2026, 2, 30)},
		"day mode on weekly": {Every: 1, Unit: schedule.Weeks, Anchor: d(2026, 1, 1), DayMode: schedule.LastDay},
		"negative count":     {Every: 1, Unit: schedule.Months, Anchor: d(2026, 1, 1), Count: -1},
		"end before anchor":  {Every: 1, Unit: schedule.Months, Anchor: d(2026, 1, 1), End: &before},
		"unknown day mode":   {Every: 1, Unit: schedule.Months, Anchor: d(2026, 1, 1), DayMode: 9},
		"every above 1000":   {Every: 1001, Unit: schedule.Days, Anchor: d(2026, 1, 1)},
		"unit above years":   {Every: 1, Unit: schedule.Years + 1, Anchor: d(2026, 1, 1)},
		"invalid end date":   {Every: 1, Unit: schedule.Months, Anchor: d(2026, 1, 1), End: &badEnd},
	}
	for name, r := range bad {
		if schedule.Validate(r) == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestPerMonthIsZeroOutsideLifetime(t *testing.T) {
	end := d(2026, 6, 10)
	cases := []struct {
		name  string
		r     schedule.Rule
		year  int
		month time.Month
		num   int64
	}{
		{"before anchor month", schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 3, 15)}, 2026, time.February, 0},
		{"anchor month", schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 3, 15)}, 2026, time.March, 1},
		{"end month", schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 3, 15), End: &end}, 2026, time.June, 1},
		{"after end", schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 3, 15), End: &end}, 2026, time.July, 0},
		{"last counted month", schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 3, 15), Count: 3}, 2026, time.May, 1},
		{"after count", schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 3, 15), Count: 3}, 2026, time.June, 0},
	}
	for _, c := range cases {
		num, den, err := schedule.PerMonth(c.r, c.year, c.month)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if num != c.num || (num == 0 && den != 1) {
			t.Errorf("%s: got %d/%d, want num %d", c.name, num, den, c.num)
		}
	}
}

func TestInvalidInputsReturnErrors(t *testing.T) {
	ok := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 1, 1)}
	bad := schedule.Rule{Every: 0, Unit: schedule.Months, Anchor: d(2026, 1, 1)}
	if _, err := schedule.Occurrences(bad, d(2026, 1, 1), d(2026, 12, 31)); err == nil {
		t.Error("Occurrences: invalid rule accepted")
	}
	if _, err := schedule.Occurrences(ok, d(2026, 2, 30), d(2026, 12, 31)); err == nil {
		t.Error("Occurrences: invalid from accepted")
	}
	if _, err := schedule.Occurrences(ok, d(2026, 1, 1), d(2026, 0, 1)); err == nil {
		t.Error("Occurrences: invalid to accepted")
	}
	if _, err := schedule.Occurrences(ok, d(2026, 2, 1), d(2026, 1, 1)); err == nil {
		t.Error("Occurrences: to before from accepted")
	}
	if _, _, err := schedule.PerMonth(bad, 2026, time.June); err == nil {
		t.Error("PerMonth: invalid rule accepted")
	}
	if _, _, err := schedule.PerMonth(ok, 2026, 13); err == nil {
		t.Error("PerMonth: invalid month accepted")
	}
}

func TestFirstSkipsALastBusinessDayBeforeTheAnchor(t *testing.T) {
	// 2026-05-31 is a Sunday: May's last business day (the 29th) is before the Anchor, so the first Due item is June's
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 5, 31), DayMode: schedule.LastBusinessDay}
	got, ok, err := schedule.First(r)
	if err != nil || !ok || got != schedule.NewDate(2026, 6, 30) {
		t.Fatalf("First = %v, %v, %v; want 2026-06-30", got, ok, err)
	}
	end := schedule.NewDate(2026, 5, 31)
	r.End = &end
	if _, ok, _ := schedule.First(r); ok {
		t.Error("an End before the first occurrence has no first Due item")
	}
}
