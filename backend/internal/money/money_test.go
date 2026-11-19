package money_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/money"
)

func amt(t *testing.T, minor int64, ccy string) money.Amount {
	t.Helper()
	a, err := money.New(minor, ccy)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestNewKnowsMinorDigits(t *testing.T) {
	for _, tc := range []struct {
		ccy    string
		digits int
		str    string
	}{{"CAD", 2, "12.34"}, {"JPY", 0, "1234"}, {"BHD", 3, "1.234"}} {
		a := amt(t, 1234, tc.ccy)
		if a.Currency().Digits() != tc.digits || a.String() != tc.str+" "+tc.ccy {
			t.Errorf("%s: digits %d string %q", tc.ccy, a.Currency().Digits(), a.String())
		}
	}
	if _, err := money.New(1, "XXQ"); !errors.Is(err, money.ErrUnknownCurrency) {
		t.Fatalf("unknown currency err = %v", err)
	}
}

func TestAddSubRefuseMixedCurrencies(t *testing.T) {
	sum, err := amt(t, 1050, "EUR").Add(amt(t, 299, "EUR"))
	if err != nil || sum != amt(t, 1349, "EUR") {
		t.Fatalf("add = %v, %v", sum, err)
	}
	diff, err := amt(t, 100, "EUR").Sub(amt(t, 250, "EUR"))
	if err != nil || diff.Minor() != -150 {
		t.Fatalf("sub = %v, %v", diff, err)
	}
	if _, err := amt(t, 1, "EUR").Add(amt(t, 1, "USD")); !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Fatalf("mixed add err = %v", err)
	}
	if _, err := amt(t, 1, "EUR").Sub(amt(t, 1, "USD")); !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Fatalf("mixed sub err = %v", err)
	}
}

func TestAddRefusesOverflow(t *testing.T) {
	if _, err := amt(t, 1<<62, "EUR").Add(amt(t, 1<<62, "EUR")); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("overflow err = %v", err)
	}
}

func TestConvertRoundsHalfEvenOnce(t *testing.T) {
	for _, tc := range []struct {
		from     money.Amount
		rate, to string
		want     int64
	}{
		{amt(t, 10000, "CAD"), "0.6789", "EUR", 6789},            // 100.00 CAD -> 67.89 EUR
		{amt(t, 1, "EUR"), "0.5", "USD", 0},                      // 0.005 -> 0.00 (half to even)
		{amt(t, 3, "EUR"), "0.5", "USD", 2},                      // 0.015 -> 0.02 (half to even)
		{amt(t, 10000, "USD"), "151.235", "JPY", 15124},          // 15123.5 JPY -> 15124 (even)
		{amt(t, 10000, "USD"), "151.225", "JPY", 15122},          // 15122.5 JPY -> 15122 (even)
		{amt(t, 10000, "USD"), "0.376", "BHD", 37600},            // 100.00 USD -> 37.600 BHD
		{amt(t, 1000, "JPY"), "0.0062345", "BHD", 6234},          // 6.2345 BHD -> 6.234 (half even)
		{amt(t, 333, "EUR"), "0.333333333333333333", "EUR", 111}, // no intermediate rounding
	} {
		got, err := tc.from.Convert(decimal.RequireFromString(tc.rate), tc.to)
		if err != nil || got != amt(t, tc.want, tc.to) {
			t.Errorf("%v x %s -> %s = %v, %v; want %d", tc.from, tc.rate, tc.to, got, err, tc.want)
		}
	}
}

func TestSplitSumsExactlyToTotal(t *testing.T) {
	for _, tc := range []struct {
		name    string
		total   money.Amount
		weights []int64
		want    []int64
	}{
		{"100.00 CAD in 3", amt(t, 10000, "CAD"), []int64{1, 1, 1}, []int64{3334, 3333, 3333}},
		{"ties go by input order", amt(t, 200, "CAD"), []int64{1, 1, 1}, []int64{67, 67, 66}},
		{"largest fraction wins", amt(t, 1000, "JPY"), []int64{1, 2, 4}, []int64{143, 286, 571}},
		{"BHD 10.000 in 3", amt(t, 10000, "BHD"), []int64{1, 1, 1}, []int64{3334, 3333, 3333}},
		{"zero weight gets nothing", amt(t, 101, "EUR"), []int64{0, 1, 1}, []int64{0, 51, 50}},
		{"negative total", amt(t, -10000, "CAD"), []int64{1, 1, 1}, []int64{-3334, -3333, -3333}},
		{"income-proportional", amt(t, 150000, "EUR"), []int64{300000, 200000}, []int64{90000, 60000}},
	} {
		parts, err := money.Split(tc.total, tc.weights)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		for i, p := range parts {
			if p != amt(t, tc.want[i], tc.total.Currency().Code()) {
				t.Errorf("%s: parts = %v, want %v", tc.name, parts, tc.want)
				break
			}
		}
	}
	if _, err := money.Split(amt(t, 1, "EUR"), []int64{0, 0}); err == nil {
		t.Error("all-zero weights: want an error")
	}
	if _, err := money.Split(amt(t, 1, "EUR"), []int64{1, -1}); err == nil {
		t.Error("negative weight: want an error")
	}
}

