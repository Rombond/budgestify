package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A malformed .env must not leak its contents (PLAID_SECRET) through the error.
func TestMalformedEnvFileErrorIsRedacted(t *testing.T) {
	const secret = "s3cr3t-value-that-must-not-leak"
	path := filepath.Join(t.TempDir(), ".env")
	body := "PLAID_CLIENT_ID=abc\nnot a valid line\nPLAID_SECRET=" + secret + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BUDGESTIFY_ENV_FILE", path)

	_, err := Load()
	if err == nil {
		t.Fatal("want an error for a malformed env file")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaks the secret: %v", err)
	}
	if !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("error should name the bad line: %v", err)
	}
}

func TestVAPIDKeysGoTogether(t *testing.T) {
	t.Setenv("BUDGESTIFY_ENV_FILE", filepath.Join(t.TempDir(), "none"))
	t.Setenv("BUDGESTIFY_VAPID_PUBLIC", "pub")
	t.Setenv("BUDGESTIFY_VAPID_PRIVATE", "")
	if _, err := Load(); err == nil {
		t.Fatal("want an error for a public key without its private key")
	}
	t.Setenv("BUDGESTIFY_VAPID_PRIVATE", "priv")
	t.Setenv("BUDGESTIFY_VAPID_SUBJECT", "ops@example.com")
	if _, err := Load(); err == nil {
		t.Fatal("want an error for a subject that is not mailto: or https://")
	}
	t.Setenv("BUDGESTIFY_VAPID_SUBJECT", "mailto:ops@example.com")
	if c, err := Load(); err != nil || c.VAPIDPublic != "pub" || c.VAPIDPrivate != "priv" {
		t.Fatalf("config = %v, %v", c.VAPIDSubject, err)
	}
}

func TestSecretKeyAndPlaidEnv(t *testing.T) {
	t.Setenv("BUDGESTIFY_ENV_FILE", filepath.Join(t.TempDir(), "none"))
	const bad = "bm90LTMyLWJ5dGVz"
	t.Setenv("BUDGESTIFY_SECRET_KEY", bad)
	_, err := Load()
	if err == nil || strings.Contains(err.Error(), bad) {
		t.Fatalf("short key: %v (must fail without quoting it)", err)
	}
	t.Setenv("BUDGESTIFY_SECRET_KEY", "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=")
	t.Setenv("PLAID_ENV", "development")
	if _, err := Load(); err == nil {
		t.Fatal("want an error for an unknown PLAID_ENV")
	}
	t.Setenv("PLAID_ENV", "")
	t.Setenv("BUDGESTIFY_SECRET_KEY_PREVIOUS", "nope")
	if _, err := Load(); err == nil || strings.Contains(err.Error(), "nope") {
		t.Fatalf("bad previous key: %v", err)
	}
	t.Setenv("BUDGESTIFY_SECRET_KEY_PREVIOUS", "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=, AQECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=")
	c, err := Load()
	if err != nil || c.Secret.Key == "" || len(c.Secret.Previous) != 2 || c.Plaid.Env != "sandbox" {
		t.Fatalf("config: %v env=%q previous=%d", err, c.Plaid.Env, len(c.Secret.Previous))
	}
}

func TestPushRelayAndOutboundEnv(t *testing.T) {
	t.Setenv("BUDGESTIFY_ENV_FILE", filepath.Join(t.TempDir(), "none"))
	t.Setenv("BUDGESTIFY_PUSH_RELAY_URL", "https://relay.example.com/")
	t.Setenv("BUDGESTIFY_PUSH_RELAY_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("want an error for a relay URL without its key")
	}
	t.Setenv("BUDGESTIFY_PUSH_RELAY_KEY", "k")
	t.Setenv("BUDGESTIFY_OUTBOUND_PRIVATE_HOSTS", " http://ntfy.lan:8080, http://10.0.0.5 ")
	t.Setenv("BUDGESTIFY_NTFY_HOSTS", "https://ntfy.example.com")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.PushRelayURL != "https://relay.example.com" || c.PushRelayKey != "k" ||
		strings.Join(c.OutboundPrivate, ",") != "http://ntfy.lan:8080,http://10.0.0.5" || strings.Join(c.NtfyHosts, ",") != "https://ntfy.example.com" {
		t.Fatalf("config = %+v", c)
	}
	t.Setenv("BUDGESTIFY_PUSH_RELAY_URL", "ftp://x")
	if _, err := Load(); err == nil {
		t.Fatal("want an error for a non-http relay URL")
	}
}
