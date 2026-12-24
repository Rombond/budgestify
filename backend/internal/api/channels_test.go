package api_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/notify"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// fakeChannels records deliveries by target; a target in fail answers with that error.
type fakeChannels struct {
	mu   sync.Mutex
	sent []string
	fail map[string]error // keyed by topic, chat id or device token
	last notify.Notice
	tok  map[string]string // the secret each target was reached with
}

func (f *fakeChannels) record(kind, target, secret string, n notify.Notice) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail[target]; err != nil {
		return err
	}
	if f.tok == nil {
		f.tok = map[string]string{}
	}
	f.tok[kind+":"+target] = secret
	f.last = n
	f.sent = append(f.sent, kind+":"+target+" "+string(n.Event)+" "+n.Title)
	return nil
}

func (f *fakeChannels) Ntfy(_ context.Context, t notify.NtfyTarget, n notify.Notice) error {
	return f.record("ntfy", t.Topic, t.Token, n)
}
func (f *fakeChannels) Telegram(_ context.Context, t notify.TelegramTarget, n notify.Notice) error {
	return f.record("telegram", t.ChatID, t.BotToken, n)
}
func (f *fakeChannels) Relay(_ context.Context, t notify.RelayTarget, n notify.Notice) error {
	return f.record("relay", t.Token, "", n)
}

func (f *fakeChannels) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.sent
	f.sent = nil
	return out
}

func iosTok(n int) string { return fmt.Sprintf("%064x", n) }

const botToken = "123456:ABCDEFGHIJKLMNOPQRSTUVWXYZabcdef"

