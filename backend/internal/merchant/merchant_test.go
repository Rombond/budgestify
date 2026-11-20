package merchant

import (
	"math/rand"
	"strings"
	"testing"
	"unicode"
)

// Descriptors are invented but shaped like the real ones (Canadian banks, a transfer service, Plaid-style).
var cases = []struct{ in, key, label string }{
	// a bank
	{"ACHAT PAR CARTE: COUCHE-TARD #1234 MONTREAL QC", "COUCHE TARD", "Couche Tard"},
	{"Paiement facture - HYDRO-QUEBEC", "HYDRO QUEBEC", "Hydro Quebec"},
	{"PAIEMENT PAR INTERAC IGA EXTRA MARCHE 8421 LAVAL QC", "IGA EXTRA MARCHE", "IGA Extra Marche"},
	{"Achat Interac - Pharmaprix 00412 Québec QC", "PHARMAPRIX QUEBEC", "Pharmaprix Quebec"},
	{"Café Gentilly Montréal", "CAFE GENTILLY", "Cafe Gentilly"},
	{"RETRAIT GAB 0098 SHERBROOKE QC", "GAB", "GAB"},
	{"Virement Interac - Jean Tremblay", "VIREMENT JEAN TREMBLAY", "Virement Jean Tremblay"},
	// a broker
	{"Purchase at TIM HORTONS #4521 MONTREAL QC", "AT TIM HORTONS", "At Tim Hortons"},
	{"Interac e-Transfer from John Doe", "ETRANSFER FROM JOHN DOE", "Etransfer From John Doe"},
	{"POS PURCHASE - IGA EXTRA #8421 LAVAL QC", "IGA EXTRA", "IGA Extra"},
	{"Direct deposit ACME CORP", "DIRECT DEPOSIT ACME CORP", "Direct Deposit Acme Corp"},
	// a transfer service
	{"Card transaction of 12.50 EUR issued by Boulangerie Paul PARIS", "BOULANGERIE PAUL", "Boulangerie Paul"},
	{"Card transaction of 4.00 CAD issued by SQ *BLUE BOTTLE COFFEE", "BLUE BOTTLE COFFEE", "Blue Bottle Coffee"},
	{"Sent money to Marie Dupont", "SENT MONEY TO MARIE", "Sent Money To Marie"},
	// Plaid-style processor strings
	{"SQ *BLUE BOTTLE COFFEE", "BLUE BOTTLE COFFEE", "Blue Bottle Coffee"},
	{"TST* LA PETITE BOUCHERIE", "LA PETITE BOUCHERIE", "La Petite Boucherie"},
	{"PAYPAL *NETFLIXCOM 4029357733", "NETFLIXCOM", "Netflixcom"},
	{"PP*SPOTIFY", "SPOTIFY", "Spotify"},
	{"AMZN Mktp CA*2K4RT0Y12", "AMAZON", "Amazon"},
	{"AMAZON.CA*RT5GH21 AMZN.CA/BILL ON", "AMAZON", "Amazon"},
	{"Amazon Prime*1H2J3K4L", "AMAZON PRIME", "Amazon Prime"},
	{"UBER *TRIP HELP.UBER.COM", "UBER TRIP HELP UBER", "Uber Trip Help Uber"},
	{"STM 0123 CARTE OPUS", "STM OPUS", "STM Opus"},
	{"SHELL C1234 TORONTO ON", "SHELL", "Shell"},
	{"APPLE STORE R123 MONTREAL", "APPLE STORE", "Apple Store"},
	// degenerate
	{"ACHAT", "ACHAT", "Achat"},
	{"POS DEBIT", "POS DEBIT", "POS Debit"},
	{"QC", "QC", "QC"},
	{"12345", "", ""},
	{"  ", "", ""},
}

func TestKeyAndLabel(t *testing.T) {
	for _, c := range cases {
		got := Key(c.in)
		if got != c.key {
			t.Errorf("Key(%q) = %q, want %q", c.in, got, c.key)
			continue
		}
		if l := Label(got); l != c.label {
			t.Errorf("Label(%q) = %q, want %q", got, l, c.label)
		}
	}
}

