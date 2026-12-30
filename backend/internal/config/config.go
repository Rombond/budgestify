// Package config reads the server settings from environment variables, after loading an optional .env file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"

	"github.com/Rombond/budgestify/backend/internal/secretbox"
)

// Config holds the server settings. Secrets read from .env (PLAID_*) stay in the environment and are never logged.
type Config struct {
	// Addr is the listen address, from BUDGESTIFY_ADDR (default ":8080").
	Addr string
	// DatabaseURL is "sqlite:<path>" for now, from BUDGESTIFY_DATABASE_URL (default "sqlite:data/budgestify.db").
	DatabaseURL string
	// TrustProxy, from BUDGESTIFY_TRUST_PROXY ("true"), believes X-Forwarded-For and X-Forwarded-Proto. Set it
	// only behind a reverse proxy that overwrites them.
	TrustProxy bool
	// OIDC login, off unless BUDGESTIFY_OIDC_ISSUER is set: BUDGESTIFY_OIDC_ISSUER, _CLIENT_ID, _CLIENT_SECRET,
	// _REDIRECT_URL (https://<host>/api/v1/auth/oidc/callback), _AUTO_CREATE ("true" creates unknown Users).
	OIDC OIDC
	// RequireTwoFactor, from BUDGESTIFY_REQUIRE_TWO_FACTOR (on | off, default off), asks Two-factor of every User who has a password (ADR 0028).
	RequireTwoFactor bool
	// Web Push VAPID key pair (base64url) and contact, from BUDGESTIFY_VAPID_PUBLIC, _PRIVATE and _SUBJECT
	// (mailto: or https: URL). Without a key pair, one is generated once and kept in the database.
	VAPIDPublic, VAPIDPrivate, VAPIDSubject string
	// PushHosts, from BUDGESTIFY_PUSH_HOSTS (comma-separated), extends the allowlist of push service hosts
	// ("*" allows any named host).
	PushHosts []string
	// PushRelayURL and PushRelayKey, from BUDGESTIFY_PUSH_RELAY_URL and _KEY (both or neither), are the
	// self-hosted Push relay native apps' devices are reached through (ADR 0009). Never logged.
	PushRelayURL, PushRelayKey string
	// PushTextHidden, from BUDGESTIFY_PUSH_TEXT=off (default on), sends the relay no text of ours: devices show its generic
	// one, so neither it nor Apple or Google reads what an alert is about.
	PushTextHidden bool
	// NtfyHosts, from BUDGESTIFY_NTFY_HOSTS (comma-separated origins, scheme://host[:port]), adds ntfy servers
	// Users may use to the default https://ntfy.sh.
	NtfyHosts []string
	// OutboundPrivate, from BUDGESTIFY_OUTBOUND_PRIVATE_HOSTS (comma-separated origins), are the exact origins
	// (host and port) allowed to resolve to private addresses, such as a ntfy server on the LAN.
	OutboundPrivate []string
	// Secret is where the key that seals bank connection access tokens comes from (ADR 0008).
	Secret Secret
	// Plaid, from PLAID_CLIENT_ID, PLAID_SECRET and PLAID_ENV (sandbox | production, default sandbox). Bank
	// connections are disabled without a client id and secret.
	Plaid Plaid
	// EnableBanking, from ENABLE_BANKING_APP_ID and ENABLE_BANKING_KEY_FILE (which go together), turns that Connector on.
	EnableBanking EnableBanking
	// FakeConnector, from BUDGESTIFY_CONNECTOR=fake (the only accepted value), swaps Plaid for an in-memory
	// development connector with invented banks. Never set it on a real server.
	FakeConnector bool
	// FXFetch, from BUDGESTIFY_FX_FETCH (on | off, default on), turns the daily fetch of exchange rates from
	// the Bank of Canada and the ECB on or off (ADR 0012). Off, only the rates already stored and the Households'
	// forced rates are used.
	FXFetch bool
	// BackupDir, from BUDGESTIFY_BACKUP_DIR (default none), is where a consistent copy of the database goes every day and
	// before a migration; BackupKeep, from BUDGESTIFY_BACKUP_KEEP (default 7), is how many of each are kept.
	BackupDir  string
	BackupKeep int
	// Timezone, from BUDGESTIFY_TIMEZONE (an IANA name such as America/Toronto, default UTC), is the time zone of
	// the Households that have not chosen one, and of a User without Household (ADR 0020).
	Timezone *time.Location
	// Prices, from BUDGESTIFY_PRICES (off | yahoo | fake, default off), picks where the daily Prices of held
	// Securities come from (ADR 0014): Yahoo Finance's public chart endpoint (no key), an in-memory development
	// provider with invented Prices, or none (Prices then come from the Operations only).
	Prices string
}