func TestChannelsCRUDSealingAndTest(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1/notifications/channels"

	// validation: kind, topic, chat id, bot token, SSRF policy
	for name, body := range map[string]map[string]any{
		"bad kind":      {"kind": "sms", "target": "x", "enabled": true},
		"bad topic":     {"kind": "ntfy", "target": "has space", "enabled": true},
		"http server":   {"kind": "ntfy", "target": "t", "enabled": true, "serverUrl": "http://ntfy.example.com"},
		"localhost":     {"kind": "ntfy", "target": "t", "enabled": true, "serverUrl": "https://localhost"},
		"ip literal":    {"kind": "ntfy", "target": "t", "enabled": true, "serverUrl": "https://10.0.0.5"},
		"metadata ip":   {"kind": "ntfy", "target": "t", "enabled": true, "serverUrl": "https://169.254.169.254"},
		"credentials":   {"kind": "ntfy", "target": "t", "enabled": true, "serverUrl": "https://u:p@ntfy.example.com"},
		"ftp":           {"kind": "ntfy", "target": "t", "enabled": true, "serverUrl": "ftp://ntfy.example.com"},
		"private name":  {"kind": "ntfy", "target": "t", "enabled": true, "serverUrl": "https://intranet"},
		"no bot token":  {"kind": "telegram", "target": "42", "enabled": true},
		"bad bot token": {"kind": "telegram", "target": "42", "enabled": true, "secret": "nope"},
		"bad chat":      {"kind": "telegram", "target": "me", "enabled": true, "secret": botToken},
	} {
		if r := e.do(ann, "POST", v1, body); r.status != 400 {
			t.Errorf("%s: got %d %v, want 400", name, r.status, r.body)
		}
	}

	// ntfy with the default server and a token, then Telegram
	r := e.do(ann, "POST", v1, map[string]any{"kind": "ntfy", "target": "budget", "enabled": true, "secret": "tk_secret", "locale": "fr"})
	e.expect(r, 201, "")
	ntfy := r.body["id"].(string)
	if r.body["serverUrl"] != "https://ntfy.sh" || r.body["hasSecret"] != true || r.body["name"] != "budget" {
		t.Fatalf("ntfy = %v", r.body)
	}
	if strings.Contains(fmt.Sprint(r.body), "tk_secret") {
		t.Fatal("the token is echoed")
	}
	r = e.do(ann, "POST", v1, map[string]any{"kind": "telegram", "target": "-1001", "enabled": true, "secret": botToken})
	e.expect(r, 201, "")
	tg := r.body["id"].(string)
	// a ntfy server the Admin allowed on the LAN may use http
	e.expect(e.do(ann, "POST", v1, map[string]any{"kind": "ntfy", "target": "lan", "enabled": false,
		"serverUrl": "http://ntfy.lan:8080/"}), 201, "")

	// secrets are sealed at rest
	rows, err := e.st.NotificationChannels(context.Background(), "")
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows = %v %v", rows, err)
	}
	for _, row := range rows {
		if strings.Contains(row.Secret, "tk_secret") || strings.Contains(row.Secret, botToken) {
			t.Fatalf("secret stored in the clear: %q", row.Secret)
		}
	}
	if !strings.HasPrefix(rows[0].Secret, "v1.") {
		t.Fatalf("sealed = %q", rows[0].Secret)
	}

	// listing: only the owner's, no secret
	r = e.do(ann, "GET", v1, nil)
	e.expect(r, 200, "")
	if len(r.list) != 3 || strings.Contains(fmt.Sprint(r.list), "tk_secret") {
		t.Fatalf("list = %v", r.list)
	}
	if r = e.do(bob, "GET", v1, nil); len(r.list) != 0 {
		t.Fatalf("bob sees %v", r.list)
	}
	e.expect(e.do(bob, "POST", v1+"/"+ntfy+"/test", nil), 404, "not_found")
	e.expect(e.do(bob, "PUT", v1+"/"+ntfy, map[string]any{"kind": "ntfy", "target": "x", "enabled": true}), 404, "not_found")
	e.expect(e.do(bob, "DELETE", v1+"/"+ntfy, nil), 404, "not_found")

	// test sends the plain token, in the channel's language, and is rate limited per channel
	e.expect(e.do(ann, "POST", v1+"/"+ntfy+"/test", nil), 204, "")
	if got := e.out.take(); len(got) != 1 || got[0] != "ntfy:budget test Budgestify" || e.out.tok["ntfy:budget"] != "tk_secret" ||
		e.out.last.Lang != "fr" || !strings.Contains(e.out.last.Body, "ce canal") {
		t.Fatalf("test delivery = %v %v %+v", got, e.out.tok, e.out.last)
	}
	e.expect(e.do(ann, "POST", v1+"/"+ntfy+"/test", nil), 429, "rate_limited")
	// a failing channel is a 502 with a short reason, no secret
	e.out.fail["-1001"] = &notify.DeliveryError{Reason: "HTTP 401"}
	r = e.do(ann, "POST", v1+"/"+tg+"/test", nil)
	e.expect(r, 502, "channel_failed")
	if !strings.Contains(fmt.Sprint(r.body), "HTTP 401") || strings.Contains(fmt.Sprint(r.body), botToken) {
		t.Fatalf("error = %v", r.body)
	}
	if r = e.do(ann, "GET", v1, nil); r.list[1].(map[string]any)["lastError"] != "HTTP 401" {
		t.Fatalf("status = %v", r.list[1])
	}

	// update keeps the secret when omitted, clears it when empty, refuses to clear Telegram's
	r = e.do(ann, "PUT", v1+"/"+ntfy, map[string]any{"kind": "ntfy", "target": "budget2", "enabled": false, "name": "Phone"})
	e.expect(r, 200, "")
	if r.body["hasSecret"] != true || r.body["name"] != "Phone" || r.body["enabled"] != false {
		t.Fatalf("updated = %v", r.body)
	}
	e.clock.advance(notify.TestEvery)
	e.expect(e.do(ann, "POST", v1+"/"+ntfy+"/test", nil), 204, "") // a disabled channel can still be tested
	if e.out.tok["ntfy:budget2"] != "tk_secret" {
		t.Fatalf("token lost on update: %v", e.out.tok)
	}
	r = e.do(ann, "PUT", v1+"/"+ntfy, map[string]any{"kind": "ntfy", "target": "budget2", "enabled": true, "secret": ""})
	if r.body["hasSecret"] != false {
		t.Fatalf("cleared = %v", r.body)
	}
	e.expect(e.do(ann, "PUT", v1+"/"+tg, map[string]any{"kind": "telegram", "target": "-1001", "enabled": true, "secret": ""}), 400, "bad_request")
	e.expect(e.do(ann, "PUT", v1+"/"+tg, map[string]any{"kind": "ntfy", "target": "x", "enabled": true}), 400, "bad_request")
	e.expect(e.do(ann, "PUT", v1+"/"+tg, map[string]any{"kind": "telegram", "target": "-1002", "enabled": true}), 200, "")

	e.expect(e.do(ann, "DELETE", v1+"/"+tg, nil), 204, "")
	e.expect(e.do(ann, "DELETE", v1+"/"+tg, nil), 404, "not_found")
	e.expect(e.do(e.client(), "GET", v1, nil), 401, "unauthorized")
}

