package categorise

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var folds = strings.NewReplacer("ł", "l", "ß", "ss", "ø", "o", "æ", "ae", "œ", "oe", "đ", "d", "ı", "i", "ς", "σ", "*", " ")

// normalise is the text the model was trained on: tools/categoriser/text.py does exactly the same, a change here needs
// the same change there and a new model.
func normalise(s string) string {
	s = folds.Replace(strings.Map(unicode.ToLower, norm.NFKC.String(s)))
	var plain strings.Builder
	for _, r := range norm.NFD.String(s) {
		if norm.NFD.PropertiesString(string(r)).CCC() == 0 {
			plain.WriteRune(r)
		}
	}
	var out strings.Builder
	for _, w := range strings.Fields(plain.String()) {
		for _, r := range token(w) {
			switch {
			case r >= 0x3040 && r <= 0x30ff || r >= 0x3400 && r <= 0x9fff: // no spaces between words: each is a word
				if unicode.IsLetter(r) || unicode.IsNumber(r) {
					out.WriteString(" " + string(r) + " ")
				} else {
					out.WriteByte(' ')
				}
			case r == '&' || unicode.IsLetter(r) || unicode.IsNumber(r):
				out.WriteRune(r)
			default:
				out.WriteByte(' ')
			}
		}
		out.WriteByte(' ')
	}
	return strings.Join(strings.Fields(out.String()), " ")
}

// token drops a word with digits (a reference, a date, a card), unless enough of it is a name.
func token(w string) string {
	digits, latin, ascii := false, 0, true
	for _, r := range w {
		digits = digits || unicode.IsDigit(r)
		if r >= 'a' && r <= 'z' {
			latin++
		}
		ascii = ascii && r < unicode.MaxASCII
	}
	if !digits {
		return w
	}
	if latin <= 3 && ascii {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return ' '
		}
		return r
	}, w)
}
