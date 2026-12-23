package matching

import (
	"math"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Likeness is how surely a line's description designates a charge.
type Likeness int

const (
	Unlike Likeness = iota
	Alike           // a word of the charge's name is in it: "Amazon Prime" and any purchase at Amazon
	Known           // its whole name is, or the Merchant settled the charge before
)

// Settles reports whether c is surely the payment of e, enough to settle it without asking. A Known line may differ from
// the amount by 30 %. Otherwise the amount must be the same within 2 %, on a line that is Alike, on the expected Account or
// in the expected category.
func Settles(e Expected, c Candidate, like Likeness) bool {
	if Score(e, c) == 0 {
		return false
	}
	// a ratio of two int64 as float: a likeness, not money
	want, got := math.Abs(float64(e.Minor)), math.Abs(float64(c.Minor))
	diff := math.Abs(got-want) / want
	if like == Known {
		return diff <= 0.30
	}
	return diff <= 0.02 && (like == Alike || e.AccountID != "" && e.AccountID == c.AccountID || e.CategoryID != "" && e.CategoryID == c.CategoryID)
}

// Names is how a charge's name and a description compare, on the words of at least 4 letters.
func Names(charge, description string) Likeness {
	in := map[string]bool{}
	for _, w := range words(description) {
		in[w] = true
	}
	found, missing := 0, 0
	for _, w := range words(charge) {
		switch {
		case len([]rune(w)) < 4:
		case in[w]:
			found++
		default:
			missing++
		}
	}
	switch {
	case found == 0:
		return Unlike
	case missing > 0:
		return Alike
	}
	return Known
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
