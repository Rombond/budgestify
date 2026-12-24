// Command budgestify runs the Budgestify server: the JSON API under /api/v1 and the embedded web app.
//
//	budgestify              run the server
//	budgestify backup FILE  copy the database to FILE, safely while the server runs
//	budgestify reset-password LOGIN  give a User a new random password, printed once
//	budgestify healthcheck  exit 0 if the local server answers /api/v1/health (Docker HEALTHCHECK)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // the runtime image may have no time zone database

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/Rombond/budgestify/backend/internal/api"
	"github.com/Rombond/budgestify/backend/internal/auth"
	"github.com/Rombond/budgestify/backend/internal/config"
	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/connector/plaid"
	"github.com/Rombond/budgestify/backend/internal/fx"
	"github.com/Rombond/budgestify/backend/internal/fx/fxhttp"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/notify"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
	"github.com/Rombond/budgestify/backend/internal/portfolio/yahoo"
	"github.com/Rombond/budgestify/backend/internal/secretbox"
	"github.com/Rombond/budgestify/backend/internal/store"
	"github.com/Rombond/budgestify/backend/internal/web"
)

func main() {
	run := serve
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "healthcheck":
			run = healthcheck
		case "backup":
			run = backup
		case "reset-password":
			run = resetPassword
		default:
			run = func() error {
				return fmt.Errorf("unknown command %q (backup, reset-password, healthcheck, or none to serve)", os.Args[1])
			}
		}
	}
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// backup is the "budgestify backup FILE" command.
func backup() error {
	if len(os.Args) != 3 {
		return errors.New("usage: budgestify backup FILE")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := store.BackupFile(context.Background(), cfg.DatabaseURL, os.Args[2]); err != nil {
		return err
	}
	slog.Info("database copied", "file", os.Args[2])
	return nil
}

// resetPassword is the "budgestify reset-password LOGIN" command, for an Admin who is locked out.
func resetPassword() error {
	if len(os.Args) != 3 {
		return errors.New("usage: budgestify reset-password LOGIN")
	}
	ctx := context.Background()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	st, err := store.OpenWith(ctx, cfg.DatabaseURL, store.Options{BackupDir: cfg.BackupDir, BackupKeep: cfg.BackupKeep})
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	password, err := auth.New(st, auth.Options{}).GeneratePassword(ctx, os.Args[2])
	if errors.Is(err, auth.ErrNotFound) {
		return fmt.Errorf("no user has the login %q", os.Args[2])
	}
	if err != nil {
		return err
	}
	fmt.Println(password) // on stdout only, never in the logs
	slog.Info("password replaced and sessions ended: log in with the password above, then change it under Security")
	return nil
}

// backupLoop makes the day's copy of the database, checking every hour (a day the server was off has none).
func backupLoop(ctx context.Context, st *store.Store, cfg config.Config) {
	for {
		path, err := st.BackupDaily(ctx, cfg.BackupDir, time.Now().In(cfg.Timezone), cfg.BackupKeep)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			slog.Error("daily backup", "err", err)
		case path != "":
			slog.Info("database copied", "file", path)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}

// newRouter is the whole HTTP surface: /api/* goes to the API (JSON errors only), everything else to the SPA.
// plaidHost is the Plaid API origin the CSP lets the browser call ("" = none).
func newRouter(o api.Options, plaidHost string) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer, securityHeaders(plaidHost))
	apiHandler := api.NewHandler(o)
	r.Handle("/api", apiHandler)
	r.Handle("/api/*", apiHandler)
	r.Handle("/*", web.Handler())
	return r
}

// securityHeaders hardens every response. Scripts: same origin plus the hashes of the inline scripts of the
// built index.html (no 'unsafe-inline'). Plaid Link (loaded only when a User connects a bank, ADR 0008) needs
// its one script, its iframe from cdn.plaid.com and the Plaid API hosts. That script runs with the app's origin:
// the trade-off is recorded in ADR 0008. Styles keep 'unsafe-inline': SvelteKit's body wrapper, Svelte
// transitions and bits-ui set style attributes at run time. HSTS is left to the TLS-terminating proxy.
// plaidLinkScript is the only third-party script the CSP allows (Plaid's documented Link loader).
const plaidLinkScript = "https://cdn.plaid.com/link/v2/stable/link-initialize.js"

