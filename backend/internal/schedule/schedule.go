// Package schedule computes the Due item dates of a Recurring charge from its
// periodicity Rule. It is pure: no DB, no HTTP, no money arithmetic.
package schedule

import (
	"errors"
	"fmt"
	"time"
)

// Date is a civil (calendar) date with no time of day and no time zone.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// NewDate builds a Date. It does not normalise; use Validate on a Rule to check its dates.
func NewDate(year, month, day int) Date { return Date{Year: year, Month: time.Month(month), Day: day} }

func (d Date) String() string { return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day) }

// Before reports whether d is strictly before o.
func (d Date) Before(o Date) bool { return d.Compare(o) < 0 }

// Compare returns -1, 0 or +1.
func (d Date) Compare(o Date) int {
	switch {
	case d.Year != o.Year:
		return sign(d.Year - o.Year)
	case d.Month != o.Month:
		return sign(int(d.Month) - int(o.Month))
	default:
		return sign(d.Day - o.Day)
	}
}

// DaysUntil is the number of days from d to o (negative when o is before d).
func (d Date) DaysUntil(o Date) int { return o.dayNumber() - d.dayNumber() }

// AddDays is d moved by n days.
func (d Date) AddDays(n int) Date { return d.addDays(n) }

// ParseDate reads "YYYY-MM-DD"; ok is false for anything else or an impossible date.
func ParseDate(s string) (Date, bool) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Date{}, false
	}
	return fromT(t), true
}

// DateOf is the civil date of t in t's location.
func DateOf(t time.Time) Date { return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()} }

// Valid reports whether d is a real calendar date.
func (d Date) Valid() bool { return d.valid() }

// Weekday returns the day of the week of d.
func (d Date) Weekday() time.Weekday { return d.t().Weekday() }

func (d Date) valid() bool {
	return d.Month >= time.January && d.Month <= time.December && d.Day >= 1 && d.Day <= daysIn(d.Year, d.Month)
}

// t is the internal bridge to time arithmetic; always UTC midnight, never exposed.
func (d Date) t() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

func fromT(t time.Time) Date { return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()} }

// dayNumber counts days since 1970-01-01.
func (d Date) dayNumber() int { return int(d.t().Unix() / 86400) }

func (d Date) addDays(n int) Date { return fromT(d.t().AddDate(0, 0, n)) }