func TestSameShopSameKey(t *testing.T) {
	groups := [][]string{
		{"COUCHE-TARD #1234 MONTREAL QC", "Couche-Tard #88 LAVAL", "ACHAT PAR CARTE: Couche-Tard 5521"},
		{"IGA EXTRA 8421", "POS PURCHASE - iga extra #77 LAVAL QC"},
		{"SQ *BLUE BOTTLE COFFEE", "TST* Blue Bottle Coffee", "blue bottle coffee"},
		{"AMZN Mktp CA*AAAA1111", "AMAZON.CA*ZZZZ9999", "Amazon.com"},
		{"Café Olimpico", "CAFE OLIMPICO", "cafe  olimpico"},
	}
	for _, g := range groups {
		want := Key(g[0])
		for _, d := range g[1:] {
			if got := Key(d); got != want {
				t.Errorf("Key(%q) = %q, Key(%q) = %q: want the same", g[0], want, d, got)
			}
		}
	}
}

func TestDifferentShopsStayApart(t *testing.T) {
	for _, p := range [][2]string{{"IGA EXTRA", "METRO PLUS"}, {"Amazon Prime", "AMZN Mktp CA"}, {"SHELL", "PETRO CANADA"}} {
		if Key(p[0]) == Key(p[1]) {
			t.Errorf("%q and %q collapse to %q", p[0], p[1], Key(p[0]))
		}
	}
}

// vocabulary mixes every kind of word Key treats specially, so random descriptions exercise each rule.
var vocabulary = strings.Fields(`SQ TST PAYPAL PP SP AMZN AMAZON PRIME MKTP ACHAT PAIEMENT POS DEBIT INTERAC CARD TRANSACTION ISSUED BY
	OF E TRANSFER QC ON CA US MONTREAL LAVAL IGA METRO Couche-Tard Café Hydro-Québec #1234 8421 AB12CD34EF
	ref12345678 x A1 3M 7ELEVEN 12.50 EUR - * / ÉCOLE Ñandú Ça va`)

func randomDescription(r *rand.Rand) string {
	n := 1 + r.Intn(9)
	parts := make([]string, n)
	for i := range parts {
		parts[i] = vocabulary[r.Intn(len(vocabulary))]
	}
	sep := []string{" ", "*", " *", "-", ""}
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			b.WriteString(sep[r.Intn(len(sep))])
		}
		b.WriteString(p)
	}
	return b.String()
}

func TestKeyIsIdempotent(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	inputs := make([]string, 0, 20000+len(cases))
	for _, c := range cases {
		inputs = append(inputs, c.in)
	}
	for i := 0; i < 20000; i++ {
		inputs = append(inputs, randomDescription(r))
	}
	for _, in := range inputs {
		k := Key(in)
		if again := Key(k); again != k {
			t.Fatalf("Key(%q) = %q but Key of that = %q", in, k, again)
		}
	}
}

func TestKeyIgnoresCaseAndAccents(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for i := 0; i < 5000; i++ {
		in := randomDescription(r)
		k := Key(in)
		if got := Key(strings.ToLower(in)); got != k {
			t.Fatalf("case: Key(%q) = %q, lower gives %q", in, k, got)
		}
		if got := Key(strings.ToUpper(in)); got != k {
			t.Fatalf("case: Key(%q) = %q, upper gives %q", in, k, got)
		}
	}
	for _, p := range [][2]string{{"Café Crème", "Cafe Creme"}, {"ÉCOLE NOTRE-DAME", "ecole notre-dame"}, {"Ñandú", "Nandu"}} {
		if Key(p[0]) != Key(p[1]) {
			t.Errorf("Key(%q) = %q, Key(%q) = %q", p[0], Key(p[0]), p[1], Key(p[1]))
		}
	}
}

func TestKeyIsNeverEmptyWhenThereAreLetters(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for i := 0; i < 20000; i++ {
		in := randomDescription(r)
		if strings.IndexFunc(in, unicode.IsLetter) >= 0 && Key(in) == "" {
			t.Fatalf("Key(%q) is empty", in)
		}
	}
	if k := Key(strings.Repeat("ABCDEFGHIJ ", 40)); len([]rune(k)) > MaxKeyLen || k == "" {
		t.Fatalf("long key = %q", k)
	}
}