func securityHeaders(plaidHost string) func(http.Handler) http.Handler {
	script := strings.Join(append([]string{"'self'"}, web.ScriptHashes()...), " ")
	csp := "default-src 'self'; script-src " + script + " " + plaidLinkScript + "; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
		"font-src 'self' data:; connect-src 'self'" + strings.TrimRight(" "+plaidHost, " ") + "; frame-src 'self' https://cdn.plaid.com; manifest-src 'self'; worker-src 'self'; frame-ancestors 'none'; " +
		"base-uri 'self'; form-action 'self'; object-src 'none'"
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", csp)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "same-origin")
			next.ServeHTTP(w, r)
		})
	}
}

func serve() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	st, err := store.OpenWith(ctx, cfg.DatabaseURL, store.Options{BackupDir: cfg.BackupDir, BackupKeep: cfg.BackupKeep})
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	v, err := st.Version(ctx)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	slog.Info("database ready", "schema_version", v)

	authSvc := auth.New(st, auth.Options{OIDC: auth.OIDCConfig{
		Issuer: cfg.OIDC.Issuer, ClientID: cfg.OIDC.ClientID, ClientSecret: cfg.OIDC.ClientSecret,
		RedirectURL: cfg.OIDC.RedirectURL, AutoCreate: cfg.OIDC.AutoCreate},
		OnUserCreate: ledger.SeedPersonalCategories})
	go purgeLoop(ctx, authSvc)
	led := ledger.New(st, ledger.Options{Zone: cfg.Timezone})
	box, err := sealingBox(ctx, cfg, st)
	if err != nil {
		return err
	}
	private, err := notify.ParseOrigins(cfg.OutboundPrivate)
	if err != nil {
		return fmt.Errorf("BUDGESTIFY_OUTBOUND_PRIVATE_HOSTS: %w", err)
	}
	ntfyHosts, err := notify.ParseOrigins(cfg.NtfyHosts)
	if err != nil {
		return fmt.Errorf("BUDGESTIFY_NTFY_HOSTS: %w", err)
	}
	outbound := notify.Outbound{Private: private, Ntfy: ntfyHosts}
	// the relay key travels in a header: plain http only to a host the Admin listed as private (a LAN relay)
	if ro, err := relayOrigin(cfg.PushRelayURL); cfg.PushRelayURL != "" && (err != nil ||
		(ro.Scheme == "http" && !outbound.AllowsPrivateOrigin(ro))) {
		return errors.New("BUDGESTIFY_PUSH_RELAY_URL must be https, or http with its origin in BUDGESTIFY_OUTBOUND_PRIVATE_HOSTS")
	}
	relayClient := &http.Client{Timeout: notify.SendTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	notifySvc, err := notify.New(ctx, st, led, notify.Options{
		Box: box, Outbound: outbound, Relay: cfg.PushRelayURL != "",
		// the relay is the Admin's own service (maybe on the LAN): a plain client, no redirects
		Channels: &notify.HTTPChannels{Client: outbound.Client(), RelayClient: relayClient,
			RelayURL: cfg.PushRelayURL, RelayKey: cfg.PushRelayKey, RelayTextHidden: cfg.PushTextHidden},
		VAPID:     store.VAPIDKeys{Public: cfg.VAPIDPublic, Private: cfg.VAPIDPrivate},
		NewSender: func(k store.VAPIDKeys) notify.Sender { return notify.NewWebPush(k, cfg.VAPIDSubject) },
		Hosts:     append(append(notify.Hosts{}, notify.DefaultPushHosts...), cfg.PushHosts...)})
	if err != nil {
		return err
	}
	// deferred after st.Close, so it runs first: shutdown waits for a running sweep before closing the store
	// loops stop with the server, also when ListenAndServe fails; deferred after st.Close, so they finish
	// (Wait) before the store closes
	loopCtx, cancelLoops := context.WithCancel(ctx)
	var loops sync.WaitGroup
	defer loops.Wait()
	defer cancelLoops()
	if err := led.AddSeeds(ctx); err != nil {
		return err
	}
	loops.Go(func() { alertLoop(loopCtx, notifySvc) })
	loops.Go(func() { rekeyMerchants(loopCtx, led) })
	if cfg.BackupDir != "" {
		loops.Go(func() { backupLoop(loopCtx, st, cfg) })
	}
	if cfg.FXFetch {
		client := fxhttp.NewClient()
		fxSvc := fx.New(st, fx.Options{Sources: []fx.Source{fxhttp.BoC{Client: client}, fxhttp.ECB{Client: client}}})
		loops.Go(func() { fxLoop(loopCtx, fxSvc) })
	} else {
		slog.Info("exchange rate fetch off: BUDGESTIFY_FX_FETCH=off")
	}
	var priceProvider portfolio.PriceProvider
	switch cfg.Prices {
	case "yahoo":
		priceProvider = yahoo.NewClient()
	case "fake":
		slog.Warn("security prices are INVENTED by the fake development provider (BUDGESTIFY_PRICES=fake)")
		priceProvider = portfolio.DevPrices()
	default:
		slog.Info("security prices fetch off (BUDGESTIFY_PRICES=yahoo turns it on; it sends the held symbols to Yahoo Finance)")
	}
	portfolioSvc := portfolio.New(st, led, portfolio.Options{Prices: priceProvider})
	loops.Go(func() { portfolioLoop(loopCtx, portfolioSvc) })
	conns, err := bankConnections(cfg, led, st, box, portfolioSvc)
	if err != nil {
		return err
	}
	provider := ""
	if conns != nil {
		provider = conns.Provider()
		loops.Go(func() { syncLoop(loopCtx, conns) })
	}
	// Accounts fed by a connector that is not running would stay locked (no buy, sale or split): release them
	if n, err := portfolioSvc.ReleaseFeedsExcept(ctx, provider); err != nil {
		slog.Error("release holdings feeds of a connector that is not running", "err", err)
	} else if n > 0 {
		slog.Warn("released investment accounts fed by a bank connector that is not running", "accounts", n, "running", provider)
	}

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: newRouter(api.Options{TrustProxy: cfg.TrustProxy, Auth: authSvc, Ledger: led, Portfolio: portfolioSvc, Notify: notifySvc,
			Connections: conns}, cfg.PlaidConnectHost()),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errc := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", cfg.Addr, "version", api.Version)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

// purgeLoop deletes expired sessions, OIDC flows and old invitations at startup and then hourly.
func purgeLoop(ctx context.Context, a *auth.Service) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := a.Purge(ctx); err != nil && ctx.Err() == nil {
			slog.Error("purge expired auth rows", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// alertLoop sends the new Web Push alerts every notify.SweepInterval.
func alertLoop(ctx context.Context, n *notify.Service) {
	t := time.NewTicker(notify.SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		sweep(ctx, n)
	}
}

// fxLoop fetches the exchange rates half a minute after start, then every fx.RefreshInterval; a failure is
// logged and retried at the next tick, a panic is never fatal to the server.
func fxLoop(ctx context.Context, f *fx.Service) {
	wait := 30 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = fx.RefreshInterval
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("fx refresh panicked", "panic", r)
				}
			}()
			if err := f.Refresh(ctx); err != nil && ctx.Err() == nil {
				slog.Error("fetch exchange rates", "err", err)
				wait = fx.RetryInterval
			}
		}()
	}
}

