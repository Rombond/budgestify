package money

import (
	"errors"
	"fmt"
	"strings"
)

// ErrUnknownCurrency is returned for a code that is not an active ISO 4217 currency.
var ErrUnknownCurrency = errors.New("unknown currency")

// Currency is an ISO 4217 currency. The zero value is not valid; get one from ParseCurrency.
type Currency struct {
	code string
}

// ParseCurrency returns the currency with this ISO 4217 code (upper case, e.g. "EUR").
func ParseCurrency(code string) (Currency, error) {
	if _, ok := digits[code]; !ok {
		return Currency{}, fmt.Errorf("%w: %q", ErrUnknownCurrency, code)
	}
	return Currency{code: code}, nil
}

// Code is the ISO 4217 alphabetic code.
func (c Currency) Code() string { return c.code }

// Digits is the number of minor-unit digits (ISO 4217 "minor unit"): 0, 2, 3 or 4.
func (c Currency) Digits() int { return int(digits[c.code]) }

// digits lists the active ISO 4217 currencies (list one, 2026) with their minor-unit digits. Precious metals,
// test and no-currency codes (XAU, XTS, XXX…) are left out; of the fund codes only CLF, UYI and UYW are kept
// (used in contracts in Chile and Uruguay). XAF, XOF, XPF, XCD and XCG are ordinary currencies.
var digits = func() map[string]int8 {
	m := map[string]int8{}
	for _, c := range strings.Fields(`AED AFN ALL AMD AOA ARS AUD AWG AZN BAM BBD BDT BGN BMD BND BOB BRL BSD BTN BWP
		BYN BZD CAD CDF CHF CNY COP CRC CUP CVE CZK DKK DOP DZD EGP ERN ETB EUR FJD FKP GBP GEL GHS GIP GMD GTQ GYD
		HKD HNL HTG HUF IDR ILS INR IRR JMD KES KGS KHR KPW KYD KZT LAK LBP LKR LRD LSL MAD MDL MGA MKD MMK MNT MOP
		MRU MUR MVR MWK MXN MYR MZN NAD NGN NIO NOK NPR NZD PAB PEN PGK PHP PKR PLN QAR RON RSD RUB SAR SBD SCR SDG
		SEK SGD SHP SLE SOS SRD SSP STN SVC SYP SZL THB TJS TMT TOP TRY TTD TWD TZS UAH USD UYU UZS VED VES WST XCD XCG
		YER ZAR ZMW ZWG`) {
		m[c] = 2
	}
	for _, c := range strings.Fields(`BIF CLP DJF GNF ISK JPY KMF KRW PYG RWF UGX UYI VND VUV XAF XOF XPF`) {
		m[c] = 0
	}
	for _, c := range strings.Fields(`BHD IQD JOD KWD LYD OMR TND`) {
		m[c] = 3
	}
	for _, c := range strings.Fields(`CLF UYW`) {
		m[c] = 4
	}
	return m
}()

// AllDigits returns every supported currency code with its minor-unit digits (a copy).
func AllDigits() map[string]int {
	out := make(map[string]int, len(digits))
	for c, d := range digits {
		out[c] = int(d)
	}
	return out
}