// Secret is the key sources: at most one of KeyFile (BUDGESTIFY_SECRET_KEY_FILE), Key (BUDGESTIFY_SECRET_KEY,
// base64) and Passphrase (BUDGESTIFY_SECRET_PASSPHRASE); none = a key file generated next to the database.
// Previous keys (BUDGESTIFY_SECRET_KEY_PREVIOUS, comma-separated base64, and BUDGESTIFY_SECRET_KEY_PREVIOUS_FILE)
// only open values sealed before a rotation. Never logged.
type Secret struct {
	KeyFile, Key, Passphrase string
	Previous                 [][]byte
}

// Plaid is the Plaid API credentials and environment.
type Plaid struct {
	ClientID, Secret, Env string
	// Countries, from PLAID_COUNTRY_CODES (comma-separated ISO 3166-1 alpha-2, default CA,US), are those whose banks Plaid
	// Link offers. Plaid refuses a country the client is not enabled for.
	Countries []string
}

// EnableBanking is the application registered at Enable Banking: its id, and the file of its private key (PEM).
type EnableBanking struct{ AppID, KeyFile string }

// Enabled reports whether an Enable Banking application is configured.
func (e EnableBanking) Enabled() bool { return e.AppID != "" && e.KeyFile != "" }

// PlaidConnectHost is the one Plaid API origin the browser may call (Plaid Link), per PLAID_ENV; "" when Plaid is
// off or the fake connector runs.
func (c Config) PlaidConnectHost() string {
	if c.FakeConnector || !c.Plaid.Enabled() {
		return ""
	}
	return "https://" + c.Plaid.Env + ".plaid.com"
}

// Enabled reports whether Plaid credentials are configured.
func (p Plaid) Enabled() bool { return p.ClientID != "" && p.Secret != "" }

// OIDC is the OpenID Connect provider settings.
type OIDC struct {
	Issuer, ClientID, ClientSecret, RedirectURL string
	AutoCreate                                  bool
}

