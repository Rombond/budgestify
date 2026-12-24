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
	if c.PushTextHidden {
		t.Fatal("the text of alerts is sent unless turned off")
	}
	t.Setenv("BUDGESTIFY_PUSH_TEXT", "off")
	if c, err := Load(); err != nil || !c.PushTextHidden {
		t.Fatalf("push text off: %v %v", c.PushTextHidden, err)
	}
	t.Setenv("BUDGESTIFY_PUSH_TEXT", "maybe")
	if _, err := Load(); err == nil {
		t.Fatal("want an error for an unknown BUDGESTIFY_PUSH_TEXT")
	}
	t.Setenv("BUDGESTIFY_PUSH_TEXT", "")
	t.Setenv("BUDGESTIFY_PUSH_RELAY_URL", "ftp://x")
	if _, err := Load(); err == nil {
		t.Fatal("want an error for a non-http relay URL")
	}
}

func TestConnectorEnv(t *testing.T) {
	t.Setenv("BUDGESTIFY_ENV_FILE", filepath.Join(t.TempDir(), "none"))
	t.Setenv("BUDGESTIFY_CONNECTOR", "fake")
	if c, err := Load(); err != nil || !c.FakeConnector {
		t.Fatalf("fake: %v %v", err, c.FakeConnector)
	}
	t.Setenv("BUDGESTIFY_CONNECTOR", "plaid")
	if _, err := Load(); err == nil {
		t.Fatal("anything but fake must be refused")
	}
}

func TestFakeConnectorRefusedWithPlaidCredentials(t *testing.T) {
	t.Setenv("BUDGESTIFY_ENV_FILE", filepath.Join(t.TempDir(), "none"))
	t.Setenv("BUDGESTIFY_CONNECTOR", "fake")
	t.Setenv("PLAID_CLIENT_ID", "id")
	t.Setenv("PLAID_SECRET", "s3cret")
	_, err := Load()
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("want a refusal without the secret: %v", err)
	}
}

func TestPlaidConnectHost(t *testing.T) {
	c := Config{Plaid: Plaid{ClientID: "a", Secret: "b", Env: "production"}}
	if c.PlaidConnectHost() != "https://production.plaid.com" {
		t.Fatal(c.PlaidConnectHost())
	}
	c.FakeConnector = true
	if c.PlaidConnectHost() != "" || (Config{}).PlaidConnectHost() != "" {
		t.Fatal("none expected")
	}
}

func TestFXFetchDefaultsOnAndAcceptsOnOrOff(t *testing.T) {
	t.Setenv("BUDGESTIFY_ENV_FILE", filepath.Join(t.TempDir(), "none"))
	for value, want := range map[string]bool{"": true, "on": true, "OFF": false, "false": false} {
		t.Setenv("BUDGESTIFY_FX_FETCH", value)
		if c, err := Load(); err != nil || c.FXFetch != want {
			t.Errorf("BUDGESTIFY_FX_FETCH=%q: %v, %v; want %v", value, c.FXFetch, err, want)
		}
	}
	t.Setenv("BUDGESTIFY_FX_FETCH", "maybe")
	if _, err := Load(); err == nil {
		t.Error("BUDGESTIFY_FX_FETCH=maybe accepted")
	}
}

func TestPricesEnv(t *testing.T) {
	t.Setenv("BUDGESTIFY_ENV_FILE", filepath.Join(t.TempDir(), "none"))
	for value, want := range map[string]string{"": "off", "fake": "fake", "OFF": "off", "yahoo": "yahoo"} {
		t.Setenv("BUDGESTIFY_PRICES", value)
		if c, err := Load(); err != nil || c.Prices != want {
			t.Errorf("BUDGESTIFY_PRICES=%q: %q, %v; want %q", value, c.Prices, err, want)
		}
	}
	t.Setenv("BUDGESTIFY_PRICES", "bloomberg")
	if _, err := Load(); err == nil {
		t.Error("BUDGESTIFY_PRICES=bloomberg accepted")
	}
}