func TestChannelsPerUserLimit(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	for i := range notify.MaxChannels {
		e.expect(e.do(ann, "POST", "/api/v1/notifications/channels",
			map[string]any{"kind": "telegram", "target": fmt.Sprint(i), "enabled": true, "secret": botToken}), 201, "")
	}
	e.expect(e.do(ann, "POST", "/api/v1/notifications/channels",
		map[string]any{"kind": "telegram", "target": "99", "enabled": true, "secret": botToken}), 409, "too_many_items")
}

// TestAlertsFanOutToEveryEnabledChannel: one failing channel must not stop the others, nor the browser push.
func TestAlertsFanOutToEveryEnabledChannel(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	ctx := context.Background()
	mine := e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")}).body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": "Rent", "amount": eurJSON("-90000"),
		"accountId": mine, "schedule": map[string]any{"every": 1, "unit": "month", "start": "2026-09-17"}}), 201, "")
	add := func(body map[string]any) { e.expect(e.do(ann, "POST", v1+"/notifications/channels", body), 201, "") }
	add(map[string]any{"kind": "ntfy", "target": "good", "enabled": true, "locale": "fr"})
	add(map[string]any{"kind": "ntfy", "target": "broken", "enabled": true})
	add(map[string]any{"kind": "telegram", "target": "7", "enabled": true, "secret": botToken})
	add(map[string]any{"kind": "telegram", "target": "8", "enabled": false, "secret": botToken})
	e.expect(e.do(ann, "POST", v1+"/notifications/subscriptions", pushSub("https://fcm.googleapis.com/fcm/send/a")), 204, "")
	e.expect(e.do(ann, "POST", v1+"/notifications/devices", map[string]any{"platform": "ios", "token": iosTok(1), "locale": "fr"}), 200, "")
	e.expect(e.do(ann, "POST", v1+"/notifications/devices", map[string]any{"platform": "android", "token": "gone_device_token_android_01"}), 200, "")
	e.out.fail["broken"] = errors.New("boom https://secret.example/" + botToken)
	e.out.fail["gone_device_token_android_01"] = notify.ErrGone
	// bob has nothing configured
	_ = bob

	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	got := e.out.take()
	want := []string{"ntfy:good due_item_due À payer : Rent", "relay:" + iosTok(1) + " due_item_due À payer : Rent",
		"telegram:7 due_item_due Due: Rent"}
	if len(got) != 3 || !sameSet(got, want) {
		t.Fatalf("channels = %v, want %v", got, want)
	}
	if b := e.push.take(t); len(b) != 1 {
		t.Fatalf("browser push = %v", b)
	}
	// the gone device was dropped; failures are recorded without the error's text
	r := e.do(ann, "GET", v1+"/notifications/devices", nil)
	if r.body["available"] != true || len(r.body["devices"].([]any)) != 1 {
		t.Fatalf("devices = %v", r.body)
	}
	r = e.do(ann, "GET", v1+"/notifications/channels", nil)
	var sawBroken, sawOK bool
	for _, c := range r.list {
		m := c.(map[string]any)
		if m["target"] == "broken" {
			sawBroken = m["lastError"] == "error"
		}
		if m["target"] == "good" {
			sawOK = m["lastError"] == nil && m["lastSuccessAt"] != nil
		}
	}
	if !sawBroken || !sawOK || strings.Contains(fmt.Sprint(r.list), "secret.example") {
		t.Fatalf("status = %v", r.list)
	}
	// alerts are sent once
	if err := e.notify.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.out.take(); len(got) != 0 {
		t.Fatalf("resent %v", got)
	}
}

// TestChannelsAloneReceiveAlerts: a User with no browser subscription still gets alerts on a channel.
func TestChannelsAloneReceiveAlerts(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	mine := e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")}).body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": "Rent", "amount": eurJSON("-90000"),
		"accountId": mine, "schedule": map[string]any{"every": 1, "unit": "month", "start": "2026-09-17"}}), 201, "")
	e.expect(e.do(ann, "POST", v1+"/notifications/channels", map[string]any{"kind": "telegram", "target": "7", "enabled": true,
		"secret": botToken}), 201, "")
	if err := e.notify.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := e.out.take(); len(got) != 1 || got[0] != "telegram:7 due_item_due Due: Rent" {
		t.Fatalf("got %v", got)
	}
}

