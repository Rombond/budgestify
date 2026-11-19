package notify

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/store"
)

func TestWebPushSignsEncryptsAndMapsGone(t *testing.T) {
	status := http.StatusCreated
	var got *http.Request
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.WriteHeader(status)
	}))
	defer srv.Close()
	keys, err := GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateVAPIDKeys(keys); err != nil {
		t.Fatal(err)
	}
	browser, _ := GenerateVAPIDKeys()
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	w := NewWebPush(keys, "mailto:ops@example.com")
	w.client.Transport = srv.Client().Transport
	m := Message{Endpoint: srv.URL + "/push/1", P256dh: browser.Public, Auth: base64.RawURLEncoding.EncodeToString(auth),
		Payload: []byte(`{"kind":"test"}`)}
	if err := w.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if got.Header.Get("Content-Encoding") != "aes128gcm" || !strings.Contains(got.Header.Get("Authorization"), "k="+keys.Public) {
		t.Fatalf("headers = %v", got.Header)
	}
	status = http.StatusForbidden
	if err := w.Send(context.Background(), m); err == nil || errors.Is(err, ErrGone) {
		t.Fatalf("403 must be a counted failure: %v", err)
	}
	for _, status = range []int{http.StatusNotFound, http.StatusGone} {
		if err := w.Send(context.Background(), m); !errors.Is(err, ErrGone) {
			t.Fatalf("%d: %v", status, err)
		}
	}
	// the real transport never dials a loopback (or any non-public) address
	got = nil
	if err := NewWebPush(keys, "").Send(context.Background(), m); err == nil || got != nil {
		t.Fatalf("loopback dial: %v", err)
	}
	status = http.StatusInternalServerError
	if err := w.Send(context.Background(), m); err == nil || errors.Is(err, ErrGone) {
		t.Fatalf("500: %v", err)
	}
}

func TestValidateVAPIDKeysRefusesMismatchedPair(t *testing.T) {
	a, _ := GenerateVAPIDKeys()
	b, _ := GenerateVAPIDKeys()
	if err := ValidateVAPIDKeys(store.VAPIDKeys{Public: a.Public, Private: b.Private}); err == nil || strings.Contains(err.Error(), b.Private) {
		t.Fatalf("err = %v", err)
	}
}
