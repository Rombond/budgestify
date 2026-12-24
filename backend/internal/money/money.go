// Package money is the only place amounts are computed (ADR 0001). An Amount is an int64 count of the
// currency's minor unit plus its ISO 4217 code; there is no float anywhere. Exact decimals (exchange rates) use
// shopspring/decimal, and rounding happens once, at the end of an operation, half to even.
//
// Operations on two Amounts refuse mixed currencies (ErrCurrencyMismatch) and int64 overflow (ErrOverflow).
package money

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strconv"

	"github.com/shopspring/decimal"
)

var (
	// ErrCurrencyMismatch is returned when an operation mixes two currencies.
	ErrCurrencyMismatch = errors.New("currency mismatch")
	// ErrOverflow is returned when a result does not fit in int64 minor units.
	ErrOverflow = errors.New("amount out of range")
)

// Amount is a quantity of money: minor units of a currency (1050 EUR = 10.50 EUR). Comparable with ==.
type Amount struct {
	minor    int64
	currency Currency
}

// New is minor units of the currency with this ISO 4217 code.
func New(minor int64, code string) (Amount, error) {
	c, err := ParseCurrency(code)
	if err != nil {
		return Amount{}, err
	}
	return Amount{minor: minor, currency: c}, nil
}

// Minor is the amount in minor units.
func (a Amount) Minor() int64 { return a.minor }

// Currency is the amount's currency.
func (a Amount) Currency() Currency { return a.currency }

// String is the plain decimal form and code, e.g. "10.50 EUR", "1234 JPY": for logs, never for display.
func (a Amount) String() string {
	return decimal.New(a.minor, -int32(a.currency.Digits())).StringFixed(int32(a.currency.Digits())) +
		" " + a.currency.code
}

// Add is a + b, same currency only.
func (a Amount) Add(b Amount) (Amount, error) {
	if a.currency != b.currency {
		return Amount{}, mismatch(a, b)
	}
	s := a.minor + b.minor
	if (s > a.minor) != (b.minor > 0) {
		return Amount{}, ErrOverflow
	}
	return Amount{minor: s, currency: a.currency}, nil
}

// Sub is a − b, same currency only.
func (a Amount) Sub(b Amount) (Amount, error) {
	if a.currency != b.currency {
		return Amount{}, mismatch(a, b)
	}
	d := a.minor - b.minor
	if (d < a.minor) != (b.minor > 0) {
		return Amount{}, ErrOverflow
	}
	return Amount{minor: d, currency: a.currency}, nil
}

func mismatch(a, b Amount) error {
	return fmt.Errorf("%w: %s and %s", ErrCurrencyMismatch, a.currency.code, b.currency.code)
}

// Convert is a × rate in currency to, where rate is units of to per unit of a's currency (1 EUR = rate USD).
// The product is exact; it is rounded once, half to even, to to's minor unit.
func (a Amount) Convert(rate decimal.Decimal, to string) (Amount, error) {
	c, err := ParseCurrency(to)
	if err != nil {
		return Amount{}, err
	}
	if rate.Sign() <= 0 {
		return Amount{}, errors.New("convert: rate must be positive")
	}
	// minor_to = minor_from × rate × 10^(digits_to − digits_from)
	exact := decimal.New(a.minor, 0).Mul(rate).Shift(int32(c.Digits() - a.currency.Digits()))
	r := exact.RoundBank(0).BigInt()
	if !r.IsInt64() {
		return Amount{}, ErrOverflow
	}
	return Amount{minor: r.Int64(), currency: c}, nil
}

// ErrInexact is returned by FromDecimal for a value with more decimals than the currency's minor unit (beyond
// the float noise FromDecimal absorbs), or with an absurd exponent.
var ErrInexact = errors.New("amount has more decimals than its currency allows")

// noise is how far from a whole minor unit a decimal may be and still be taken as that unit: providers that
// compute in binary floats send 12.340000000001.
var noise = decimal.New(1, -9)

// FromDecimal is the decimal amount d (in major units: 12.5 EUR) of the currency with this code. A value within
// 1e-9 minor units of a whole one is rounded to it, half to even; any other value with more decimals than the
// currency allows is ErrInexact. Exponents beyond ±30 are refused (ErrInexact) before any arithmetic.
func FromDecimal(d decimal.Decimal, code string) (Amount, error) {
	c, err := ParseCurrency(code)
	if err != nil {
		return Amount{}, err
	}
	if e := d.Exponent(); e > 30 || e < -30 {
		return Amount{}, ErrInexact
	}
	m := d.Shift(int32(c.Digits()))
	r := m.RoundBank(0)
	if r.Sub(m).Abs().GreaterThan(noise) {
		return Amount{}, ErrInexact
	}
	b := r.BigInt()
	if !b.IsInt64() {
		return Amount{}, ErrOverflow
	}
	return Amount{minor: b.Int64(), currency: c}, nil
}

