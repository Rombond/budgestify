package notify

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func origins(t *testing.T, raw ...string) []Origin {
	t.Helper()
	o, err := ParseOrigins(raw)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestParseOrigin(t *testing.T) {
	for _, bad := range []string{"", "ntfy.sh", "ftp://x", "https://", "https://u:p@x.com", "https://x.com/path", "https://x.com?q=1"} {
		if _, err := ParseOrigin(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if o, err := ParseOrigin("https://NTFY.example.com/"); err != nil || o != (Origin{"https", "ntfy.example.com", "443"}) {
		t.Errorf("origin = %+v %v", o, err)
	}
}

func TestOutboundCheckURLAllowsOnlyListedOrigins(t *testing.T) {
	o := Outbound{Ntfy: origins(t, "https://ntfy.example.com", "http://ntfy.lan:8080")}
	for _, ok := range []string{"https://ntfy.sh", "https://ntfy.sh/", "https://ntfy.example.com/sub/path", "https://ntfy.example.com:443",
		"http://ntfy.lan:8080", "http://ntfy.lan:8080/x"} {
		if err := o.CheckURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "ntfy.sh", "http://ntfy.sh", "https://ntfy.sh:8443", "ftp://ntfy.sh", "https://", "https://u:p@ntfy.sh",
		"https://ntfy.sh?x=1", "https://ntfy.sh#f", "https://evil.example.com", "https://sub.ntfy.sh", "https://ntfy.example.com:8443",
		"http://ntfy.example.com", "http://ntfy.lan", "http://ntfy.lan:9090", "https://localhost", "https://127.0.0.1", "https://169.254.169.254"} {
		if err := o.CheckURL(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: err = %v, want invalid", bad, err)
		}
	}
}

func TestOutboundClientRefusesPrivateAddressesUnlessThatHostAndPortAreListed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	get := func(o Outbound) error {
		req, _ := http.NewRequestWithContext(context.Background(), "GET", srv.URL, nil)
		res, err := o.Client().Do(req)
		if err == nil {
			_ = res.Body.Close()
		}
		return err
	}
	if err := get(Outbound{}); err == nil {
		t.Fatal("loopback server reached without an allowlist")
	}
	if err := get(Outbound{Private: origins(t, "http://127.0.0.1:1")}); err == nil {
		t.Fatal("another port of the host must stay closed")
	}
	if err := get(Outbound{Private: origins(t, "http://127.0.0.1:"+port)}); err != nil {
		t.Fatalf("listed origin refused: %v", err)
	}
}
