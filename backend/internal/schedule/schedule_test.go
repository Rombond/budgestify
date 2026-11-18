package schedule_test

import (
	"reflect"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/schedule"
)

func d(y, m, day int) schedule.Date { return schedule.NewDate(y, m, day) }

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
	assertDates(t, schedule.Occurrences(r, d(2027, 1, 1), d(2027, 4, 30)),
		d(2027, 1, 31), d(2027, 2, 28), d(2027, 3, 31), d(2027, 4, 30))
	assertDates(t, schedule.Occurrences(r, d(2028, 2, 1), d(2028, 3, 31)),
		d(2028, 2, 29), d(2028, 3, 31))
}

func TestLastBusinessDayOfMonth(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 8, 1), DayMode: schedule.LastBusinessDay}
	// Aug 2026 ends on Mon 31; Oct 2026 ends on Sat 31 -> Fri 30.
	assertDates(t, schedule.Occurrences(r, d(2026, 8, 1), d(2026, 10, 31)),
		d(2026, 8, 31), d(2026, 9, 30), d(2026, 10, 30))
}

func TestLastBusinessDaySkipsHolidaysFromCalendar(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 8, 1), DayMode: schedule.LastBusinessDay,
		IsHoliday: func(x schedule.Date) bool { return x == d(2026, 8, 31) }}
	assertDates(t, schedule.Occurrences(r, d(2026, 8, 1), d(2026, 8, 31)), d(2026, 8, 28))
}

func TestLastDayOfMonth(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2028, 1, 15), DayMode: schedule.LastDay}
	assertDates(t, schedule.Occurrences(r, d(2028, 1, 1), d(2028, 3, 31)),
		d(2028, 1, 31), d(2028, 2, 29), d(2028, 3, 31))
}

func TestEveryTwoYears(t *testing.T) {
	r := schedule.Rule{Every: 2, Unit: schedule.Years, Anchor: d(2026, 3, 15)}
	assertDates(t, schedule.Occurrences(r, d(2026, 1, 1), d(2032, 12, 31)),
		d(2026, 3, 15), d(2028, 3, 15), d(2030, 3, 15), d(2032, 3, 15))
}

func TestYearlyFixedDayFeb29Clamps(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Years, Anchor: d(2028, 2, 29)}
	assertDates(t, schedule.Occurrences(r, d(2028, 1, 1), d(2032, 12, 31)),
		d(2028, 2, 29), d(2029, 2, 28), d(2030, 2, 28), d(2031, 2, 28), d(2032, 2, 29))
}

func TestWeeklyAcrossYearBoundary(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Weeks, Anchor: d(2026, 1, 2)}
	assertDates(t, schedule.Occurrences(r, d(2026, 12, 20), d(2027, 1, 10)),
		d(2026, 12, 25), d(2027, 1, 1), d(2027, 1, 8))
}

func TestEveryTenDays(t *testing.T) {
	r := schedule.Rule{Every: 10, Unit: schedule.Days, Anchor: d(2026, 2, 20)}
	assertDates(t, schedule.Occurrences(r, d(2026, 2, 25), d(2026, 3, 20)),
		d(2026, 3, 2), d(2026, 3, 12))
}

func TestEndDateCutsSeries(t *testing.T) {
	end := d(2026, 3, 15)
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: d(2026, 1, 15), End: &end}
	assertDates(t, schedule.Occurrences(r, d(2026, 1, 1), d(2026, 12, 31)),
		d(2026, 1, 15), d(2026, 2, 15), d(2026, 3, 15))
}

func TestCountCutsSeriesEvenWhenRangeStartsLater(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Weeks, Anchor: d(2026, 1, 1), Count: 3}
	assertDates(t, schedule.Occurrences(r, d(2026, 1, 10), d(2026, 12, 31)), d(2026, 1, 15))
}

func TestRangeBeforeAnchorIsEmpty(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Days, Anchor: d(2026, 5, 1)}
	assertDates(t, schedule.Occurrences(r, d(2026, 4, 1), d(2026, 4, 30)))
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
		{"weekly", schedule.Rule{Every: 1, Unit: schedule.Weeks}, 13, 3},
		{"every 2 weeks", schedule.Rule{Every: 2, Unit: schedule.Weeks}, 13, 6},
		{"daily", schedule.Rule{Every: 1, Unit: schedule.Days}, 365, 12},
	}
	for _, c := range cases {
		c.r.Anchor = d(2026, 1, 1)
		num, den := schedule.PerMonth(c.r)
		if num != c.num || den != c.den {
			t.Errorf("%s: got %d/%d, want %d/%d", c.name, num, den, c.num, c.den)
		}
	}
}

func TestValidateRejectsNonsense(t *testing.T) {
	before := d(2025, 12, 31)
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
	}
	for name, r := range bad {
		if schedule.Validate(r) == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
