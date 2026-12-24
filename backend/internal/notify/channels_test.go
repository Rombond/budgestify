package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type captured struct {
	method, path, auth, ctype string
	body                      map[string]any
}

// server answers every request with status and body, recording the last one.
func server(t *testing.T, status int, reply string) (*httptest.Server, *captured) {
	t.Helper()
	c := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c.method, c.path, c.auth, c.ctype = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		_ = json.Unmarshal(b, &c.body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

var hello = Notice{Event: KindDue, ID: "abc", Lang: "fr", Title: "À payer : Loyer", Body: "Loyer arrive à échéance."}

func TestNtfyPublishesJSONWithOptionalBearer(t *testing.T) {
	srv, got := server(t, 200, `{"id":"x"}`)
	h := &HTTPChannels{Client: srv.Client()}
	if err := h.Ntfy(context.Background(), NtfyTarget{Server: srv.URL + "/", Topic: "budget", Token: "tk_1"}, hello); err != nil {
		t.Fatal(err)
	}
	if got.method != "POST" || got.path != "/" || got.auth != "Bearer tk_1" || got.body["topic"] != "budget" ||
		got.body["title"] != hello.Title || got.body["message"] != hello.Body {
		t.Fatalf("request = %+v", got)
	}
	if err := h.Ntfy(context.Background(), NtfyTarget{Server: srv.URL, Topic: "budget"}, hello); err != nil || got.auth != "" {
		t.Fatalf("no token: %v %q", err, got.auth)
	}
}

func TestNtfyFailureNamesOnlyTheStatus(t *testing.T) {
	srv, _ := server(t, 401, `{"error":"unauthorized for tk_1"}`)
	err := (&HTTPChannels{Client: srv.Client()}).Ntfy(context.Background(), NtfyTarget{Server: srv.URL, Topic: "t", Token: "tk_1"}, hello)
	var de *DeliveryError
	if !errors.As(err, &de) || de.Reason != "HTTP 401" || strings.Contains(err.Error(), "tk_1") || strings.Contains(err.Error(), srv.URL) {
		t.Fatalf("err = %v", err)
	}
}

func TestTelegramSendsMessageAndNeverQuotesTheToken(t *testing.T) {
	srv, got := server(t, 200, `{"ok":true}`)
	h := &HTTPChannels{Client: srv.Client(), TelegramBase: srv.URL}
	tok := "123456:ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	if err := h.Telegram(context.Background(), TelegramTarget{BotToken: tok, ChatID: "-100"}, hello); err != nil {
		t.Fatal(err)
	}
	if got.path != "/bot"+tok+"/sendMessage" || got.body["chat_id"] != "-100" || got.body["text"] != hello.Title+"\n"+hello.Body {
		t.Fatalf("request = %+v", got)
	}
	// an unreachable server: the transport's error would quote the URL with the token
	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	err := (&HTTPChannels{Client: &http.Client{}, TelegramBase: url}).Telegram(context.Background(), TelegramTarget{BotToken: tok, ChatID: "1"}, hello)
	if err == nil || strings.Contains(err.Error(), tok) || strings.Contains(err.Error(), url) {
		t.Fatalf("err = %v", err)
	}
	srv2, _ := server(t, 403, `{"ok":false}`)
	err = (&HTTPChannels{Client: srv2.Client(), TelegramBase: srv2.URL}).Telegram(context.Background(), TelegramTarget{BotToken: tok, ChatID: "1"}, hello)
	if err == nil || err.Error() != "delivery failed: HTTP 403" {
		t.Fatalf("err = %v", err)
	}
}

func TestRelayPostsV1PushWithBearerKey(t *testing.T) {
	srv, got := server(t, 200, `{"status":"sent"}`)
	h := &HTTPChannels{RelayClient: srv.Client(), RelayURL: srv.URL + "/", RelayKey: "k3y"}
	if err := h.Relay(context.Background(), RelayTarget{Platform: "ios", Token: "tok-1"}, hello); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"platform": "ios", "token": "tok-1", "event": "due_item_due", "id": "abc", "lang": "fr",
		"title": hello.Title, "body": hello.Body}
	if got.method != "POST" || got.path != "/v1/push" || got.auth != "Bearer k3y" || len(got.body) != len(want) {
		t.Fatalf("request = %+v", got)
	}
	for k, v := range want {
		if got.body[k] != v {
			t.Errorf("%s = %v, want %v", k, got.body[k], v)
		}
	}
	if err := h.Relay(context.Background(), RelayTarget{Platform: "ios", Token: "tok-1", Sandbox: true}, hello); err != nil {
		t.Fatal(err)
	}
	if got.body["sandbox"] != true {
		t.Errorf("sandbox = %v, want true", got.body["sandbox"])
	}
	h.RelayTextHidden = true
	got.body = nil // the next answer is decoded into it
	if err := h.Relay(context.Background(), RelayTarget{Platform: "ios", Token: "tok-1"}, hello); err != nil {
		t.Fatal(err)
	}
	delete(want, "title")
	delete(want, "body")
	if len(got.body) != len(want) || got.body["event"] != want["event"] {
		t.Errorf("without text = %v, want %v", got.body, want)
	}
}

