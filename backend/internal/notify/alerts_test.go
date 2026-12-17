package notify

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

var allOn = Prefs{DueItems: true, CapOver: true, Coherence: true}

func keys(as []Alert) []string {
	out := []string{}
	for _, a := range as {
		out = append(out, a.Key)
	}
	return out
}

func TestComputeDueItemsAlertOnlyFreshDueAndOverdue(t *testing.T) {
	s := Snapshot{Today: "2026-11-19", Due: []DueItem{
		{ChargeID: "rent", ChargeName: "Rent", Date: "2026-11-18", GraceEnd: "2026-11-21", State: "due"},
		{ChargeID: "gym", Date: "2026-11-01", GraceEnd: "2026-11-15", State: "overdue"},
		{ChargeID: "old", Date: "2026-10-01", GraceEnd: "2026-10-04", State: "overdue"},  // stale
		{ChargeID: "late", Date: "2026-11-01", GraceEnd: "2026-11-30", State: "due"},     // due for 18 days
		{ChargeID: "paid", Date: "2026-11-18", GraceEnd: "2026-11-21", State: "matched"}, // settled
		{ChargeID: "skip", Date: "2026-11-18", GraceEnd: "2026-11-21", State: "skipped"},
		{ChargeID: "next", Date: "2026-11-25", GraceEnd: "2026-11-28", State: "upcoming"},
	}}
	got := Compute(s, allOn, nil)
	want := []string{"due_item_due|rent|2026-11-18", "due_item_overdue|gym|2026-11-01"}
	if !reflect.DeepEqual(keys(got), want) {
		t.Fatalf("keys = %v, want %v", keys(got), want)
	}
	if got[0].Params["name"] != "Rent" || got[0].Params["date"] != "2026-11-18" {
		t.Errorf("params = %v", got[0].Params)
	}
}

func TestComputeSkipsSentAlerts(t *testing.T) {
	s := Snapshot{Today: "2026-11-19", Due: []DueItem{{ChargeID: "rent", Date: "2026-11-18", GraceEnd: "2026-11-21", State: "due"}},
		Trees: []Tree{{Month: "2026-11", Over: []CapOver{{CategoryID: "food"}}}}}
	sent := map[string]bool{"due_item_due|rent|2026-11-18": true}
	if got := keys(Compute(s, allOn, sent)); !reflect.DeepEqual(got, []string{"cap_over|me|food|2026-11"}) {
		t.Fatalf("keys = %v", got)
	}
}

func TestComputeCapsPerTreeAndMonthAndCoherenceBySignature(t *testing.T) {
	s := Snapshot{Today: "2026-11-19", Trees: []Tree{
		{Month: "2026-11", Over: []CapOver{{CategoryID: "food", CategoryName: "Food"}}},
		{Household: "home", Month: "2026-11", Over: []CapOver{{CategoryID: "fun"}},
			Coherence: []Coherence{{CategoryID: "house", CategoryName: "House", Signature: "100:150"}}},
	}}
	got := Compute(s, allOn, nil)
	want := []string{"cap_over|home|fun|2026-11", "cap_over|me|food|2026-11", "coherence_alert|home|house|100:150"}
	if !reflect.DeepEqual(keys(got), want) {
		t.Fatalf("keys = %v, want %v", keys(got), want)
	}
	if got[1].Params["category"] != "Food" || got[2].Params["category"] != "House" {
		t.Errorf("params = %v %v", got[1].Params, got[2].Params)
	}
}

func TestComputeHonoursPrefsAndMutedHouseholds(t *testing.T) {
	s := Snapshot{Today: "2026-11-19",
		Due: []DueItem{
			{ChargeID: "mine", Date: "2026-11-18", GraceEnd: "2026-11-21", State: "due"},
			{ChargeID: "shared", Household: "home", Date: "2026-11-18", GraceEnd: "2026-11-21", State: "due"},
		},
		Trees: []Tree{
			{Month: "2026-11", Over: []CapOver{{CategoryID: "food"}}, Coherence: []Coherence{{CategoryID: "x", Signature: "1:2"}}},
			{Household: "home", Month: "2026-11", Over: []CapOver{{CategoryID: "fun"}}},
		}}
	muted := Prefs{DueItems: true, CapOver: true, Coherence: true, Muted: map[string]bool{"home": true}}
	if got := keys(Compute(s, muted, nil)); !reflect.DeepEqual(got,
		[]string{"cap_over|me|food|2026-11", "coherence_alert|me|x|1:2", "due_item_due|mine|2026-11-18"}) {
		t.Fatalf("muted household: %v", got)
	}
	if got := Compute(s, Prefs{}, nil); len(got) != 0 {
		t.Fatalf("all off: %v", keys(got))
	}
	if got := keys(Compute(s, Prefs{Coherence: true}, nil)); !reflect.DeepEqual(got, []string{"coherence_alert|me|x|1:2"}) {
		t.Fatalf("coherence only: %v", got)
	}
}

