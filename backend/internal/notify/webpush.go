package notify

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// DefaultSubject is the VAPID contact sent to push services when none is configured.
const DefaultSubject = "https://github.com/Rombond/budgestify"

// GenerateVAPIDKeys makes a new P-256 key pair (base64url, unpadded).
func GenerateVAPIDKeys() (store.VAPIDKeys, error) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return store.VAPIDKeys{}, err
	}
	enc := base64.RawURLEncoding.EncodeToString
	return store.VAPIDKeys{Public: enc(k.PublicKey().Bytes()), Private: enc(k.Bytes())}, nil
}

// ValidateVAPIDKeys checks the pair is a P-256 key pair; errors never quote the keys.
func ValidateVAPIDKeys(k store.VAPIDKeys) error {
	dec := func(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "=")) }
	priv, err1 := dec(k.Private)
	pub, err2 := dec(k.Public)
	if err1 != nil || err2 != nil {
		return errors.New("vapid keys: not base64url")
	}
	key, err := ecdh.P256().NewPrivateKey(priv)
	if err != nil || string(key.PublicKey().Bytes()) != string(pub) {
		return errors.New("vapid keys: not a matching P-256 key pair")
	}
	return nil
}

// WebPush sends through the push services (RFC 8291 encryption, RFC 8292 VAPID) with webpush-go.
type WebPush struct {
	keys    store.VAPIDKeys
	subject string
	client  *http.Client
}

// NewWebPush is a Sender signing with keys; subject is a mailto: or https: contact (DefaultSubject if "").
func NewWebPush(keys store.VAPIDKeys, subject string) *WebPush {
	if subject == "" {
		subject = DefaultSubject
	}
	return &WebPush{keys: keys, subject: strings.TrimPrefix(subject, "mailto:"), client: &http.Client{
		Timeout:   SendTimeout,
		Transport: newTransport(),
		// endpoints come from browsers: never follow a redirect elsewhere
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Send pushes m; 404 and 410 are ErrGone (403, often a VAPID or clock problem, is a counted failure).
func (w *WebPush) Send(ctx context.Context, m Message) error {
	res, err := webpush.SendNotificationWithContext(ctx, m.Payload, &webpush.Subscription{Endpoint: m.Endpoint,
		Keys: webpush.Keys{P256dh: m.P256dh, Auth: m.Auth}}, &webpush.Options{HTTPClient: w.client,
		Subscriber: w.subject, VAPIDPublicKey: w.keys.Public, VAPIDPrivateKey: w.keys.Private, TTL: 24 * 3600,
		Urgency: webpush.UrgencyNormal})
	if err != nil {
		return errors.New("push request failed") // the error quotes the endpoint URL
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode < 200 || res.StatusCode > 299:
		return fmt.Errorf("push service: HTTP %d", res.StatusCode)
	}
	return nil
}
