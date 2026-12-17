package api_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/notify"
)

// fakeSender records pushes; endpoints in gone answer like a push service that dropped them.
type fakeSender struct {
	mu   sync.Mutex
	sent []notify.Message
	gone map[string]bool
	fail map[string]bool // answers with a transient error
}

func (f *fakeSender) Send(_ context.Context, m notify.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.gone[m.Endpoint] {
		return notify.ErrGone
	}
	if f.fail[m.Endpoint] {
		return errors.New("push service down")
	}
	f.sent = append(f.sent, m)
	return nil
}

// take returns the payload kinds and tags sent since the last take.
func (f *fakeSender) take(t *testing.T) []string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for _, m := range f.sent {
		var p map[string]any
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprint(p["kind"], " ", p["params"].(map[string]any)["name"], p["params"].(map[string]any)["category"]))
	}
	f.sent = nil
	sort.Strings(out)
	return out
}

func pushSub(endpoint string) map[string]any {
	k, _ := notify.GenerateVAPIDKeys()
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	return map[string]any{"endpoint": endpoint, "locale": "fr",
		"keys": map[string]any{"p256dh": k.Public, "auth": base64.RawURLEncoding.EncodeToString(auth)}}
}

func TestPushSubscriptionsAndTestNotificationOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1/notifications"
	r := e.do(ann, "GET", v1+"/vapid-public-key", nil)
	e.expect(r, 200, "")
	if k, _ := base64.RawURLEncoding.DecodeString(r.body["publicKey"].(string)); len(k) != 65 {
		t.Fatalf("public key = %v", r.body)
	}
	for _, bad := range []string{"http://fcm.googleapis.com/x",
		"https://127.0.0.1/x", "https://localhost/x", "https://[::1]/x", "https://[::ffff:127.0.0.1]/x", "ftp://fcm.googleapis.com/x",
		"https://intranet/x", "https://user:pw@fcm.googleapis.com/x", "https://push.example.com/x", "https://evilfcm.googleapis.com.example/x"} {
		e.expect(e.do(ann, "POST", v1+"/subscriptions", pushSub(bad)), 400, "bad_request")
	}
	badKeys := pushSub("https://fcm.googleapis.com/fcm/send/a")
	badKeys["keys"].(map[string]any)["auth"] = "short"
	e.expect(e.do(ann, "POST", v1+"/subscriptions", badKeys), 400, "bad_request")

	for i := range notify.MaxSubscriptions {
		e.expect(e.do(ann, "POST", v1+"/subscriptions", pushSub(fmt.Sprintf("https://fcm.googleapis.com/fcm/send/%d", i))), 204, "")
	}
	e.expect(e.do(ann, "POST", v1+"/subscriptions", pushSub("https://fcm.googleapis.com/fcm/send/extra")), 409, "too_many_items")
	e.expect(e.do(ann, "POST", v1+"/subscriptions", pushSub("https://fcm.googleapis.com/fcm/send/0")), 204, "") // refresh
	e.expect(e.do(ann, "DELETE", v1+"/subscriptions", map[string]any{"endpoint": "https://fcm.googleapis.com/fcm/send/1"}), 204, "")
	// bob cannot drop ann's browser
	e.expect(e.do(bob, "DELETE", v1+"/subscriptions", map[string]any{"endpoint": "https://fcm.googleapis.com/fcm/send/2"}), 204, "")

	e.push.gone["https://fcm.googleapis.com/fcm/send/3"] = true
	r = e.do(ann, "POST", v1+"/test", nil)
	e.expect(r, 200, "")
	if r.body["sent"] != float64(18) {
		t.Fatalf("test sent = %v", r.body)
	}
	if got := e.push.take(t); len(got) != 18 || got[0] != "test <nil> <nil>" {
		t.Fatalf("payloads = %v", got)
	}
	e.expect(e.do(ann, "POST", v1+"/test", nil), 429, "rate_limited")
	e.clock.advance(notify.TestEvery)
	r = e.do(ann, "POST", v1+"/test", nil) // the gone one was deleted
	if r.body["sent"] != float64(18) || len(e.push.take(t)) != 18 {
		t.Fatalf("after gone: %v", r.body)
	}
	r = e.do(bob, "POST", v1+"/test", nil)
	if r.body["sent"] != float64(0) {
		t.Fatalf("bob sent = %v", r.body)
	}
	e.expect(e.do(e.client(), "POST", v1+"/test", nil), 401, "unauthorized")
}

func TestNotificationPreferencesOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	r := e.do(ann, "GET", v1+"/notifications/preferences", nil)
	e.expect(r, 200, "")
	if r.body["dueItems"] != true || r.body["capOver"] != true || r.body["coherence"] != true || len(r.body["mutedHouseholdIds"].([]any)) != 0 {
		t.Fatalf("defaults = %v", r.body)
	}
	hh := e.do(ann, "POST", v1+"/households", map[string]any{"name": "Home", "referenceCurrency": "EUR"}).body["id"].(string)
	prefs := map[string]any{"dueItems": false, "capOver": true, "coherence": false, "mutedHouseholdIds": []string{hh, hh}}
	// another User's Household is dropped, revealing nothing
	if r = e.do(bob, "PUT", v1+"/notifications/preferences", prefs); r.status != 200 || len(r.body["mutedHouseholdIds"].([]any)) != 0 {
		t.Fatalf("bob muting ann's household = %v", r.body)
	}
	r = e.do(ann, "PUT", v1+"/notifications/preferences", prefs)
	e.expect(r, 200, "")
	if r.body["dueItems"] != false || r.body["coherence"] != false || fmt.Sprint(r.body["mutedHouseholdIds"]) != "["+hh+"]" {
		t.Fatalf("stored = %v", r.body)
	}
	if r = e.do(ann, "GET", v1+"/notifications/preferences", nil); r.body["capOver"] != true || r.body["dueItems"] != false {
		t.Fatalf("read back = %v", r.body)
	}
}

// TestAlertSweepSendsEachAlertOnce: today is 2026-11-18.
func TestAlertSweepSendsEachAlertOnce(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	ctx := context.Background()
	hh := e.do(ann, "POST", v1+"/households", map[string]any{"name": "Home", "referenceCurrency": "EUR"}).body["id"].(string)
	joint := e.do(ann, "POST", v1+"/accounts", map[string]any{"householdId": hh, "name": "Joint", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")}).body["id"].(string)
	mine := e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")}).body["id"].(string)
	monthly := func(start string) map[string]any { return map[string]any{"every": 1, "unit": "month", "start": start} }
	e.expect(e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": "Rent", "amount": eurJSON("-90000"),
		"accountId": mine, "schedule": monthly("2026-09-17")}), 201, "") // 11-17 due, 10-17 stale overdue
	e.expect(e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": "Gym", "amount": eurJSON("-3000"),
		"accountId": mine, "graceDays": 0, "schedule": monthly("2026-09-14")}), 201, "") // 11-14 overdue
	e.expect(e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": "Netflix", "amount": eurJSON("-1500"),
		"accountId": joint, "schedule": monthly("2026-09-18")}), 201, "") // Shared, due today
	food := e.do(ann, "POST", v1+"/categories", map[string]any{"name": "Treats", "kind": "expense"}).body["id"].(string)
	e.expect(e.do(ann, "PUT", v1+"/budget/caps/"+food, map[string]any{"amount": eurJSON("1000")}), 200, "")

	// no subscription: nothing is computed or recorded
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	e.expect(e.do(ann, "POST", v1+"/notifications/subscriptions", pushSub("https://fcm.googleapis.com/fcm/send/a")), 204, "")
	e.expect(e.do(ann, "PUT", v1+"/notifications/preferences", map[string]any{"dueItems": true, "capOver": true,
		"coherence": true, "mutedHouseholdIds": []string{hh}}), 200, "")
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	want := "[due_item_due Rent<nil> due_item_overdue Gym<nil>]"
	if got := fmt.Sprint(e.push.take(t)); got != want {
		t.Fatalf("first sweep = %s, want %s", got, want)
	}

	e.expect(e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": mine, "amount": eurJSON("-2500"),
		"date": "2026-11-18", "categoryId": food}), 201, "")
	e.expect(e.do(ann, "PUT", v1+"/notifications/preferences", map[string]any{"dueItems": true, "capOver": true,
		"coherence": true, "mutedHouseholdIds": []string{}}), 200, "")
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	want = "[cap_over <nil>Treats due_item_due Netflix<nil>]"
	if got := fmt.Sprint(e.push.take(t)); got != want {
		t.Fatalf("second sweep = %s, want %s", got, want)
	}
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.push.take(t); len(got) != 0 {
		t.Fatalf("third sweep resent %v", got)
	}
}

