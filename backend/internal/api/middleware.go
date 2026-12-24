package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/Rombond/budgestify/backend/internal/auth"
)

// SessionCookie holds the session token over plain HTTP (development). Over HTTPS the name gets the __Host-
// prefix (Secure, Path=/, no Domain), so a sibling subdomain cannot plant it. The database only has its hash.
const SessionCookie = "budgestify_session"

const oidcStateCookie = "budgestify_oidc_state"

// cookieName is name with the __Host- prefix on secure requests.
func (s Server) cookieName(r *http.Request, name string) string {
	if s.secure(r) {
		return "__Host-" + name
	}
	return name
}

// publicOperations are the operations that work without a session. Every other one needs a session: a new
// route is private unless added here.
var publicOperations = map[string]bool{
	"GetHealth": true, "Register": true, "Login": true, "Logout": true, "GetAuthProviders": true,
	"ResetPassword": true,                       // the link's token is the credential
	"OidcLogin":     true, "OidcCallback": true, // OidcLink needs a session
	"ConfirmAppOidcLogin": true, // the state cookie is the credential
	"AppLogin":            true, "AppRegister": true, "AppOidcLogin": true,
}

type ctxKey int

const (
	userKey ctxKey = iota
	httpKey
)

type httpCtx struct {
	w http.ResponseWriter
	r *http.Request
}

// noStore keeps every answer of the API, errors and redirects included, out of the browser's cache: whoever uses the
// same browser after a logout could read it there. First in the chain, so that no refusal goes out without it.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// checkOrigin is the CSRF defence (see the spec's description): a state-changing request whose Origin, or
// failing that Referer, is not this server's scheme and host (default ports ignored) is refused. Requests
// without either (non-browser clients) pass: browsers always send Origin on cross-origin POST/PUT/PATCH/DELETE,
// and the SameSite=Lax session cookie is not sent cross-site anyway. The Host header must be the public one:
// a reverse proxy must pass it through unchanged.
func (s Server) checkOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			src := r.Header.Get("Origin")
			if src == "" {
				src = r.Header.Get("Referer")
			}
			if src != "" && !s.sameOrigin(r, src) {
				writeError(w, http.StatusForbidden, "csrf", "cross-origin request refused")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s Server) sameOrigin(r *http.Request, src string) bool {
	u, err := url.Parse(src)
	if err != nil || u.Host == "" {
		return false
	}
	scheme := "http"
	if s.secure(r) {
		scheme = "https"
	}
	return strings.EqualFold(u.Scheme, scheme) && strings.EqualFold(normHost(u.Scheme, u.Host), normHost(scheme, r.Host))
}

// normHost drops the scheme's default port.
func normHost(scheme, host string) string {
	if h, port, err := net.SplitHostPort(host); err == nil &&
		((strings.EqualFold(scheme, "http") && port == "80") || (strings.EqualFold(scheme, "https") && port == "443")) {
		return h
	}
	return host
}

// loadUser puts the session's user, if any, in the request context.
func (s Server) loadUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(auth.WithUserAgent(r.Context(), r.UserAgent()))
		if token, app := s.requestToken(r); token != "" {
			u, err := s.auth.Authenticate(r.Context(), token, app)
			switch {
			case err == nil:
				r = r.WithContext(context.WithValue(r.Context(), userKey, u))
			case !errors.Is(err, auth.ErrUnauthenticated):
				internalError(w, r, err)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// bearer is the App session token of a request. ok is false without an Authorization header of that kind.
func bearer(r *http.Request) (token string, ok bool) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	return strings.TrimSpace(token), strings.EqualFold(scheme, "Bearer")
}

// requestToken is the session token a request carries: an app's bearer token, else the browser's cookie. A request with
// a bearer token never falls back on a cookie.
func (s Server) requestToken(r *http.Request) (token string, app bool) {
	if token, ok := bearer(r); ok {
		return token, true
	}
	if c, err := r.Cookie(s.cookieName(r, SessionCookie)); err == nil {
		return c.Value, false
	}
	return "", false
}

// sessionToken is requestToken for handlers.
func (s Server) sessionToken(ctx context.Context) string {
	_, r := rawHTTP(ctx)
	token, _ := s.requestToken(r)
	return token
}

// requireSession answers 401 for private operations without a user, and gives handlers the raw request and
// writer (cookies, client IP) through the context.
func requireSession(f StrictHandlerFunc, op string) StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, req any) (any, error) {
		if _, ok := currentUser(ctx); !ok && !publicOperations[op] {
			writeError(w, http.StatusUnauthorized, "unauthorized", "log in first")
			return nil, nil
		}
		return f(context.WithValue(ctx, httpKey, httpCtx{w: w, r: r}), w, r, req)
	}
}

func currentUser(ctx context.Context) (auth.User, bool) {
	u, ok := ctx.Value(userKey).(auth.User)
	return u, ok
}

func rawHTTP(ctx context.Context) (http.ResponseWriter, *http.Request) {
	h := ctx.Value(httpKey).(httpCtx)
	return h.w, h.r
}

func (s Server) secure(r *http.Request) bool {
	return r.TLS != nil || (s.trustProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
}

// clientIP is the address the limits count. An IPv6 client is its /64: one network hands out as many addresses as one
// wants. An IPv4 address stays whole, written as IPv6 or not.
func (s Server) clientIP(r *http.Request) string {
	raw := s.clientAddr(r)
	ip, err := netip.ParseAddr(raw)
	if err != nil {
		return raw
	}
	if ip = ip.Unmap().WithZone(""); ip.Is4() {
		return ip.String()
	}
	return netip.PrefixFrom(ip, 64).Masked().String()
}

func (s Server) clientAddr(r *http.Request) string {
	if s.trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s Server) setSession(ctx context.Context, token string) {
	w, r := rawHTTP(ctx)
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(r, SessionCookie), Value: token, Path: "/", HttpOnly: true, Secure: s.secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: int(auth.AbsoluteTimeout.Seconds())})
}

func (s Server) clearCookie(ctx context.Context, name string) {
	w, r := rawHTTP(ctx)
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(r, name), Path: "/", HttpOnly: true, Secure: s.secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

func (s Server) cookieValue(ctx context.Context, name string) string {
	_, r := rawHTTP(ctx)
	if c, err := r.Cookie(s.cookieName(r, name)); err == nil {
		return c.Value
	}
	return ""
}
