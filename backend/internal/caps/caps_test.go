package caps_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/caps"
	"github.com/Rombond/budgestify/backend/internal/money"
)

func eur(t *testing.T, m int64) money.Amount {
	t.Helper()
	a, err := money.New(m, "EUR")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// tree: home > {food > {groceries, restaurant}, pets}, leisure (root).
var tree = []caps.Category{
	{ID: "home"},
	{ID: "food", Parent: "home"},
	{ID: "groceries", Parent: "food"},
	{ID: "restaurant", Parent: "food"},
	{ID: "pets", Parent: "home"},
	{ID: "leisure"},
}

type row struct {
	ID               string
	Spent, Remaining int64
	Over             bool
}

func rows(r caps.Report) []row {
	var out []row
	for _, s := range r.Statuses {
		out = append(out, row{s.Category, s.Spent.Minor(), s.Remaining.Minor(), s.Over})
	}
	return out
}

func TestCheckRollsSpendingUpTheSubtree(t *testing.T) {
	r, err := caps.Check(tree,
		map[string]money.Amount{"home": eur(t, 100000), "food": eur(t, 78000), "groceries": eur(t, 50000)},
		map[string]money.Amount{"groceries": eur(t, 52000), "restaurant": eur(t, 20000), "food": eur(t, 1000), "pets": eur(t, 4533), "leisure": eur(t, 9999)},
	)
	if err != nil {
		t.Fatal(err)
	}
	want := []row{
		{"food", 73000, 5000, false},
		{"groceries", 52000, -2000, true},
		{"home", 77533, 22467, false},
	}
	if got := rows(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("statuses = %v, want %v", got, want)
	}
	if len(r.Alerts) != 0 {
		t.Fatalf("alerts = %v, want none", r.Alerts)
	}
}

func TestSpentEqualToCapIsNotOver(t *testing.T) {
	r, err := caps.Check(tree, map[string]money.Amount{"pets": eur(t, 5000)}, map[string]money.Amount{"pets": eur(t, 5000)})
	if err != nil {
		t.Fatal(err)
	}
	if got := rows(r); !reflect.DeepEqual(got, []row{{"pets", 5000, 0, false}}) {
		t.Fatalf("got %v", got)
	}
}

func TestCoherenceAlertCountsOnlyCappedChildren(t *testing.T) {
	r, err := caps.Check(tree,
		map[string]money.Amount{"home": eur(t, 80000), "food": eur(t, 78000), "pets": eur(t, 5000), "groceries": eur(t, 10000)},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	// home: food 780 + pets 50 = 830 > 800. food: groceries 100 ≤ 780 (restaurant uncapped).
	if len(r.Alerts) != 1 {
		t.Fatalf("alerts = %+v, want 1", r.Alerts)
	}
	a := r.Alerts[0]
	if a.Category != "home" || a.Cap.Minor() != 80000 || a.ChildrenCaps.Minor() != 83000 ||
		!reflect.DeepEqual(a.Children, []string{"food", "pets"}) {
		t.Fatalf("alert = %+v", a)
	}
	if got := rows(r); got[0].Spent != 0 || got[0].Remaining != 78000 {
		t.Fatalf("no spending: %v", got)
	}
}

func TestCheckRejectsBadInput(t *testing.T) {
	usd, _ := money.New(100, "USD")
	cases := map[string]struct {
		tree  []caps.Category
		caps  map[string]money.Amount
		spent map[string]money.Amount
	}{
		"unknown parent":     {[]caps.Category{{ID: "a", Parent: "x"}}, nil, nil},
		"cycle":              {[]caps.Category{{ID: "a", Parent: "b"}, {ID: "b", Parent: "a"}}, nil, nil},
		"duplicate":          {[]caps.Category{{ID: "a"}, {ID: "a"}}, nil, nil},
		"cap unknown":        {tree, map[string]money.Amount{"x": eur(t, 1)}, nil},
		"spent unknown":      {tree, nil, map[string]money.Amount{"x": eur(t, 1)}},
		"negative cap":       {tree, map[string]money.Amount{"home": eur(t, -1)}, nil},
		"currency mismatch":  {tree, map[string]money.Amount{"home": eur(t, 100)}, map[string]money.Amount{"pets": usd}},
		"child cap currency": {tree, map[string]money.Amount{"home": eur(t, 100), "pets": usd}, nil},
		"zero cap":           {tree, map[string]money.Amount{"home": {}}, nil},
		"zero spent":         {tree, nil, map[string]money.Amount{"pets": {}}},
		"negative spent":     {tree, map[string]money.Amount{"home": eur(t, 100)}, map[string]money.Amount{"pets": eur(t, -1)}},
	}
	for name, c := range cases {
		_, err := caps.Check(c.tree, c.caps, c.spent)
		if err == nil {
			t.Errorf("%s: want error", name)
		} else if !strings.ContainsAny(err.Error(), "\"") {
			t.Errorf("%s: error %q names no id", name, err)
		}
	}
}

func TestCoherenceAlertLooksThroughUncappedCategories(t *testing.T) {
	tr := []caps.Category{{ID: "g"}, {ID: "p", Parent: "g"}, {ID: "c", Parent: "p"}}
	r, err := caps.Check(tr, map[string]money.Amount{"g": eur(t, 300), "c": eur(t, 500)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Alerts) != 1 || r.Alerts[0].Category != "g" || !reflect.DeepEqual(r.Alerts[0].Children, []string{"c"}) {
		t.Fatalf("alerts = %+v", r.Alerts)
	}
}

func TestCoherenceAlertStopsAtNearestCap(t *testing.T) {
	// food (780) sits between home and groceries: groceries counts for food only.
	r, err := caps.Check(tree, map[string]money.Amount{"home": eur(t, 100000), "food": eur(t, 78000), "groceries": eur(t, 90000)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Alerts) != 1 || r.Alerts[0].Category != "food" || r.Alerts[0].ChildrenCaps.Minor() != 90000 {
		t.Fatalf("alerts = %+v", r.Alerts)
	}
}

func TestCheckErrorsAreDeterministic(t *testing.T) {
	usd, _ := money.New(1, "USD")
	spent := map[string]money.Amount{"groceries": usd, "restaurant": usd, "pets": usd, "food": usd}
	first := ""
	for range 20 {
		_, err := caps.Check(tree, map[string]money.Amount{"home": eur(t, 1)}, spent)
		if err == nil {
			t.Fatal("want error")
		}
		if first == "" {
			first = err.Error()
		} else if err.Error() != first {
			t.Fatalf("error changed: %q then %q", first, err)
		}
	}
}