func sameSet(a, b []string) bool {
	m := map[string]int{}
	for _, x := range a {
		m[x]++
	}
	for _, x := range b {
		m[x]--
	}
	for _, n := range m {
		if n != 0 {
			return false
		}
	}
	return true
}

func TestPushRelayDevicesOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1/notifications/devices"
	e.expect(e.do(ann, "POST", v1, map[string]any{"platform": "windows", "token": iosTok(1)}), 400, "")
	e.expect(e.do(ann, "POST", v1, map[string]any{"platform": "ios", "token": "short"}), 400, "")
	r := e.do(ann, "POST", v1, map[string]any{"platform": "ios", "token": iosTok(1)})
	e.expect(r, 200, "")
	id := r.body["id"].(string)
	if strings.Contains(fmt.Sprint(r.body), iosTok(1)) {
		t.Fatalf("token echoed: %v", r.body)
	}
	// refreshing the same token keeps one device
	e.expect(e.do(ann, "POST", v1, map[string]any{"platform": "ios", "token": iosTok(1)}), 200, "")
	if r = e.do(ann, "GET", v1, nil); len(r.body["devices"].([]any)) != 1 {
		t.Fatalf("devices = %v", r.body)
	}
	e.expect(e.do(ann, "POST", v1+"/test", nil), 200, "")
	if got := e.out.take(); len(got) != 1 || got[0] != "relay:"+iosTok(1)+" test Budgestify" {
		t.Fatalf("relay = %v", got)
	}
	e.expect(e.do(ann, "POST", v1+"/test", nil), 429, "rate_limited")
	// another User cannot delete it
	e.expect(e.do(bob, "DELETE", v1+"/"+id, nil), 204, "")
	if r = e.do(ann, "GET", v1, nil); len(r.body["devices"].([]any)) != 1 {
		t.Fatalf("bob deleted it: %v", r.body)
	}
	e.expect(e.do(ann, "DELETE", v1+"/"+id, nil), 204, "")
	if r = e.do(ann, "GET", v1, nil); len(r.body["devices"].([]any)) != 0 {
		t.Fatalf("devices = %v", r.body)
	}
	for i := range notify.MaxDevices {
		e.expect(e.do(ann, "POST", v1, map[string]any{"platform": "ios", "token": iosTok(100 + i)}), 200, "")
	}
	e.expect(e.do(ann, "POST", v1, map[string]any{"platform": "ios", "token": iosTok(999)}), 409, "too_many_items")
}

func TestPushRelayUnavailableWithoutConfiguration(t *testing.T) {
	e := newEnvWith(t, envCfg{noRelay: true})
	ann := e.client()
	e.expect(e.do(ann, "POST", "/api/v1/auth/register", reg("ann", "correct horse", "")), 201, "")
	v1 := "/api/v1/notifications/devices"
	if r := e.do(ann, "GET", v1, nil); r.status != 200 || r.body["available"] != false {
		t.Fatalf("list = %v", r.body)
	}
	e.expect(e.do(ann, "POST", v1, map[string]any{"platform": "ios", "token": iosTok(1)}), 503, "relay_unavailable")
	e.expect(e.do(ann, "POST", v1+"/test", nil), 503, "relay_unavailable")
}

func TestChannelServerChangeNeedsTheTokenAgain(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1/notifications/channels"
	id := e.do(ann, "POST", v1, map[string]any{"kind": "ntfy", "target": "t", "enabled": true, "secret": "tk"}).body["id"].(string)
	// not on the Admin's list: refused
	e.expect(e.do(ann, "PUT", v1+"/"+id, map[string]any{"kind": "ntfy", "target": "t", "enabled": true,
		"serverUrl": "https://evil.example.org", "secret": "tk"}), 400, "bad_request")
	// another allowed server without a token: the stored one must not follow
	e.expect(e.do(ann, "PUT", v1+"/"+id, map[string]any{"kind": "ntfy", "target": "t", "enabled": true,
		"serverUrl": "https://ntfy.example.com"}), 400, "bad_request")
	e.expect(e.do(ann, "PUT", v1+"/"+id, map[string]any{"kind": "ntfy", "target": "t", "enabled": true,
		"serverUrl": "https://ntfy.example.com", "secret": "tk2"}), 200, "")
	e.expect(e.do(ann, "PUT", v1+"/"+id, map[string]any{"kind": "ntfy", "target": "t", "enabled": true,
		"serverUrl": "https://ntfy.example.com/"}), 200, "") // same server: the token is kept
}

