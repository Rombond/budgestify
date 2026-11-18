// Package api implements the HTTP API described by api/openapi.yaml, under /api/v1. Handlers stay thin; logic
// lives in service packages.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// Version is the server build version, set at build time with -ldflags "-X ...api.Version=vX.Y.Z".
var Version = "dev"

// BasePath is the prefix of every API route (the spec's server URL).
const BasePath = "/api/v1"

// Server implements StrictServerInterface (generated from the OpenAPI spec).
type Server struct{}

var _ StrictServerInterface = Server{}

// GetHealth reports that the server is up, with its version.
func (Server) GetHealth(context.Context, GetHealthRequestObject) (GetHealthResponseObject, error) {
	return GetHealth200JSONResponse{Status: Ok, Version: Version}, nil
}

// NewHandler is the whole /api tree: the generated routes under /api/v1, and JSON errors for anything else
// (unknown route: 404 not_found, wrong method: 405 method_not_allowed). Route "/api/*" to it unchanged.
func NewHandler() http.Handler {
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such API route")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed on this route")
	})
	strict := NewStrictHandlerWithOptions(Server{}, nil, StrictHTTPServerOptions{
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
