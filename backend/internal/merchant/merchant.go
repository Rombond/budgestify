// Package merchant normalises a Transaction's description into a Merchant key (ADR 0016): the same shop gives the
// same key whatever the bank's wording (processor prefixes, store numbers, city and province, card verbs). Pure:
// no clock, no I/O. Key is idempotent, so a stored key can be fed back to it.
package merchant

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Version identifies the normalisation rules. Raise it whenever Key can return something different for the same
// description: stored keys are then recomputed in the background.
const Version = 1

// MaxKeyLen is the longest key, in runes (the width of the indexed column).
const MaxKeyLen = 191

const maxTokens = 4

// processors are payment-processor prefixes ("SQ *", "TST*", "PAYPAL *", "PP*", "SP ") dropped at the start.
var processors = set("SQ", "TST", "PAYPAL", "PP", "SP")

// verbs are the words banks add to a card or transfer line, dropped anywhere.
var verbs = set("ACHAT", "ACHATS", "PAIEMENT", "PAYMENT", "PURCHASE", "PREAUTH", "PREAUTORISE", "POS", "DEBIT",
	"RETRAIT", "WITHDRAWAL", "INTERAC", "PAR", "CARTE", "CARD", "FACTURE", "BILL", "SUR")

// places are trailing provinces, countries and big cities, dropped from the end (never the only word).
var places = set("QC", "ON", "BC", "AB", "MB", "NB", "NS", "NL", "PE", "PEI", "SK", "YT", "NT", "NU",
	"CA", "CAN", "US", "USA", "FR", "GB", "UK", "MONTREAL", "MTL", "LAVAL", "LONGUEUIL", "GATINEAU", "SHERBROOKE",
	"TORONTO", "OTTAWA", "VANCOUVER", "CALGARY", "EDMONTON", "PARIS", "LONDON")

// alias rewrites a word to its usual spelling.
var alias = map[string]string{"AMZN": "AMAZON", "AMZ": "AMAZON", "AMAZONCA": "AMAZON", "AMAZONCOM": "AMAZON"}

func set(words ...string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

// Key is the Merchant key of a description: upper-case, accents folded, at most 4 words, "" when the description
// has no letter. A description with letters never gives an empty key. Key(Key(x)) == Key(x).
func Key(description string) string {
	all := tokens(description)
	if len(all) == 0 {
		return ""
	}
	t := all

	// a transfer service: "Card transaction of 12.50 EUR issued by SHOP" -> SHOP
	if len(t) >= 2 && t[0] == "CARD" && t[1] == "TRANSACTION" {
		for i := 2; i+1 < len(t); i++ {
			if t[i] == "ISSUED" && t[i+1] == "BY" && i+2 < len(t) {
				t = t[i+2:]
				break
			}
		}
	}
	for i, w := range t {
		if a, ok := alias[w]; ok {
			t[i] = a
		}
	}
	t = keep(t, func(w string) bool { return !verbs[w] })
	t = keep(t, func(w string) bool { return !referenceLike(w) })
	t = mergeETransfer(t)
	for len(t) > 1 && processors[t[0]] {
		t = t[1:]
	}
	if len(t) > 0 && t[0] == "AMAZON" {
		t = t[:1]
		if contains(all, "PRIME") {
			t = []string{"AMAZON", "PRIME"}
		}
	}
	if len(t) > maxTokens {
		t = t[:maxTokens]
	}
	for len(t) > 1 && utf8.RuneCountInString(strings.Join(t, " ")) > MaxKeyLen {
		t = t[:len(t)-1]
	}
	// QUEBEC is a place only after a name of its own ("HYDRO QUEBEC" is a shop)
	for len(t) > 1 && (places[t[len(t)-1]] || (t[len(t)-1] == "QUEBEC" && len(t) > 2)) {
		t = t[:len(t)-1]
	}
	if len(t) == 0 {
		t = fallback(all)
	}
	key := strings.Join(t, " ")
	if utf8.RuneCountInString(key) > MaxKeyLen {
		key = string([]rune(key)[:MaxKeyLen])
	}
	return key
}

// KeyFor is the Merchant key of a line: the Connector's merchant name when it gave one that has a key, the
// description's otherwise.
func KeyFor(description, merchantName string) string {
	if k := Key(merchantName); k != "" {
		return k
	}
	return Key(description)
}

// fallback keeps the words with a letter when every word was filtered away ("ACHAT", "POS"), so a description
// with letters always has a key.
func fallback(all []string) []string {
	out := keep(all, func(w string) bool { return strings.IndexFunc(w, unicode.IsLetter) >= 0 })
	if len(out) > maxTokens {
		out = out[:maxTokens]
	}
	return out
}

// tokens folds accents, upper-cases and splits on anything that is not a letter or digit.
func tokens(s string) []string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return strings.FieldsFunc(b.String(), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// referenceLike: a store number, a date or a reference code (half or more digits, or a long word with a digit).
func referenceLike(w string) bool {
	digits, n := 0, 0
	for _, r := range w {
		n++
		if unicode.IsDigit(r) {
			digits++
		}
	}
	return digits*2 >= n || (n >= 8 && digits > 0)
}

// mergeETransfer turns "E TRANSFER" (Interac e-Transfer) into one word.
func mergeETransfer(t []string) []string {
	out := make([]string, 0, len(t))
	for i := 0; i < len(t); i++ {
		if t[i] == "E" && i+1 < len(t) && t[i+1] == "TRANSFER" {
			out = append(out, "ETRANSFER")
			i++
			continue
		}
		out = append(out, t[i])
	}
	return out
}

func keep(t []string, ok func(string) bool) []string {
	out := make([]string, 0, len(t))
	for _, w := range t {
		if ok(w) {
			out = append(out, w)
		}
	}
	return out
}

func contains(t []string, w string) bool {
	for _, x := range t {
		if x == w {
			return true
		}
	}
	return false
}

// lower words stay lower-case inside a label ("Les Aliments de la Ferme").
var lower = set("DE", "DU", "DES", "LA", "LE", "LES", "ET", "THE", "OF", "AND", "AU", "AUX", "EN", "D", "L")

// acronyms stay upper-case in a label.
var acronyms = set("IGA", "STM", "SAQ", "RBC", "BMO", "TD", "CIBC", "GAB", "POS", "QC", "LCBO", "IKEA", "UPS", "ATM")

// Label is a key written for people: words capitalised, known acronyms kept upper-case (IGA, STM, SAQ).
func Label(key string) string {
	words := strings.Fields(key)
	for i, w := range words {
		r := []rune(w)
		switch {
		case i > 0 && lower[w]:
			words[i] = strings.ToLower(w)
		case acronyms[w]:
			words[i] = w
		default:
			words[i] = string(r[:1]) + strings.ToLower(string(r[1:]))
		}
	}
	return strings.Join(words, " ")
}