// sentTo lists the endpoints pushed since the last take, with each payload kind and name.
func (f *fakeSender) sentTo(t *testing.T) []string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for _, m := range f.sent {
		var p map[string]any
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprint(m.Endpoint[len("https://fcm.googleapis.com/fcm/send/"):], " ", p["kind"], " ", p["params"].(map[string]any)["name"]))
	}
	f.sent = nil
	sort.Strings(out)
	return out
}

func TestPushEndpointMoveRulesAndLogout(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1/notifications"
	shared := pushSub("https://fcm.googleapis.com/fcm/send/shared-device")
	e.expect(e.do(ann, "POST", v1+"/subscriptions", shared), 204, "")
	// refreshing an endpoint one does not own never creates or moves it
	refresh := func(sub map[string]any) map[string]any {
		out := map[string]any{"refreshOnly": true}
		for k, v := range sub {
			out[k] = v
		}
		return out
	}
	e.expect(e.do(bob, "POST", v1+"/subscriptions", refresh(shared)), 404, "not_found")
	e.expect(e.do(bob, "POST", v1+"/subscriptions", refresh(pushSub("https://fcm.googleapis.com/fcm/send/new"))), 404, "not_found")
	e.expect(e.do(ann, "POST", v1+"/subscriptions", refresh(shared)), 204, "")
	// another User takes the endpoint only with the same keys (the same browser)
	other := pushSub("https://fcm.googleapis.com/fcm/send/shared-device")
	e.expect(e.do(bob, "POST", v1+"/subscriptions", other), 409, "conflict")
	e.expect(e.do(bob, "POST", v1+"/subscriptions", shared), 204, "")
	if r := e.do(ann, "POST", v1+"/test", nil); r.body["sent"] != float64(0) {
		t.Fatalf("ann still owns it: %v", r.body)
	}
	if r := e.do(bob, "POST", v1+"/test", nil); r.body["sent"] != float64(1) {
		t.Fatalf("bob = %v", r.body)
	}
	// a replaced session (logging in again) or an expired one keeps the subscription
	e.expect(e.do(bob, "POST", "/api/v1/auth/login", map[string]any{"login": "bob", "password": "correct horse"}), 200, "")
	e.clock.advance(15 * 24 * time.Hour)
	e.expect(e.do(bob, "POST", v1+"/test", nil), 401, "unauthorized")
	if err := e.notify.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.expect(e.do(bob, "POST", "/api/v1/auth/login", map[string]any{"login": "bob", "password": "correct horse"}), 200, "")
	if r := e.do(bob, "POST", v1+"/test", nil); r.body["sent"] != float64(1) {
		t.Fatalf("after expiry = %v", r.body)
	}
	// re-binding it to this session makes the next logout drop it
	e.expect(e.do(bob, "POST", v1+"/subscriptions", shared), 204, "")
	// logging out ends the session and its subscriptions
	e.expect(e.do(bob, "POST", "/api/v1/auth/logout", nil), 204, "")
	e.expect(e.do(bob, "POST", "/api/v1/auth/login", map[string]any{"login": "bob", "password": "correct horse"}), 200, "")
	e.clock.advance(notify.TestEvery)
	if r := e.do(bob, "POST", v1+"/test", nil); r.body["sent"] != float64(0) {
		t.Fatalf("after logout = %v", r.body)
	}
}