func TestChannelPerUserRateLimits(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1/notifications/channels"
	id := e.do(ann, "POST", v1, map[string]any{"kind": "ntfy", "target": "t", "enabled": true}).body["id"].(string)
	put := map[string]any{"kind": "ntfy", "target": "t", "enabled": true}
	for i := 1; i < notify.ChangesPerWindow; i++ {
		e.expect(e.do(ann, "PUT", v1+"/"+id, put), 200, "")
	}
	e.expect(e.do(ann, "PUT", v1+"/"+id, put), 429, "rate_limited")
	e.expect(e.do(ann, "POST", v1, put), 429, "rate_limited")
	e.expect(e.do(bob, "POST", v1, put), 201, "") // per User
	e.clock.advance(11 * time.Minute)
	e.expect(e.do(ann, "PUT", v1+"/"+id, put), 200, "")

	// tests: the per-channel 30 s wait passes, the per-User budget does not
	for i := range notify.TestsPerWindow {
		e.expect(e.do(ann, "POST", v1+"/"+id+"/test", nil), 204, "")
		if i < notify.TestsPerWindow-1 {
			e.clock.advance(notify.TestEvery)
		}
	}
	e.clock.advance(notify.TestEvery)
	e.expect(e.do(ann, "POST", v1+"/"+id+"/test", nil), 429, "rate_limited")
}

func TestDeviceTokenFormatsAndPruningAndLogout(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1/notifications/devices"
	for _, bad := range []map[string]any{
		{"platform": "ios", "token": "abc"},
		{"platform": "ios", "token": strings.Repeat("g", 64)},
		{"platform": "android", "token": "short"},
		{"platform": "android", "token": strings.Repeat("a", 19)},
		{"platform": "android", "token": strings.Repeat("a b", 10)},
	} {
		e.expect(e.do(ann, "POST", v1, bad), 400, "bad_request")
	}
	e.expect(e.do(ann, "POST", v1, map[string]any{"platform": "android", "token": "fcm:" + strings.Repeat("A", 30)}), 200, "")
	e.expect(e.do(ann, "POST", v1, map[string]any{"platform": "ios", "token": iosTok(5)}), 200, "")
	// relay-wide trouble (404 here) never counts; a device-specific answer (400) does. 10 tests are allowed per window.
	e.expect(e.do(ann, "POST", v1, map[string]any{"platform": "ios", "token": iosTok(6)}), 200, "")
	e.out.fail[iosTok(5)] = &notify.DeliveryError{Reason: "HTTP 404"}
	e.out.fail[iosTok(6)] = &notify.DeviceError{Reason: "HTTP 400"}
	for i := 0; i < notify.TestsPerWindow; i++ {
		e.clock.advance(notify.TestEvery)
		e.expect(e.do(ann, "POST", v1+"/test", nil), 200, "")
	}
	count := func() int { return len(e.do(ann, "GET", v1, nil).body["devices"].([]any)) }
	if err := e.notify.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 3 {
		t.Fatalf("a young device was pruned: %d", n)
	}
	e.clock.advance(8 * 24 * time.Hour)
	if err := e.notify.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 2 {
		t.Fatalf("want the 400 device pruned and the 404 one kept: %d", n)
	}
	// a success resets the count
	delete(e.out.fail, iosTok(5))
	e.clock.advance(11 * time.Minute)
	e.expect(e.do(ann, "POST", v1+"/test", nil), 200, "")
	// logging out deletes the devices that session registered
	e.expect(e.do(ann, "POST", "/api/v1/auth/logout", nil), 204, "")
	e.expect(e.do(ann, "POST", "/api/v1/auth/login", map[string]any{"login": "ann", "password": "correct horse"}), 200, "")
	if r := e.do(ann, "GET", v1, nil); len(r.body["devices"].([]any)) != 0 {
		t.Fatalf("after logout: %v", r.body)
	}
}

// TestLoginReplacingASessionDropsItsDevices: a login on a client that holds a session replaces it.
func TestLoginReplacingASessionDropsItsDevices(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1/notifications/devices"
	e.expect(e.do(ann, "POST", v1, map[string]any{"platform": "ios", "token": iosTok(7)}), 200, "")
	e.expect(e.do(ann, "POST", "/api/v1/auth/login", map[string]any{"login": "ann", "password": "correct horse"}), 200, "")
	if r := e.do(ann, "GET", v1, nil); len(r.body["devices"].([]any)) != 0 {
		t.Fatalf("devices of the replaced session survived: %v", r.body)
	}
}

