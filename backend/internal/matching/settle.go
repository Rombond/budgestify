package matching

import (
	"math"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Settles reports whether c is surely the payment of e, enough to settle it without asking. known says that c names the
// charge: a word of its name is in the description (Names), or its Merchant settled the charge before; the amount may then
// differ by 30 %. Otherwise the amount must be the same within 2 %, on the expected Account or in the expected category.
func Settles(e Expected, c Candidate, known bool) bool {
	if Score(e, c) == 0 {
		return false
	}
	// a ratio of two int64 as float: a likeness, not money
	want, got := math.Abs(float64(e.Minor)), math.Abs(float64(c.Minor))
	diff := math.Abs(got-want) / want
	if known {
		return diff <= 0.30
	}
	return diff <= 0.02 && (e.AccountID != "" && e.AccountID == c.AccountID || e.CategoryID != "" && e.CategoryID == c.CategoryID)
}

// Names reports whether a word of at least 4 letters of a charge's name is in the description.
func Names(charge, description string) bool {
	in := map[string]bool{}
	for _, w := range words(description) {
		in[w] = true
	}
	for _, w := range words(charge) {
		if len([]rune(w)) >= 4 && in[w] {
			return true
		}
	}
	return false
}

func words(s string) []string {
	plain := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(s))
	return strings.FieldsFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
