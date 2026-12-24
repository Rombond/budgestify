package auth

const (
	// oidcStartsPerIP is how many OIDC logins one client may start in loginFailWindow, oidcLinksPerUser how many links
	// one User may.
	oidcStartsPerIP  = 30
	oidcLinksPerUser = 10
	// maxOIDCFlows bounds the logins in progress kept: past it the oldest is forgotten, never the new one refused, so
	// that filling the table does not stop everyone's login. Pushing out a login started a minute ago takes this many
	// starts in that minute, from hundreds of networks.
	maxOIDCFlows = 10_000
)

// AllowOIDCLogin counts one OIDC login started by a client: *RateLimitedError past the limit.
func (s *Service) AllowOIDCLogin(ip string) error { return s.allowOIDC("oidc:"+ip, oidcStartsPerIP) }

func (s *Service) allowOIDC(key string, most int) error {
	if s.oidc == nil {
		return ErrOIDCDisabled
	}
	if wait, _ := s.cheap.reserve(s.now(), limitedKey{key: key, max: most}); wait > 0 {
		return &RateLimitedError{RetryAfter: wait}
	}
	return nil
}