// MulRatio is a × num / den, computed exactly and rounded once, half to even, to the minor unit (29.95 EUR a
// year × 1/12 = 2.50 EUR a month). den must not be 0.
func MulRatio(a Amount, num, den int64) (Amount, error) {
	if den == 0 {
		return Amount{}, errors.New("mul ratio: zero denominator")
	}
	p := new(big.Int).Mul(big.NewInt(a.minor), big.NewInt(num))
	d := big.NewInt(den)
	if d.Sign() < 0 {
		d.Neg(d)
		p.Neg(p)
	}
	q, r := new(big.Int).QuoRem(p, d, new(big.Int)) // q truncated toward zero, r has p's sign
	twice := new(big.Int).Abs(r)
	twice.Lsh(twice, 1)
	if c := twice.Cmp(d); c > 0 || (c == 0 && q.Bit(0) == 1) {
		q.Add(q, big.NewInt(int64(p.Sign())))
	}
	if !q.IsInt64() {
		return Amount{}, ErrOverflow
	}
	return Amount{minor: q.Int64(), currency: a.currency}, nil
}

// Split divides total in proportion to weights (non-negative, at least one positive). The parts always sum
// exactly to total: each part gets the floor of its exact share, then the leftover minor units go one each to
// the parts with the largest fractional remainder, ties to the earliest weight. A negative total is split as its
// magnitude, then negated.
func Split(total Amount, weights []int64) ([]Amount, error) {
	sumW := new(big.Int)
	for _, w := range weights {
		if w < 0 {
			return nil, errors.New("split: negative weight")
		}
		sumW.Add(sumW, big.NewInt(w))
	}
	if sumW.Sign() == 0 {
		return nil, errors.New("split: no positive weight")
	}
	sign, mag := int64(1), new(big.Int).SetInt64(total.minor)
	if mag.Sign() < 0 {
		sign = -1
		mag.Neg(mag)
	}
	type share struct {
		i    int
		rem  *big.Int
		part int64
	}
	shares := make([]share, len(weights))
	left := new(big.Int).Set(mag)
	for i, w := range weights {
		q, r := new(big.Int).QuoRem(new(big.Int).Mul(mag, big.NewInt(w)), sumW, new(big.Int))
		shares[i] = share{i: i, rem: r, part: q.Int64()} // q ≤ |total|, fits
		left.Sub(left, q)
	}
	order := make([]share, len(shares))
	copy(order, shares)
	sort.SliceStable(order, func(x, y int) bool { return order[x].rem.Cmp(order[y].rem) > 0 })
	for k := int64(0); k < left.Int64(); k++ { // left < len(weights)
		shares[order[k].i].part++
	}
	out := make([]Amount, len(shares))
	for i, s := range shares {
		out[i] = Amount{minor: sign * s.part, currency: total.currency}
	}
	return out, nil
}

// MaxEntry bounds an amount someone or a bank writes, in minor units (10,000 billion in cents): far enough from int64
// that thousands of them add up (ADR 0001).
const MaxEntry = 1_000_000_000_000_000

// TooLarge reports whether a is beyond MaxEntry, either way.
func (a Amount) TooLarge() bool { return a.minor > MaxEntry || a.minor < -MaxEntry }

// wire is the API form of an Amount: minor units as a decimal string (JSON numbers lose precision past 2^53 in
// JavaScript), currency as the ISO 4217 code. On input, minor may also be a JSON integer.
type wire struct {
	Minor    *minorText `json:"minor"`
	Currency string     `json:"currency"`
}

// MarshalJSON writes {"minor":"<int64>","currency":"XXX"}.
func (a Amount) MarshalJSON() ([]byte, error) {
	return []byte(`{"minor":"` + strconv.FormatInt(a.minor, 10) + `","currency":` + strconv.Quote(a.currency.code) + `}`), nil
}

// UnmarshalJSON reads {"minor": "<int64>" | <int64>, "currency": "XXX"}.
func (a *Amount) UnmarshalJSON(b []byte) error {
	var w wire
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&w); err != nil {
		return err
	}
	if w.Minor == nil {
		return errors.New("amount: minor is required")
	}
	v, err := ParseMinor(string(*w.Minor))
	if err != nil {
		return err
	}
	n, err := New(v, w.Currency)
	if err != nil {
		return err
	}
	*a = n
	return nil
}

// minorPattern is the API's form of minor units: no '+', no leading zeros, no "-0".
var minorPattern = regexp.MustCompile(`^(0|-?[1-9][0-9]{0,18})$`)

// ParseMinor reads minor units written as a base-10 integer (optional leading '-'), as carried by the API.
func ParseMinor(s string) (int64, error) {
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || !minorPattern.MatchString(s) {
		return 0, fmt.Errorf("amount: minor must be an integer in int64 range")
	}
	return v, nil
}

// ParseRate reads an exchange rate written as a plain decimal ("1.10"): exact, positive, at most 30 characters.
// The result is for Convert.
func ParseRate(s string) (decimal.Decimal, error) {
	if len(s) > 30 || !ratePattern.MatchString(s) {
		return decimal.Decimal{}, errors.New("rate: must be a positive decimal such as 1.10")
	}
	r, err := decimal.NewFromString(s)
	if err != nil || r.Sign() <= 0 {
		return decimal.Decimal{}, errors.New("rate: must be a positive decimal such as 1.10")
	}
	return r, nil
}

var ratePattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