func TestJSONCarriesMinorAsStringOrInteger(t *testing.T) {
	b, err := json.Marshal(amt(t, 1234567890123, "JPY"))
	if err != nil || string(b) != `{"minor":"1234567890123","currency":"JPY"}` {
		t.Fatalf("marshal = %s, %v", b, err)
	}
	for _, in := range []string{`{"minor":"-1050","currency":"EUR"}`, `{"minor":-1050,"currency":"EUR"}`} {
		var a money.Amount
		if err := json.Unmarshal([]byte(in), &a); err != nil || a != amt(t, -1050, "EUR") {
			t.Errorf("unmarshal %s = %v, %v", in, a, err)
		}
	}
	for _, in := range []string{`{"minor":"1.5","currency":"EUR"}`, `{"minor":1.5,"currency":"EUR"}`,
		`{"minor":"1","currency":"ZZZ"}`, `{"minor":"99999999999999999999","currency":"EUR"}`, `{"currency":"EUR"}`} {
		var a money.Amount
		if err := json.Unmarshal([]byte(in), &a); err == nil {
			t.Errorf("unmarshal %s: want an error", in)
		}
	}
}

func TestCurrencyTableEdges(t *testing.T) {
	for code, d := range map[string]int{"MGA": 2, "VED": 2, "ISK": 0, "CLF": 4} {
		if got := amt(t, 1, code).Currency().Digits(); got != d {
			t.Errorf("%s digits = %d, want %d", code, got, d)
		}
	}
}

func TestConvertRejectsNonPositiveRate(t *testing.T) {
	for _, r := range []string{"0", "-1.2"} {
		if _, err := amt(t, 100, "EUR").Convert(decimal.RequireFromString(r), "USD"); err == nil {
			t.Errorf("rate %s: want an error", r)
		}
	}
}

func TestParseMinorIsStrict(t *testing.T) {
	for _, s := range []string{"+5", "05", "-05", "-0", "", " 5", "1e3"} {
		if _, err := money.ParseMinor(s); err == nil {
			t.Errorf("ParseMinor(%q): want an error", s)
		}
	}
	for s, want := range map[string]int64{"0": 0, "-1050": -1050, "9223372036854775807": 1<<63 - 1} {
		if got, err := money.ParseMinor(s); err != nil || got != want {
			t.Errorf("ParseMinor(%q) = %d, %v", s, got, err)
		}
	}
	var a money.Amount
	if err := json.Unmarshal([]byte(`{"minor":"1","currency":"EUR","extra":1}`), &a); err == nil {
		t.Error("unknown field: want an error")
	}
}

func TestMulRatioRoundsHalfEvenOnce(t *testing.T) {
	for _, tc := range []struct {
		a        money.Amount
		num, den int64
		want     int64
	}{
		{amt(t, 2995, "EUR"), 1, 12, 250},       // 29.95/year -> 2.495833… -> 2.50/month
		{amt(t, 30, "EUR"), 1, 12, 2},           // 2.5 -> 2 (half to even)
		{amt(t, 90, "EUR"), 1, 12, 8},           // 7.5 -> 8 (half to even)
		{amt(t, -90, "EUR"), 1, 12, -8},         // -7.5 -> -8
		{amt(t, 1000, "JPY"), 1, 3, 333},        // 333.33…
		{amt(t, 120000, "BHD"), 52, 12, 520000}, // weekly 120.000 -> monthly 520.000
		{amt(t, 1000, "EUR"), 1, -4, -250},      // sign of den carried
	} {
		got, err := money.MulRatio(tc.a, tc.num, tc.den)
		if err != nil || got != amt(t, tc.want, tc.a.Currency().Code()) {
			t.Errorf("%v x %d/%d = %v, %v; want %d", tc.a, tc.num, tc.den, got, err, tc.want)
		}
	}
	if _, err := money.MulRatio(amt(t, 1, "EUR"), 1, 0); err == nil {
		t.Error("den 0: want an error")
	}
	if _, err := money.MulRatio(amt(t, 1<<62, "EUR"), 4, 1); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("overflow err = %v", err)
	}
}

func TestFromDecimalIsExact(t *testing.T) {
	for _, c := range []struct {
		in, code string
		minor    int64
		err      error
	}{
		{"12.5", "CAD", 1250, nil}, {"-0.01", "EUR", -1, nil}, {"1234", "JPY", 1234, nil}, {"1.234", "BHD", 1234, nil},
		{"0.001", "EUR", 0, money.ErrInexact}, {"1.5", "JPY", 0, money.ErrInexact}, {"99999999999999999999", "EUR", 0, money.ErrOverflow},
		{"12.340000000001", "CAD", 1234, nil}, {"-0.0049999999999", "EUR", 0, money.ErrInexact}, {"0.005000000000", "EUR", 0, money.ErrInexact},
		{"1e40", "EUR", 0, money.ErrInexact}, {"1e-40", "EUR", 0, money.ErrInexact},
	} {
		a, err := money.FromDecimal(decimal.RequireFromString(c.in), c.code)
		if !errors.Is(err, c.err) || (err == nil && a.Minor() != c.minor) {
			t.Errorf("FromDecimal(%s %s) = %v, %v", c.in, c.code, a, err)
		}
	}
	if _, err := money.FromDecimal(decimal.NewFromInt(1), "XXX"); err == nil {
		t.Error("unknown currency accepted")
	}
}
