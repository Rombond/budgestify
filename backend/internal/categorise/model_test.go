package categorise

import "testing"

// The expected values are fastText's own on the same file (tools/categoriser).
func TestReadSeveralCountries(t *testing.T) {
	for text, want := range map[string]string{
		"CARTE 12/11 CARREFOUR CITY 3 LYON CB*4821": "groceries",
		"RETRAIT DAB 04/03 PARIS 11":                "cash",
		"Geldautomat Sparkasse Köln":                "cash",
		"スターバックス コーヒー 渋谷店":                          "restaurants",
		"沃尔玛超市 上海":                                  "groceries",
		"SHELL OIL 57444 HOUSTON TX":                "fuel",
		"PHARMAPRIX #0026 LAVAL QC":                 "health",
	} {
		if g := Read(text); g.Label != want || g.P < MinGuess {
			t.Errorf("%s: %+v, want %s", text, g, want)
		}
	}
	if g := Read("Tim Hortons"); g.Sub != "restaurants/cafe" || g.SubP < SureSub {
		t.Errorf("subcategory: %+v", g)
	}
	if g := Read("12345 *** 06/11"); g != (Guess{}) {
		t.Errorf("nothing to read: %+v", g)
	}
}

func TestReadModelRefusesACutFile(t *testing.T) {
	for _, n := range []int{0, 7, 100, 5000, len(modelFile) / 2, len(modelFile) - 1} {
		if _, err := readModel(modelFile[:n]); err == nil {
			t.Errorf("%d bytes read as a model", n)
		}
	}
}