// Load reads the .env file named by BUDGESTIFY_ENV_FILE (default ".env", missing is fine) without overriding
// variables already set, then builds the Config.
func Load() (Config, error) {
	if err := loadEnvFile(getenv("BUDGESTIFY_ENV_FILE", ".env")); err != nil {
		return Config{}, err
	}
	c := Config{
		Addr:        getenv("BUDGESTIFY_ADDR", ":8080"),
		DatabaseURL: getenv("BUDGESTIFY_DATABASE_URL", "sqlite:data/budgestify.db"),
		TrustProxy:  getenv("BUDGESTIFY_TRUST_PROXY", "") == "true",
		OIDC: OIDC{
			Issuer:       getenv("BUDGESTIFY_OIDC_ISSUER", ""),
			ClientID:     getenv("BUDGESTIFY_OIDC_CLIENT_ID", ""),
			ClientSecret: getenv("BUDGESTIFY_OIDC_CLIENT_SECRET", ""),
			RedirectURL:  getenv("BUDGESTIFY_OIDC_REDIRECT_URL", ""),
			AutoCreate:   getenv("BUDGESTIFY_OIDC_AUTO_CREATE", "") == "true",
		},
		VAPIDPublic:  getenv("BUDGESTIFY_VAPID_PUBLIC", ""),
		VAPIDPrivate: getenv("BUDGESTIFY_VAPID_PRIVATE", ""),
		VAPIDSubject: getenv("BUDGESTIFY_VAPID_SUBJECT", ""),
		Plaid: Plaid{ClientID: getenv("PLAID_CLIENT_ID", ""), Secret: getenv("PLAID_SECRET", ""),
			Env: getenv("PLAID_ENV", "sandbox")},
		EnableBanking: EnableBanking{AppID: getenv("ENABLE_BANKING_APP_ID", ""), KeyFile: getenv("ENABLE_BANKING_KEY_FILE", "")},
	}
	switch strings.ToLower(getenv("BUDGESTIFY_REQUIRE_TWO_FACTOR", "off")) {
	case "on", "true", "1":
		c.RequireTwoFactor = true
	case "off", "false", "0":
	default:
		return Config{}, errors.New("BUDGESTIFY_REQUIRE_TWO_FACTOR must be on or off")
	}
	c.BackupDir = getenv("BUDGESTIFY_BACKUP_DIR", "")
	keep, err := strconv.Atoi(getenv("BUDGESTIFY_BACKUP_KEEP", "7"))
	if err != nil || keep < 1 || keep > 1000 {
		return Config{}, errors.New("BUDGESTIFY_BACKUP_KEEP must be a number from 1 to 1000")
	}
	c.BackupKeep = keep
	zone, err := time.LoadLocation(getenv("BUDGESTIFY_TIMEZONE", "UTC"))
	if err != nil {
		return Config{}, errors.New("BUDGESTIFY_TIMEZONE must be an IANA time zone, such as America/Toronto")
	}
	c.Timezone = zone
	c.Secret = Secret{KeyFile: getenv("BUDGESTIFY_SECRET_KEY_FILE", ""), Key: getenv("BUDGESTIFY_SECRET_KEY", ""),
		Passphrase: getenv("BUDGESTIFY_SECRET_PASSPHRASE", "")}
	if c.Secret.Key != "" {
		if _, err := secretbox.ParseKey(c.Secret.Key); err != nil {
			return Config{}, errors.New("BUDGESTIFY_SECRET_KEY must be 32 bytes, base64-encoded (openssl rand -base64 32)")
		}
	}
	for _, p := range strings.Split(getenv("BUDGESTIFY_SECRET_KEY_PREVIOUS", ""), ",") {
		if p = strings.TrimSpace(p); p != "" {
			k, err := secretbox.ParseKey(p)
			if err != nil {
				return Config{}, errors.New("BUDGESTIFY_SECRET_KEY_PREVIOUS must be comma-separated 32-byte base64 keys")
			}
			c.Secret.Previous = append(c.Secret.Previous, k)
		}
	}
	if f := getenv("BUDGESTIFY_SECRET_KEY_PREVIOUS_FILE", ""); f != "" {
		k, err := secretbox.ReadKeyFile(f)
		if err != nil {
			return Config{}, err
		}
		c.Secret.Previous = append(c.Secret.Previous, k)
	}
	switch getenv("BUDGESTIFY_CONNECTOR", "") {
	case "":
	case "fake":
		c.FakeConnector = true
	default:
		return Config{}, errors.New("BUDGESTIFY_CONNECTOR must be empty or fake")
	}
	if c.FakeConnector && c.Plaid.Enabled() {
		return Config{}, errors.New("BUDGESTIFY_CONNECTOR=fake cannot be used with PLAID_CLIENT_ID and PLAID_SECRET set: it would break the real bank connections")
	}
	if (c.EnableBanking.AppID == "") != (c.EnableBanking.KeyFile == "") {
		return Config{}, errors.New("ENABLE_BANKING_APP_ID and ENABLE_BANKING_KEY_FILE go together")
	}
	if c.FakeConnector && c.EnableBanking.Enabled() {
		return Config{}, errors.New("BUDGESTIFY_CONNECTOR=fake cannot be used with ENABLE_BANKING_APP_ID set: it would break the real bank connections")
	}
	switch strings.ToLower(getenv("BUDGESTIFY_FX_FETCH", "on")) {
	case "on", "true", "1":
		c.FXFetch = true
	case "off", "false", "0":
	default:
		return Config{}, errors.New("BUDGESTIFY_FX_FETCH must be on or off")
	}
	switch p := strings.ToLower(getenv("BUDGESTIFY_PRICES", "off")); p {
	case "yahoo", "fake", "off":
		c.Prices = p
	default:
		return Config{}, errors.New("BUDGESTIFY_PRICES must be yahoo, fake or off")
	}
	if c.Plaid.Env != "sandbox" && c.Plaid.Env != "production" {
		return Config{}, errors.New("PLAID_ENV must be sandbox or production")
	}
	for _, cc := range strings.Split(getenv("PLAID_COUNTRY_CODES", "CA,US"), ",") {
		cc = strings.ToUpper(strings.TrimSpace(cc))
		if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
			return Config{}, errors.New("PLAID_COUNTRY_CODES must be comma-separated two-letter country codes, such as FR,DE")
		}
		c.Plaid.Countries = append(c.Plaid.Countries, cc)
	}
	for _, h := range strings.Split(getenv("BUDGESTIFY_PUSH_HOSTS", ""), ",") {
		if h = strings.TrimSpace(h); h != "" {
			c.PushHosts = append(c.PushHosts, h)
		}
	}
	c.PushRelayURL = strings.TrimRight(getenv("BUDGESTIFY_PUSH_RELAY_URL", ""), "/")
	c.PushRelayKey = getenv("BUDGESTIFY_PUSH_RELAY_KEY", "")
	if (c.PushRelayURL == "") != (c.PushRelayKey == "") {
		return Config{}, errors.New("BUDGESTIFY_PUSH_RELAY_URL and BUDGESTIFY_PUSH_RELAY_KEY go together")
	}
	if u := c.PushRelayURL; u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return Config{}, errors.New("BUDGESTIFY_PUSH_RELAY_URL must be an http:// or https:// URL")
	}
	switch strings.ToLower(getenv("BUDGESTIFY_PUSH_TEXT", "on")) {
	case "on", "true", "1":
	case "off", "false", "0":
		c.PushTextHidden = true
	default:
		return Config{}, errors.New("BUDGESTIFY_PUSH_TEXT must be on or off")
	}
	for _, h := range strings.Split(getenv("BUDGESTIFY_OUTBOUND_PRIVATE_HOSTS", ""), ",") {
		if h = strings.TrimSpace(h); h != "" {
			c.OutboundPrivate = append(c.OutboundPrivate, h)
		}
	}
	for _, h := range strings.Split(getenv("BUDGESTIFY_NTFY_HOSTS", ""), ",") {
		if h = strings.TrimSpace(h); h != "" {
			c.NtfyHosts = append(c.NtfyHosts, h)
		}
	}
	if (c.VAPIDPublic == "") != (c.VAPIDPrivate == "") {
		return Config{}, errors.New("BUDGESTIFY_VAPID_PUBLIC and BUDGESTIFY_VAPID_PRIVATE go together")
	}
	if s := c.VAPIDSubject; s != "" && !strings.HasPrefix(s, "mailto:") && !strings.HasPrefix(s, "https://") {
		return Config{}, errors.New("BUDGESTIFY_VAPID_SUBJECT must be a mailto: or https:// URL")
	}
	if c.OIDC.Issuer != "" && (c.OIDC.ClientID == "" || c.OIDC.RedirectURL == "") {
		return Config{}, errors.New("BUDGESTIFY_OIDC_ISSUER needs BUDGESTIFY_OIDC_CLIENT_ID and BUDGESTIFY_OIDC_REDIRECT_URL")
	}
	return c, nil
}

// loadEnvFile loads path into the environment. Its errors never quote the file: godotenv's parse errors include
// the rest of the file, secrets included, so they are replaced by the line number of the first bad line.
func loadEnvFile(path string) error {
	body, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load %s: %w", path, err)
	}
	vars, err := godotenv.UnmarshalBytes(body)
	if err != nil {
		if line := badLine(string(body)); line > 0 {
			return fmt.Errorf("load %s: malformed env file (line %d)", path, line)
		}
		return fmt.Errorf("load %s: malformed env file", path)
	}
	for k, v := range vars {
		if _, set := os.LookupEnv(k); !set {
			if err := os.Setenv(k, v); err != nil {
				return fmt.Errorf("load %s: set %s: %w", path, k, err)
			}
		}
	}
	return nil
}

// badLine is the 1-based number of the line where parsing first fails (the shortest failing prefix), or 0.
func badLine(body string) int {
	lines := strings.Split(body, "\n")
	for i := range lines {
		if _, err := godotenv.Unmarshal(strings.Join(lines[:i+1], "\n") + "\n"); err != nil {
			return i + 1
		}
	}
	return 0
}

func getenv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