// portfolioLoop refreshes the Prices of held Securities and takes the day's Net worth snapshots a minute after
// start, then every portfolio.RefreshInterval; a failure is logged and retried sooner, a panic is never fatal.
func portfolioLoop(ctx context.Context, p *portfolio.Service) {
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = portfolio.RefreshInterval
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("portfolio job panicked", "panic", r)
				}
			}()
			if err := p.RefreshPrices(ctx); err != nil && ctx.Err() == nil {
				slog.Error("fetch security prices", "err", err)
				wait = portfolio.RetryInterval
			}
			if err := p.Snapshot(ctx); err != nil && ctx.Err() == nil {
				slog.Error("net worth snapshot", "err", err)
				wait = portfolio.RetryInterval
			}
		}()
	}
}

// sweep runs one alert sweep; a panic is logged, never fatal to the server.
func sweep(ctx context.Context, n *notify.Service) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("alert sweep panicked", "panic", r)
		}
	}()
	if err := n.Sweep(ctx); err != nil && ctx.Err() == nil {
		slog.Error("send alerts", "err", err)
	}
}

// sealingBox opens the key that seals secrets at rest (bank access tokens, channel tokens), from the configured
// source or a key file generated next to the database (ADR 0008, 0009); its origin is logged, never the key. A
// missing generated key fails startup when something is already sealed with it.
func sealingBox(ctx context.Context, cfg config.Config, st *store.Store) (*secretbox.Box, error) {
	auto := ""
	if path, ok := strings.CutPrefix(cfg.DatabaseURL, "sqlite:"); ok && path != ":memory:" {
		auto = filepath.Join(filepath.Dir(path), "budgestify.key")
	}
	keep, err := st.HasBankConnections(ctx)
	if err != nil {
		return nil, err
	}
	if !keep {
		if keep, err = st.HasNotificationSecrets(ctx); err != nil {
			return nil, err
		}
	}
	key, origin, err := secretbox.Resolve(ctx, secretbox.Sources{File: cfg.Secret.KeyFile, Base64: cfg.Secret.Key,
		Passphrase: cfg.Secret.Passphrase, AutoPath: auto, KeepAuto: keep}, func(ctx context.Context) ([]byte, error) {
		return st.KDFSalt(ctx, secretbox.SaltSize, time.Now().Unix())
	})
	if err != nil {
		return nil, err
	}
	slog.Info("secret key ready", "secret_key", origin)
	return secretbox.New(key, cfg.Secret.Previous...)
}

