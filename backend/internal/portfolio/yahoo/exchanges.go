package yahoo

import (
	"regexp"
	"slices"
	"strings"
)

// exchanges are the Yahoo suffixes of the exchanges that quote in a currency. main ones are tried before the US
// listing (a broker often reports a US share in the currency of the account holding it), other ones after it.
type exchanges struct{ main, other []string }

// exchangesOf maps a currency to its exchanges (ADR 0019, #63). A currency without an entry is asked as it is.
var exchangesOf = map[string]exchanges{
	// the TSX; then the TSX Venture, NEO (where Canadian Depositary Receipts such as AAPL.NE trade) and the CSE
	"CAD": {main: []string{".TO"}, other: []string{".V", ".NE", ".CN"}},
	// Paris, Xetra, Amsterdam, Milan, Madrid; then Brussels, Lisbon, Vienna, Helsinki, Dublin, Athens, Frankfurt
	"EUR": {main: []string{".PA", ".DE", ".AS", ".MI", ".MC"}, other: []string{".BR", ".LS", ".VI", ".HE", ".IR", ".AT", ".F"}},
	"GBP": {main: []string{".L"}},
	"CHF": {main: []string{".SW"}},
	"SEK": {main: []string{".ST"}},
	"NOK": {main: []string{".OL"}},
	"DKK": {main: []string{".CO"}},
	"PLN": {main: []string{".WA"}},
	"CZK": {main: []string{".PR"}},
	"HUF": {main: []string{".BD"}},
	"TRY": {main: []string{".IS"}},
	"ILS": {main: []string{".TA"}},
	"ZAR": {main: []string{".JO"}},
	"AUD": {main: []string{".AX"}},
	"NZD": {main: []string{".NZ"}},
	"JPY": {main: []string{".T"}},
	"HKD": {main: []string{".HK"}},
	"CNY": {main: []string{".SS", ".SZ"}},
	"TWD": {main: []string{".TW", ".TWO"}},
	"KRW": {main: []string{".KS", ".KQ"}},
	"SGD": {main: []string{".SI"}},
	"INR": {main: []string{".NS", ".BO"}},
	"THB": {main: []string{".BK"}},
	"MYR": {main: []string{".KL"}},
	"IDR": {main: []string{".JK"}},
	"BRL": {main: []string{".SA"}},
	"MXN": {main: []string{".MX"}},
}

// knownSuffixes are the suffixes a symbol may already carry (kept as typed). Prague's is left out: ".PR" also
// marks North American preferred shares.
var knownSuffixes = func() map[string]bool {
	out := map[string]bool{}
	for _, e := range exchangesOf {
		for _, x := range slices.Concat(e.main, e.other) {
			out[x] = x != ".PR"
		}
	}
	return out
}()

// suffix is the exchange suffix of a Yahoo symbol, dot included ("" for a US listing or an unknown exchange).
func suffix(sym string) string {
	if i := strings.LastIndex(sym, "."); i > 0 && knownSuffixes[sym[i:]] {
		return sym[i:]
	}
	return ""
}

// ticker is how Yahoo writes a ticker before its suffix: a share class is marked with a dash (BRK.B, RCI.B,
// VOLV B become BRK-B...), London's trailing dot goes (BP.), Hong Kong codes have four digits.
func ticker(sym, currency string) string {
	t := strings.NewReplacer(".", "-", " ", "-").Replace(strings.TrimRight(strings.TrimSpace(sym), "."))
	if currency == "HKD" && len(t) < 4 && digits.MatchString(t) {
		t = strings.Repeat("0", 4-len(t)) + t
	}
	return t
}

var (
	digits      = regexp.MustCompile(`^[0-9]+$`)
	isinPattern = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{9}[0-9]$`)
)
