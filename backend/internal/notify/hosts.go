package notify

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"
)

// DefaultPushHosts are the push services of Chrome/Android (FCM), Firefox, Safari/iOS and Edge/Windows. An
// entry matches its host and subdomains; one starting with "." matches subdomains only.
var DefaultPushHosts = []string{"fcm.googleapis.com", "updates.push.services.mozilla.com", ".push.apple.com",
	".notify.windows.com"}

// Hosts is an allowlist of push service hosts. AnyHost ("*") turns the allowlist off.
type Hosts []string

// AnyHost in Hosts allows every named host. The IP checks still apply, but a public name that resolves to the
// server's own public address (hairpin NAT) can still reach services on that address: use it only when every
// public port of the host is meant to be reachable anyway.
const AnyHost = "*"

// Allows reports whether host (lower case, no port) is on the list.
func (h Hosts) Allows(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, e := range h {
		e = strings.ToLower(strings.TrimSpace(e))
		switch {
		case e == AnyHost:
			return true
		case e == "":
		case strings.HasPrefix(e, "."):
			if strings.HasSuffix(host, e) {
				return true
			}
		case host == e || strings.HasSuffix(host, "."+e):
			return true
		}
	}
	return false
}

var blockedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4",
		"64:ff9b::/96", "64:ff9b:1::/48", "2001::/32", "2002::/16", "fec0::/10"} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

// publicIP reports whether a is a globally routable unicast address (v4-mapped v6 judged as v4).
func publicIP(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || !a.IsGlobalUnicast() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsInterfaceLocalMulticast() || a.IsMulticast() || a.IsUnspecified() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

var errBlockedIP = errors.New("push endpoint resolves to a non-public address")

// dialControl refuses connections to non-public addresses, after DNS resolution (no rebinding window).
func dialControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !publicIP(ap.Addr()) {
		return errBlockedIP
	}
	return nil
}

// newTransport is the push client's transport: no proxy, public addresses only, bounded timeouts.
func newTransport() *http.Transport {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: dialControl}
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           func(ctx context.Context, n, a string) (net.Conn, error) { return d.DialContext(ctx, n, a) },
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
}
