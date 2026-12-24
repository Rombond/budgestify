package matching

import "testing"

func TestNamedAccount(t *testing.T) {
	for desc, want := range map[string]string{
		"Transfer - EnLigne - Internet /to 023418 PCA":   "023418",
		"Transfer - EnLigne - Internet /from 012492 PCA": "012492",
		"Virement - EnLigne - Internet /à 023418 EOP":    "023418",
		"Virement /de 023418":                            "023418",
		"Interac e-Transfer to /Somebody/":               "",
		"Payment to 1234":                                "", // too short to be an account
		"from 023418 to 012492":                          "", // which one is the other side?
		"PAIEMENT CAISSE":                                "",
	} {
		if got := NamedAccount(desc); got != want {
			t.Errorf("NamedAccount(%q) = %q, want %q", desc, got, want)
		}
	}
}

func TestNumberFits(t *testing.T) {
	for _, c := range []struct {
		number, mask string
		want         bool
	}{
		{"023418", "4183", true}, // with a check digit
		{"023418", "3418", true},
		{"012492", "4183", false},
		{"023418", "418", false},
		{"023418", "", false},
	} {
		if got := NumberFits(c.number, c.mask); got != c.want {
			t.Errorf("NumberFits(%q, %q) = %v", c.number, c.mask, got)
		}
	}
}