func TestRelayOutcomes(t *testing.T) {
	for _, tc := range []struct {
		status int
		reply  string
		gone   bool
		reason string
	}{
		{200, `{"status":"invalid_token"}`, true, ""},
		{404, ``, false, "HTTP 404"}, // a wrong relay URL never deletes devices
		{410, ``, false, "HTTP 410"},
		{200, `{"status":"queued"}`, false, "relay status queued"},
		{200, `{"status":"error","error":"apns <b>down</b>"}`, false, "relay status error: apns bdown/b"},
		{200, `not json`, false, "relay status"},
		{400, `{"error":"unknown event"}`, false, "HTTP 400: unknown event"},
		{500, `{"status":"sent"}`, false, "HTTP 500"},
	} {
		srv, _ := server(t, tc.status, tc.reply)
		err := (&HTTPChannels{RelayClient: srv.Client(), RelayURL: srv.URL}).Relay(context.Background(), RelayTarget{Platform: "android", Token: "t"}, hello)
		switch {
		case tc.gone && !errors.Is(err, ErrGone):
			t.Errorf("%d %s: err = %v, want gone", tc.status, tc.reply, err)
		case !tc.gone && (errors.Is(err, ErrGone) || reason(err) != tc.reason):
			t.Errorf("%d %s: err = %v, want %q", tc.status, tc.reply, err, tc.reason)
		case !tc.gone:
			// only a 4xx other than 401/403/404/429 is about the device itself
			var dv *DeviceError
			if want := tc.status >= 400 && tc.status < 500 && tc.status != 404; errors.As(err, &dv) != want {
				t.Errorf("%d: device error = %v, want %v", tc.status, !want, want)
			}
		}
	}
	if err := (&HTTPChannels{}).Relay(context.Background(), RelayTarget{}, hello); err == nil {
		t.Error("no relay configured must fail")
	}
}

func TestTextMatchesTheLocaleCatalogs(t *testing.T) {
	for lang, kinds := range texts {
		raw, err := os.ReadFile("../../../locales/" + lang + "/web.json")
		if err != nil {
			t.Fatal(err)
		}
		var cat map[string]string
		if err := json.Unmarshal(raw, &cat); err != nil {
			t.Fatal(err)
		}
		for kind, tb := range kinds {
			if cat["push."+string(kind)+".title"] != tb[0] {
				t.Errorf("%s %s title = %q, catalog %q", lang, kind, tb[0], cat["push."+string(kind)+".title"])
			}
			want := cat["push."+string(kind)+".body"]
			if kind == KindTest { // channels are not "devices"
				want = tb[1]
			}
			if want != tb[1] {
				t.Errorf("%s %s body = %q, catalog %q", lang, kind, tb[1], want)
			}
		}
	}
	title, body := Text(KindCapOver, map[string]string{"category": "Food", "month": "2026-11"}, "fr-CA")
	if title != "Plafond dépassé : Food" || !strings.Contains(body, "2026-11") {
		t.Errorf("fr = %q %q", title, body)
	}
	if title, _ := Text(KindDue, map[string]string{"name": "Rent"}, "de"); title != "Due: Rent" {
		t.Errorf("fallback = %q", title)
	}
}
