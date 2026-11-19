package notify

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Origin is scheme://host:port (the default port of the scheme when omitted), the unit of the Admin's outbound
// allowlists: one entry opens exactly that origin, never the whole host.
type Origin struct{ Scheme, Host, Port string }

// ParseOrigin reads "https://ntfy.example.com" or "http://10.0.0.5:8080"; a path, query or credentials are refused.
func ParseOrigin(raw string) (Origin, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return Origin{}, fmt.Errorf("%q is not an origin (scheme://host[:port])", raw)
	}
	return originOf(u), nil
}

func originOf(u *url.URL) Origin {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return Origin{Scheme: u.Scheme, Host: strings.ToLower(strings.TrimSuffix(u.Hostname(), ".")), Port: port}
}

// ParseOrigins parses a list of origins.
func ParseOrigins(raw []string) ([]Origin, error) {
	var out []Origin
	for _, r := range raw {
		o, err := ParseOrigin(r)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// DefaultNtfy is the ntfy server every install may use.
var DefaultNtfy = Origin{Scheme: "https", Host: "ntfy.sh", Port: "443"}

// Outbound is the SSRF policy of the server's requests to User-supplied URLs (a ntfy server). A ntfy URL must be
// on an allowed origin: ntfy.sh plus the Admin's BUDGESTIFY_NTFY_HOSTS (Ntfy). Whatever the origin, the dialer
// refuses non-public addresses after DNS resolution unless the Admin listed that host and port in
// BUDGESTIFY_OUTBOUND_PRIVATE_HOSTS (Private), such as a ntfy server on the LAN.
type Outbound struct {
	Ntfy    []Origin
	Private []Origin
}

func (o Outbound) allowsPrivate(host, port string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, p := range o.Private {
		if p.Host == host && p.Port == port {
			return true
		}
	}
	return false
}

// AllowsPrivateOrigin reports whether Private lists exactly this origin's host and port.
func (o Outbound) AllowsPrivateOrigin(g Origin) bool { return o.allowsPrivate(g.Host, g.Port) }

// CheckURL accepts a ntfy base URL: no credentials, query or fragment, on an allowed origin.
func (o Outbound) CheckURL(raw string) error {
	if len(raw) > MaxEndpointLen {
		return fmt.Errorf("%w: url too long", ErrInvalid)
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("%w: url must be an https URL", ErrInvalid)
	}
	g := originOf(u)
	if g == DefaultNtfy {
		return nil
	}
	for _, a := range o.Ntfy {
		if a == g {
			return nil
		}
	}
	return fmt.Errorf("%w: this ntfy server is not allowed on this server", ErrInvalid)
}

// Client is an HTTP client for User-supplied URLs: no proxy, no redirects, 5 s phases, and a dialer that refuses
// non-public addresses after DNS resolution unless the Admin allowed that host and port.
func (o Outbound) Client() *http.Client {
	public := &net.Dialer{Timeout: 5 * time.Second, Control: dialControl}
	plain := &net.Dialer{Timeout: 5 * time.Second}
	return &http.Client{
		Timeout: SendTimeout,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if host, port, err := net.SplitHostPort(addr); err == nil && o.allowsPrivate(host, port) {
					return plain.DialContext(ctx, network, addr)
				}
				return public.DialContext(ctx, network, addr)
			},
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 5 * time.Second,
			MaxIdleConnsPerHost:   2,
			IdleConnTimeout:       90 * time.Second,
			ForceAttemptHTTP2:     true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