// bankConnections is the Bank connections service, or nil (feature off, logged) without Plaid credentials.
func bankConnections(cfg config.Config, led *ledger.Service, st *store.Store, box *secretbox.Box, pf *portfolio.Service) (*connections.Service, error) {
	if cfg.FakeConnector {
		slog.Warn("bank connections use the FAKE development connector: invented banks, no Plaid (BUDGESTIFY_CONNECTOR=fake)")
		return connections.New(st, led, devConnector(), box, connections.Options{Provider: "fake", Holdings: pf}), nil
	}
	if !cfg.Plaid.Enabled() {
		slog.Info("bank connections off: PLAID_CLIENT_ID and PLAID_SECRET are not set")
		return nil, nil
	}
	pc, err := plaid.New(plaid.Config{ClientID: cfg.Plaid.ClientID, Secret: cfg.Plaid.Secret, Env: cfg.Plaid.Env})
	if err != nil {
		return nil, err
	}
	slog.Info("bank connections on", "provider", "plaid", "env", cfg.Plaid.Env)
	return connections.New(st, led, pc, box, connections.Options{Provider: "plaid", Holdings: pf}), nil
}

// syncLoop syncs the Bank connections that are due a minute after start, then every connections.SyncTick.
func syncLoop(ctx context.Context, c *connections.Service) {
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = connections.SyncTick
		syncAll(ctx, c)
	}
}

// syncAll runs one periodic sync; a panic is logged, never fatal to the server.
func syncAll(ctx context.Context, c *connections.Service) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("bank sync panicked", "panic", r)
		}
	}()
	if err := c.SyncAll(ctx); err != nil && ctx.Err() == nil {
		slog.Error("sync bank connections", "err", err)
	}
}

// rekeyMerchants recomputes the stored Merchant keys once at start when the normaliser changed; a panic is logged.
func rekeyMerchants(ctx context.Context, led *ledger.Service) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("merchant re-key panicked", "panic", r)
		}
	}()
	n, err := led.RekeyMerchants(ctx)
	switch {
	case err != nil && ctx.Err() == nil:
		slog.Error("re-key merchants", "err", err)
	case n > 0:
		slog.Info("merchant keys recomputed", "changed", n)
	}
	// then sort with those keys and the categories this version added
	if err := led.SortAll(ctx); err != nil && ctx.Err() == nil {
		slog.Error("automatic sorting", "err", err)
	}
}

// healthcheck asks the server on this machine (port from BUDGESTIFY_ADDR) for /api/v1/health.
func healthcheck() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	_, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return fmt.Errorf("BUDGESTIFY_ADDR: %w", err)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort("127.0.0.1", port) + api.BasePath + "/health")
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health: HTTP %d", resp.StatusCode)
	}
	return nil
}

// relayOrigin is the origin of the relay's base URL (which may carry a path).
func relayOrigin(raw string) (notify.Origin, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return notify.Origin{}, err
	}
	return notify.ParseOrigin(u.Scheme + "://" + u.Host)
}
