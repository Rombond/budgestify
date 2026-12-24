// Package api implements the HTTP API described by api/openapi.yaml, under /api/v1. Handlers stay thin; logic
// lives in service packages.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Rombond/budgestify/backend/internal/auth"
	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/notify"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
)

// Version is the server build version, set at build time with -ldflags "-X ...api.Version=vX.Y.Z".
var Version = "dev"

// BasePath is the prefix of every API route (the spec's server URL).
const BasePath = "/api/v1"

// Server implements StrictServerInterface (generated from the OpenAPI spec).
type Server struct {
	auth       *auth.Service
	ledger     *ledger.Service
	notify     *notify.Service
	portfolio  *portfolio.Service
	conns      *connections.Service
	trustProxy bool
}

var _ StrictServerInterface = Server{}

// Options are the API's dependencies.
type Options struct {
	Auth *auth.Service
	// Ledger serves Households, Accounts, Categories, Transactions and Transfers.
	Ledger *ledger.Service
	// Portfolio serves Securities, Operations, Positions, Contribution room and Net worth.
	Portfolio *portfolio.Service
	// Notify serves Web Push subscriptions, preferences and test notifications.
	Notify *notify.Service
	// Connections serves Bank connections; nil when the server has no Plaid configuration or secret key
	// (503 connector_unavailable).
	Connections *connections.Service
	// TrustProxy makes the server believe X-Forwarded-For (client IP, rightmost entry) and X-Forwarded-Proto
	// (Secure cookies): set it only behind a reverse proxy that overwrites them.
	TrustProxy bool
}

// healthTimeout bounds the database read of the health check.
const healthTimeout = 3 * time.Second

// GetHealth reports that the server is up and reads its database, with its version.
func (s Server) GetHealth(ctx context.Context, _ GetHealthRequestObject) (GetHealthResponseObject, error) {
	if s.auth != nil {
		ctx, cancel := context.WithTimeout(ctx, healthTimeout)
		defer cancel()
		if _, err := s.auth.SetupRequired(ctx); err != nil {
			slog.Error("health check: the database does not answer", "err", err)
			return GetHealthdefaultJSONResponse{StatusCode: http.StatusServiceUnavailable,
				Body: Error{Code: "unavailable", Message: "the database does not answer"}}, nil
		}
	}
	return GetHealth200JSONResponse{Status: HealthStatusOk, Version: Version}, nil
}

// NewHandler is the whole /api tree: the generated routes under /api/v1, and JSON errors for anything else
// (unknown route: 404 not_found, wrong method: 405 method_not_allowed). Route "/api/*" to it unchanged.
// Every request goes through the CSRF check and session lookup; operations not listed in publicOperations
// answer 401 without a session.
func NewHandler(o Options) http.Handler {
	srv := Server{auth: o.Auth, ledger: o.Ledger, notify: o.Notify, portfolio: o.Portfolio, conns: o.Connections, trustProxy: o.TrustProxy}
	validate, err := newValidator()
	if err != nil {
		panic(err) // the embedded spec is generated with the code: broken only by a bad build
	}
	r := chi.NewRouter()
	r.Use(noStore, limitBody, srv.checkOrigin, validate, srv.loadUser)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such API route")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed on this route")
	})
	strict := NewStrictHandlerWithOptions(srv, []StrictMiddlewareFunc{requireSession}, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.InfoContext(r.Context(), "bad request", "path", r.URL.Path, "err", err)
			writeError(w, http.StatusBadRequest, "bad_request", "the request is not valid")
		},
		ResponseErrorHandlerFunc: internalError,
	})
	HandlerWithOptions(strict, ChiServerOptions{
		BaseURL:    BasePath,
		BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.InfoContext(r.Context(), "bad parameters", "path", r.URL.Path, "err", err)
			writeError(w, http.StatusBadRequest, "bad_request", "the request parameters are not valid")
		},
	})
	return r
}

// internalError logs err and sends a generic 500: raw Go errors never reach clients.
func internalError(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal server error")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Error{Code: code, Message: message})
}

func logInfo(r *http.Request, msg string, err error) {
	slog.InfoContext(r.Context(), msg, "path", r.URL.Path, "err", err)
}