// TestAlertSweepFollowsVisibilityAndDropsDeadSubscriptions: today is 2026-11-18.
func TestAlertSweepFollowsVisibilityAndDropsDeadSubscriptions(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	ctx := context.Background()
	hh := e.do(ann, "POST", v1+"/households", map[string]any{"name": "Home", "referenceCurrency": "EUR"}).body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/households/"+hh+"/invitations", map[string]any{"login": "bob"}), 202, "")
	inv := e.do(bob, "GET", v1+"/me/household-invitations", nil).list[0].(map[string]any)["id"].(string)
	e.expect(e.do(bob, "POST", v1+"/me/household-invitations/"+inv+"/accept", nil), 200, "")
	bobID := e.do(bob, "GET", v1+"/me", nil).body["id"].(string)
	joint := e.do(ann, "POST", v1+"/accounts", map[string]any{"householdId": hh, "name": "Joint", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")}).body["id"].(string)
	mine := e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")}).body["id"].(string)
	charge := func(name, account, start string) {
		e.expect(e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": name, "amount": eurJSON("-1000"),
			"accountId": account, "schedule": map[string]any{"every": 1, "unit": "month", "start": start}}), 201, "")
	}
	charge("Netflix", joint, "2026-09-18")
	charge("Gym", mine, "2026-09-18")
	e.expect(e.do(ann, "POST", v1+"/notifications/subscriptions", pushSub("https://fcm.googleapis.com/fcm/send/ann")), 204, "")
	e.expect(e.do(bob, "POST", v1+"/notifications/subscriptions", pushSub("https://fcm.googleapis.com/fcm/send/bob")), 204, "")
	e.expect(e.do(bob, "PUT", v1+"/notifications/preferences", map[string]any{"dueItems": true, "capOver": true,
		"coherence": true, "mutedHouseholdIds": []string{}}), 200, "")
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(e.push.sentTo(t)); got != "[ann due_item_due Gym ann due_item_due Netflix bob due_item_due Netflix]" {
		t.Fatalf("first sweep = %s", got)
	}

	// bob mutes Home then leaves it: his preferences forget it, and its new Due items no longer reach him
	e.expect(e.do(bob, "PUT", v1+"/notifications/preferences", map[string]any{"dueItems": true, "capOver": true,
		"coherence": true, "mutedHouseholdIds": []string{hh}}), 200, "")
	e.expect(e.do(bob, "DELETE", v1+"/households/"+hh+"/members/"+bobID, nil), 204, "")
	if r := e.do(bob, "GET", v1+"/notifications/preferences", nil); len(r.body["mutedHouseholdIds"].([]any)) != 0 {
		t.Fatalf("prefs after leaving = %v", r.body)
	}
	charge("Water", joint, "2026-09-17")
	e.push.fail = map[string]bool{"https://fcm.googleapis.com/fcm/send/ann": true}
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.push.sentTo(t); len(got) != 0 {
		t.Fatalf("after leaving = %v", got)
	}
	// ann's browser keeps failing: dropped after 5 consecutive failures and a day without success
	for i := range 5 {
		e.clock.advance(notify.TestEvery)
		if r := e.do(ann, "POST", v1+"/notifications/test", nil); r.body["sent"] != float64(0) {
			t.Fatalf("test %d = %v", i, r.body)
		}
	}
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	e.push.fail = nil
	e.clock.advance(notify.TestEvery)
	if r := e.do(ann, "POST", v1+"/notifications/test", nil); r.body["sent"] != float64(1) {
		t.Fatalf("failing for under a day must be kept: %v", r.body)
	}
	e.push.fail = map[string]bool{"https://fcm.googleapis.com/fcm/send/ann": true}
	for range 5 {
		e.clock.advance(notify.TestEvery)
		e.do(ann, "POST", v1+"/notifications/test", nil)
	}
	e.clock.advance(25 * time.Hour)
	e.expect(e.do(ann, "POST", "/api/v1/auth/login", map[string]any{"login": "ann", "password": "correct horse"}), 200, "")
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	e.push.fail = nil
	e.clock.advance(notify.TestEvery)
	if r := e.do(ann, "POST", v1+"/notifications/test", nil); r.body["sent"] != float64(0) {
		t.Fatalf("failing browser kept: %v", r.body)
	}
	// a browser the push service reports gone during a sweep is deleted
	e.push.gone["https://fcm.googleapis.com/fcm/send/bob"] = true
	charge("Rent", mine, "2026-09-16")
	e.expect(e.do(bob, "POST", v1+"/accounts", map[string]any{"name": "B", "type": "checking", "currency": "EUR",
		"openingBalance": eurJSON("0")}), 201, "")
	bobAcct := e.do(bob, "GET", v1+"/accounts", nil).list[0].(map[string]any)["id"].(string)
	e.expect(e.do(bob, "POST", v1+"/recurring-charges", map[string]any{"name": "Phone", "amount": eurJSON("-1000"),
		"accountId": bobAcct, "schedule": map[string]any{"every": 1, "unit": "month", "start": "2026-09-18"}}), 201, "")
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	delete(e.push.gone, "https://fcm.googleapis.com/fcm/send/bob")
	if r := e.do(bob, "POST", v1+"/notifications/test", nil); r.body["sent"] != float64(0) {
		t.Fatalf("gone browser kept: %v", r.body)
	}
}

