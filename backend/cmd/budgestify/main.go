// Command budgestify runs the Budgestify server: the JSON API under /api/v1 and the embedded web app.
//
//	budgestify              run the server
//	budgestify healthcheck  exit 0 if the local server answers /api/v1/health (Docker HEALTHCHECK)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/Rombond/budgestify/backend/internal/api"
	"github.com/Rombond/budgestify/backend/internal/auth"
	"github.com/Rombond/budgestify/backend/internal/config"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/notify"
	"github.com/Rombond/budgestify/backend/internal/store"
	"github.com/Rombond/budgestify/backend/internal/web"
)

func main() {
	run := serve
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		run = healthcheck
	}
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// newRouter is the whole HTTP surface: /api/* goes to the API (JSON errors only), everything else to the SPA.
func newRouter(o api.Options) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer, securityHeaders)
	apiHandler := api.NewHandler(o)
	r.Handle("/api", apiHandler)
	r.Handle("/api/*", apiHandler)
	r.Handle("/*", web.Handler())
	return r
}

// securityHeaders hardens every response. Scripts: same origin plus the hashes of the inline scripts of the
// built index.html (no 'unsafe-inline'). Styles keep 'unsafe-inline': SvelteKit's body wrapper, Svelte
// transitions and bits-ui set style attributes at run time. HSTS is left to the TLS-terminating proxy.
func securityHeaders(next http.Handler) http.Handler {
	script := strings.Join(append([]string{"'self'"}, web.ScriptHashes()...), " ")
	csp := "default-src 'self'; script-src " + script + "; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
		"font-src 'self' data:; connect-src 'self'; manifest-src 'self'; worker-src 'self'; frame-ancestors 'none'; " +
		"base-uri 'self'; form-action 'self'; object-src 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func serve() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, cfg.DatabaseURL)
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
	led := ledger.New(st, ledger.Options{})
	notifySvc, err := notify.New(ctx, st, led, notify.Options{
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
	loops.Go(func() { alertLoop(loopCtx, notifySvc) })

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           newRouter(api.Options{TrustProxy: cfg.TrustProxy, Auth: authSvc, Ledger: led, Notify: notifySvc}),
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