// TestAlertTextFollowsEachChannelsLocale: a seeded category is named in the language of the channel it goes to.
func TestAlertTextFollowsEachChannelsLocale(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	var find func([]any) string
	find = func(cs []any) string {
		for _, c := range cs {
			m := c.(map[string]any)
			if m["name"] == "Groceries" {
				return m["id"].(string)
			}
			if id := find(m["children"].([]any)); id != "" {
				return id
			}
		}
		return ""
	}
	r := e.do(ann, "GET", v1+"/categories", nil)
	groceries := find(r.list)
	if groceries == "" {
		t.Fatalf("no seeded Groceries in %v", r.list)
	}
	mine := e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")}).body["id"].(string)
	e.expect(e.do(ann, "PUT", v1+"/budget/caps/"+groceries, map[string]any{"amount": eurJSON("1000")}), 200, "")
	e.expect(e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": mine, "amount": eurJSON("-2500"),
		"date": "2026-11-18", "categoryId": groceries}), 201, "")
	for loc, topic := range map[string]string{"en": "en-topic", "fr": "fr-topic"} {
		e.expect(e.do(ann, "POST", v1+"/notifications/channels", map[string]any{"kind": "ntfy", "target": topic,
			"enabled": true, "locale": loc}), 201, "")
	}
	if err := e.notify.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := e.out.take()
	want := []string{"ntfy:en-topic cap_over Cap over: Groceries", "ntfy:fr-topic cap_over Plafond dépassé\u00a0: Courses"}
	if !sameSet(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// Someone who had a session for a moment may leave a channel behind, or point one at themselves: the actions that put them
// out turn it off. Logging out and expiry touch nothing.
func TestEndingSessionsTurnsTheirChannelsOff(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	add := func(c *http.Client, topic string) string {
		r := e.do(c, "POST", v1+"/notifications/channels", map[string]any{"kind": "ntfy", "target": topic, "enabled": true})
		e.expect(r, 201, "")
		return r.body["id"].(string)
	}
	login := func(password string) *http.Client {
		c := e.client()
		e.expect(e.do(c, "POST", v1+"/auth/login", map[string]any{"login": "ann", "password": password}), 200, "")
		return c
	}
	check := func(want map[string]bool) {
		t.Helper()
		for _, x := range e.do(ann, "GET", v1+"/notifications/channels", nil).list {
			m := x.(map[string]any)
			on := want[m["target"].(string)]
			if m["enabled"] != on || (m["lastError"] == store.ChannelSessionsEnded) == on {
				t.Errorf("channel = %v, want enabled %v", m, on)
			}
		}
	}
	add(ann, "mine")
	phone := login(testPassword)
	add(phone, "phone")
	e.expect(e.do(phone, "POST", v1+"/auth/logout", nil), 204, "")
	check(map[string]bool{"mine": true, "phone": true})

	eve := login(testPassword)
	hers := add(eve, "eve")
	e.expect(e.do(ann, "PUT", v1+"/me/password", map[string]any{"currentPassword": testPassword, "newPassword": pw2}), 204, "")
	check(map[string]bool{"mine": true}) // "phone" too: nobody can tell it from one an intruder left before logging out

	// turned on again, it is this session's
	turnOn := map[string]any{"kind": "ntfy", "target": "eve", "enabled": true}
	e.expect(e.do(ann, "PUT", v1+"/notifications/channels/"+hers, turnOn), 200, "")
	e.expect(e.do(ann, "DELETE", v1+"/me/sessions", nil), 204, "")
	check(map[string]bool{"mine": true, "eve": true})

	// changed by another session, it goes with that one
	eve = login(pw2)
	e.expect(e.do(eve, "PUT", v1+"/notifications/channels/"+hers, turnOn), 200, "")
	for _, s := range e.do(ann, "GET", v1+"/me/sessions", nil).list {
		if m := s.(map[string]any); m["current"] != true {
			e.expect(e.do(ann, "DELETE", v1+"/me/sessions/"+m["id"].(string), nil), 204, "")
		}
	}
	check(map[string]bool{"mine": true})
}