func TestAlertSweepCollapsesManyAlertsIntoASummary(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	mine := e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")}).body["id"].(string)
	for i := range notify.MaxAlertsPerSweep + 1 {
		e.expect(e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": fmt.Sprint("c", i), "amount": eurJSON("-1000"),
			"accountId": mine, "schedule": map[string]any{"every": 1, "unit": "month", "start": "2026-09-18"}}), 201, "")
	}
	e.expect(e.do(ann, "POST", v1+"/notifications/subscriptions", pushSub("https://fcm.googleapis.com/fcm/send/a")), 204, "")
	if err := e.notify.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(e.push.sentTo(t)); got != "[a summary <nil>]" {
		t.Fatalf("sweep = %s", got)
	}
}

// A seeded category nobody renamed is named in the language of the recipient's device; a renamed one keeps its name.
func TestCapAlertNamesSeededCategoriesInTheRecipientsLanguage(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	ctx := context.Background()
	mine := e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")}).body["id"].(string)
	var food string
	for _, c := range e.do(ann, "GET", v1+"/categories", nil).list {
		if c.(map[string]any)["key"] == "food" {
			food = c.(map[string]any)["id"].(string)
		}
	}
	e.expect(e.do(ann, "PUT", v1+"/budget/caps/"+food, map[string]any{"amount": eurJSON("1000")}), 200, "")
	e.expect(e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": mine, "amount": eurJSON("-2500"),
		"date": "2026-11-18", "categoryId": food}), 201, "")
	e.expect(e.do(ann, "POST", v1+"/notifications/subscriptions", pushSub("https://fcm.googleapis.com/fcm/send/a")), 204, "")
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(e.push.take(t)); !strings.Contains(got, "Alimentation") {
		t.Fatalf("sweep = %s, want the French seed name", got)
	}
}