func TestComputeFreshDaysBoundary(t *testing.T) {
	s := Snapshot{Today: "2026-11-19", Due: []DueItem{
		{ChargeID: "edge", Date: "2026-11-12", GraceEnd: "2026-11-20", State: "due"},      // 7 days: sent
		{ChargeID: "stale", Date: "2026-11-11", GraceEnd: "2026-11-20", State: "due"},     // 8 days: not
		{ChargeID: "oedge", Date: "2026-11-01", GraceEnd: "2026-11-12", State: "overdue"}, // grace ended 7 days ago
		{ChargeID: "ostale", Date: "2026-11-01", GraceEnd: "2026-11-11", State: "overdue"},
	}}
	want := []string{"due_item_due|edge|2026-11-12", "due_item_overdue|oedge|2026-11-01"}
	if got := keys(Compute(s, allOn, nil)); !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
}

func TestCollapseAboveTheLimit(t *testing.T) {
	as := make([]Alert, MaxAlertsPerSweep)
	if got := Collapse(as, time.Unix(0, 0)); len(got) != MaxAlertsPerSweep {
		t.Fatalf("at the limit: %d alerts", len(got))
	}
	got := Collapse(append(as, Alert{}), time.Unix(0, 0))
	if len(got) != 1 || got[0].Kind != KindSummary || got[0].Params["count"] != "6" {
		t.Fatalf("over the limit: %+v", got)
	}
}

// TestComputeConnectionAlertsOncePerWaitingAccount: #142 — the connection keeps syncing while an account waits,
// so the day of its last sync moves on; a to_map alert keys on the accounts that wait, not on that day.
func TestComputeConnectionAlertsOncePerWaitingAccount(t *testing.T) {
	sent := map[string]bool{}
	var announced []string
	for _, day := range []string{"2026-11-19", "2026-11-20", "2026-11-21", "2026-11-22"} {
		s := Snapshot{Today: day, Banks: []Bank{{
			ConnectionID: "conn", Institution: "Example Credit Union", Cause: "to_map",
			Since: day, Waiting: []string{"card"}}}}
		for _, a := range Compute(s, Prefs{Connections: true}, sent) {
			sent[a.Key] = true
			announced = append(announced, a.Key)
		}
	}
	if len(announced) != 1 {
		t.Fatalf("the same waiting account announced %d times over four days: %v", len(announced), announced)
	}
	if strings.Contains(announced[0], "2026-11") {
		t.Errorf("the to_map key carries the day: %q", announced[0])
	}
	// a second account that waits is a new incident, whatever order the bank lists them in
	s := Snapshot{Today: "2026-11-23", Banks: []Bank{{
		ConnectionID: "conn", Institution: "Example Credit Union", Cause: "to_map",
		Since: "2026-11-23", Waiting: []string{"card", "savings"}}}}
	got := Compute(s, Prefs{Connections: true}, sent)
	if len(got) != 1 || got[0].Kind != KindConnectionMap {
		t.Fatalf("the second waiting account did not announce: %+v", got)
	}
	sent[got[0].Key] = true
	s.Banks[0].Waiting = []string{"savings", "card"} // same set, other order
	if again := Compute(s, Prefs{Connections: true}, sent); len(again) != 0 {
		t.Errorf("the order of the waiting ids changed the key: %v", keys(again))
	}
	// login_required and stale keep the day of the last sync in the key
	s = Snapshot{Today: "2026-11-19", Banks: []Bank{
		{ConnectionID: "conn", Institution: "Example Credit Union", Cause: "login_required", Since: "2026-11-18"},
		{ConnectionID: "conn2", Institution: "Example Credit Union", Cause: "stale", Since: "2026-11-16"}}}
	got = Compute(s, Prefs{Connections: true}, nil)
	if len(got) != 2 {
		t.Fatalf("login and stale did not announce: %v", keys(got))
	}
	for _, a := range got {
		if a.Kind != KindConnection {
			t.Errorf("%s has the wrong kind %s", a.Key, a.Kind)
			continue
		}
		switch {
		case strings.Contains(a.Key, "login_required"):
			if !strings.Contains(a.Key, "2026-11-18") {
				t.Errorf("the login_required key lost the day: %s", a.Key)
			}
		case strings.Contains(a.Key, "stale"):
			if !strings.Contains(a.Key, "2026-11-16") {
				t.Errorf("the stale key lost the day: %s", a.Key)
			}
		default:
			t.Errorf("unexpected alert %s", a.Key)
		}
	}
}