func daysIn(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

func sign(x int) int {
	switch {
	case x < 0:
		return -1
	case x > 0:
		return 1
	}
	return 0
}

// Unit is the period a Rule repeats on.
type Unit int

// MaxEvery is the largest Every a Rule accepts; it keeps date arithmetic far from overflow.
const MaxEvery = 1000

// Units.
const (
	Days Unit = iota + 1
	Weeks
	Months
	Years
)

// DayMode picks the day within the month for Months and Years rules.
type DayMode int

// Day modes. FixedDay (the zero value) uses the anchor's day of month,
// clamped to the month's length (the 31st becomes Feb 28 or 29).
const (
	FixedDay DayMode = iota
	LastDay
	LastBusinessDay
)

// Rule describes the periodicity of a Recurring charge.
//
// Occurrence k is computed from Anchor directly (anchor + k*Every units), never
// from the previous occurrence, so a clamped Feb 28 does not drift the series.
type Rule struct {
	Every   int  // repeat every Every units; must be >= 1
	Unit    Unit // Days, Weeks, Months or Years
	Anchor  Date // first occurrence's base date
	DayMode DayMode
	// End, when set, is the last date (inclusive) an occurrence may fall on.
	End *Date
	// Count, when > 0, caps the series at Count occurrences counted from Anchor.
	Count int
}

// Calendar reports whether a weekday is a holiday. It is the seam for a
// holiday calendar used by LastBusinessDay; nil means Monday to Friday are all
// business days.
type Calendar func(Date) bool

// Option tunes Occurrences.
type Option func(*options)

type options struct{ holiday Calendar }

// WithCalendar makes LastBusinessDay skip the holidays of c.
func WithCalendar(c Calendar) Option { return func(o *options) { o.holiday = c } }

// MinYear and MaxYear bound a Rule's dates, so a series stays short enough to walk.
const (
	MinYear = 1900
	MaxYear = 2200
)

func inBounds(d Date) bool { return d.Year >= MinYear && d.Year <= MaxYear }

// Validate reports a nonsensical Rule.
func Validate(r Rule) error {
	switch {
	case r.Every < 1 || r.Every > MaxEvery:
		return errors.New("schedule: Every must be between 1 and 1000")
	case r.Unit < Days || r.Unit > Years:
		return errors.New("schedule: unknown unit")
	case r.DayMode < FixedDay || r.DayMode > LastBusinessDay:
		return errors.New("schedule: unknown day mode")
	case r.DayMode != FixedDay && (r.Unit == Days || r.Unit == Weeks):
		return errors.New("schedule: day mode applies only to monthly and yearly rules")
	case !r.Anchor.valid() || !inBounds(r.Anchor):
		return errors.New("schedule: invalid anchor date (years 1900 to 2200)")
	case r.Count < 0:
		return errors.New("schedule: Count must not be negative")
	case r.End != nil && (!r.End.valid() || !inBounds(*r.End)):
		return errors.New("schedule: invalid end date (years 1900 to 2200)")
	case r.End != nil && r.End.Before(r.Anchor):
		return errors.New("schedule: end date before anchor")
	}
	return nil
}

// First returns the first Due item date of r (the same calendar as Occurrences); ok is false when the series is
// empty (an End before its first occurrence, a Count of occurrences that all fall before the Anchor). Occurrences
// before the Anchor are never returned, so with LastDay or LastBusinessDay it may be a period later than the
// Anchor's month. It fails on an invalid Rule.
func First(r Rule, opts ...Option) (d Date, ok bool, err error) {
	if err := Validate(r); err != nil {
		return d, false, err
	}
	step := 1
	switch r.Unit {
	case Weeks:
		step = 7
	case Months:
		step = 31
	case Years:
		step = 366
	}
	// occurrence 0 is within the Anchor's month (or year); occurrence 1 one period later at most
	dates, err := Occurrences(r, r.Anchor, r.Anchor.AddDays(2*r.Every*step+62), opts...)
	if err != nil || len(dates) == 0 {
		return d, false, err
	}
	return dates[0], true, nil
}

// Occurrences returns the Due item dates of r within [from, to], inclusive and
// sorted. Dates before Anchor are never returned. It fails on an invalid Rule,
// an invalid from or to, or to before from.
func Occurrences(r Rule, from, to Date, opts ...Option) ([]Date, error) {
	if err := Validate(r); err != nil {
		return nil, err
	}
	if !from.valid() || !to.valid() {
		return nil, errors.New("schedule: invalid range date")
	}
	if to.Before(from) {
		return nil, errors.New("schedule: range ends before it starts")
	}
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	var out []Date
	start := 0
	if step := r.dayStep(); step > 0 && r.Anchor.Before(from) {
		// Skip straight to the first occurrence near from.
		start = (from.dayNumber() - r.Anchor.dayNumber()) / step
	} else if months := r.monthStep(); months > 0 && r.Anchor.Before(from) {
		// occurrence k falls in month anchor+k*months: start at the last one in or before from's month
		start = (monthIndex(from.Year, from.Month) - monthIndex(r.Anchor.Year, r.Anchor.Month)) / months
	}
	for k := start; r.Count == 0 || k < r.Count; k++ {
		occ := r.nth(k, o.holiday)
		if to.Before(occ) || (r.End != nil && r.End.Before(occ)) {
			break
		}
		if !occ.Before(from) && !occ.Before(r.Anchor) {
			out = append(out, occ)
		}
	}
	return out, nil
}

func (r Rule) dayStep() int {
	switch r.Unit {
	case Days:
		return r.Every
	case Weeks:
		return 7 * r.Every
	}
	return 0
}

// monthStep is the months between occurrences of a Months or Years rule, 0 otherwise.
func (r Rule) monthStep() int {
	switch r.Unit {
	case Months:
		return r.Every
	case Years:
		return 12 * r.Every
	}
	return 0
}

func (r Rule) nth(k int, holiday Calendar) Date {
	if step := r.dayStep(); step > 0 {
		return r.Anchor.addDays(k * step)
	}
	months := k * r.Every
	if r.Unit == Years {
		months *= 12
	}
	idx := int(r.Anchor.Month) - 1 + months
	y, m := r.Anchor.Year+idx/12, time.Month(idx%12+1)
	last := daysIn(y, m)
	switch r.DayMode {
	case LastDay:
		return Date{y, m, last}
	case LastBusinessDay:
		return lastBusinessDay(y, m, last, holiday)
	}
	return Date{y, m, min(r.Anchor.Day, last)}
}

// lastBusinessDay walks back from the month's last day, never past day 1.
// If every weekday is a holiday it falls back to the last weekday.
func lastBusinessDay(y int, m time.Month, last int, holiday Calendar) Date {
	fallback := Date{}
	for day := last; day >= 1; day-- {
		d := Date{y, m, day}
		if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		if fallback == (Date{}) {
			fallback = d
		}
		if holiday == nil || !holiday(d) {
			return d
		}
	}
	return fallback
}

// PerMonth returns the exact number of occurrences per month of r in the given
// month, as the reduced fraction num/den, for the Monthly-equivalent amount.
// It is 0/1 when the month is outside the charge's lifetime: before the
// Anchor's month, after End's month, or after the month of the Count-th
// occurrence. It fails on an invalid Rule or month.
//
// Convention: the exact Gregorian year, 146097/400 days (365.2425). So every N
// days is 146097/(4800N), every N weeks 146097/(33600N) (weekly = 6957/1600
// reduced), monthly 1/1, every N months 1/N, yearly 1/12, every N years 1/(12N).
func PerMonth(r Rule, year int, month time.Month) (num, den int64, err error) {
	if err := Validate(r); err != nil {
		return 0, 1, err
	}
	if month < time.January || month > time.December {
		return 0, 1, errors.New("schedule: invalid month")
	}
	idx := monthIndex(year, month)
	last := -1
	if r.End != nil {
		last = monthIndex(r.End.Year, r.End.Month)
	}
	if r.Count > 0 {
		c := r.nth(r.Count-1, nil)
		if ci := monthIndex(c.Year, c.Month); last < 0 || ci < last {
			last = ci
		}
	}
	if idx < monthIndex(r.Anchor.Year, r.Anchor.Month) || (last >= 0 && idx > last) {
		return 0, 1, nil
	}
	n := int64(r.Every)
	switch r.Unit {
	case Days:
		num, den = 146097, 4800*n
	case Weeks:
		num, den = 146097, 33600*n
	case Months:
		num, den = 1, n
	default:
		num, den = 1, 12*n
	}
	g := gcd(num, den)
	return num / g, den / g, nil
}

func monthIndex(y int, m time.Month) int { return y*12 + int(m) - 1 }

func gcd(a, b int64) int64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
