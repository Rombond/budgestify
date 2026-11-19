package notify

import (
	"context"
	"net/netip"
	"path/filepath"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/store"
)

func TestHostsAllowlist(t *testing.T) {
	h := Hosts(DefaultPushHosts)
	for host, want := range map[string]bool{
		"fcm.googleapis.com": true, "eu.fcm.googleapis.com": true, "updates.push.services.mozilla.com": true,
		"web.push.apple.com": true, "push.apple.com": false, "wns2-db5p.notify.windows.com": true,
		"evilfcm.googleapis.com": false, "fcm.googleapis.com.evil.example": false, "example.com": false,
	} {
		if got := h.Allows(host); got != want {
			t.Errorf("Allows(%q) = %v, want %v", host, got, want)
		}
	}
	if !(Hosts{"push.example.org"}).Allows("push.example.org") || !(Hosts{AnyHost}).Allows("anything.example") {
		t.Error("extended or opted-out allowlist")
	}
}

func TestPublicIP(t *testing.T) {
	for addr, want := range map[string]bool{
		"142.250.74.10": true, "2a00:1450:4007::1": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false, "169.254.169.254": false,
		"100.64.0.1": false, "0.1.2.3": false, "192.0.0.8": false, "198.18.0.1": false, "224.0.0.1": false,
		"::1": false, "fd00::1": false, "fe80::1": false, "::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false,
		"64:ff9b::a00:1": false, "2002:a00:1::": false, "::": false,
		"240.0.0.1": false, "255.255.255.255": false, "2001::1": false, "fec0::1": false, "64:ff9b:1::1": false,
	} {
		if got := publicIP(netip.MustParseAddr(addr)); got != want {
			t.Errorf("publicIP(%s) = %v, want %v", addr, got, want)
		}
	}
	if dialControl("tcp", "127.0.0.1:443", nil) == nil || dialControl("tcp", "142.250.74.10:443", nil) != nil {
		t.Error("dialControl")
	}
}

func TestGeneratedVAPIDKeysAreStable(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	o := Options{NewSender: func(store.VAPIDKeys) Sender { return nil }}
	a, err := New(ctx, st, nil, o)
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(ctx, st, nil, o)
	if err != nil {
		t.Fatal(err)
	}
	if a.PublicKey() == "" || a.PublicKey() != b.PublicKey() {
		t.Fatalf("keys differ: %q %q", a.PublicKey(), b.PublicKey())
	}
}