// The clock is at noon UTC, 9 pm in Tokyo: a Household there is left alone until its morning, and the alert is not
// lost meanwhile.
func TestAlertsWaitForTheMorningOfTheirHousehold(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	ctx := context.Background()
	home := map[string]any{"name": "Home", "referenceCurrency": "EUR", "timezone": "Asia/Tokyo"}
	hh := e.do(ann, "POST", v1+"/households", home).body["id"].(string)
	joint := e.do(ann, "POST", v1+"/accounts", map[string]any{"householdId": hh, "name": "Joint", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")}).body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": "Rent", "amount": eurJSON("-90000"),
		"accountId": joint, "schedule": map[string]any{"every": 1, "unit": "month", "start": "2026-11-18"}}), 201, "")
	e.expect(e.do(ann, "POST", v1+"/notifications/subscriptions", pushSub("https://fcm.googleapis.com/fcm/send/a")), 204, "")
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.push.take(t); len(got) != 0 {
		t.Fatalf("alerted at 9 pm: %v", got)
	}
	home["timezone"] = "Europe/Paris" // 1 pm
	e.expect(e.do(ann, "PUT", v1+"/households/"+hh, home), 200, "")
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(e.push.take(t)); got != "[due_item_due Rent<nil>]" {
		t.Fatalf("in the daytime = %s", got)
	}
}

// TestAlertSweepAnnouncesANewBankAccountOnce: #142 — a connection that keeps syncing while an account waits must
// announce that account once, not every day the day of its last sync moves on.
func TestAlertSweepAnnouncesANewBankAccountOnce(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	ctx := context.Background()

	e.bank.AddItem("public-ok", "item-1", "Example Credit Union",
		connector.Account{ID: "chq", Name: "Everyday", Mask: "0001", Type: "depository", Subtype: "checking", Currency: "CAD"})
	e.expect(e.do(ann, "POST", v1+"/notifications/subscriptions", pushSub("https://fcm.googleapis.com/fcm/send/a")), 204, "")
	r := e.do(ann, "POST", v1+"/connections", map[string]any{"publicToken": "public-ok"})
	e.expect(r, 201, "")
	conn := r.body["id"].(string)
	e.expect(e.do(ann, "PUT", v1+"/connections/"+conn+"/accounts", map[string]any{"mappings": []any{
		map[string]any{"externalId": "chq", "newAccount": map[string]any{}}}}), 200, "")
	sync := func() {
		e.clock.advance(2 * time.Minute)
		e.expect(e.do(ann, "POST", v1+"/connections/"+conn+"/sync", nil), 200, "")
	}
	sync() // the connection has synced: an account that appears later will not stop it (ADR 0008 addendum)

	// the bank adds an account: ann is told once
	e.bank.AddAccount("item-1", connector.Account{ID: "card", Name: "Rewards Card", Mask: "0002", Type: "credit", Subtype: "credit card", Currency: "CAD"})
	sync() // the connection reads the new account: it waits to be mapped
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := bankAlerts(t, e); len(got) != 1 || got[0] != "Example Credit Union" {
		t.Fatalf("first sweep = %v", got)
	}

	// four days of periodic syncs move the day of the last sync on; the waiting account is not announced again
	for day := 2; day <= 4; day++ {
		e.clock.advance(24 * time.Hour)
		sync() // the connection keeps syncing (ADR 0008 addendum); the account still waits
		if err := e.notify.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if got := bankAlerts(t, e); len(got) != 0 {
			t.Fatalf("day %d announced the waiting account again: %v", day, got)
		}
	}

	// a second account at the bank is a new incident
	e.bank.AddAccount("item-1", connector.Account{ID: "savings", Name: "Savings", Type: "depository", Subtype: "savings", Currency: "CAD"})
	e.clock.advance(24 * time.Hour)
	sync()
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := bankAlerts(t, e); len(got) != 1 || got[0] != "Example Credit Union" {
		t.Fatalf("the second waiting account did not announce: %v", got)
	}
}

// bankAlerts lists the banks of the connection alerts pushed since the last call.
func bankAlerts(t *testing.T, e *env) []string {
	t.Helper()
	e.push.mu.Lock()
	defer e.push.mu.Unlock()
	out := []string{}
	for _, m := range e.push.sent {
		var p struct {
			Kind   string            `json:"kind"`
			Params map[string]string `json:"params"`
		}
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(p.Kind, "connection_attention") {
			out = append(out, p.Params["bank"])
		}
	}
	e.push.sent = nil
	sort.Strings(out)
	return out
}
