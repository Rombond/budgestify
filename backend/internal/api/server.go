// Package api implements the HTTP API described by api/openapi.yaml. Handlers stay thin; logic lives in
// service packages.
package api

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// Version is the server build version, set at build time with -ldflags "-X ...api.Version=vX.Y.Z".
var Version = "dev"

// Server implements StrictServerInterface (generated from the OpenAPI spec).
type Server struct{}

var _ StrictServerInterface = Server{}

// GetHealth reports that the server is up, with its version.
func (Server) GetHealth(context.Context, GetHealthRequestObject) (GetHealthResponseObject, error) {
	return GetHealth200JSONResponse{Status: Ok, Version: Version}, nil
}

// Mount registers the API routes on r.
func Mount(r chi.Router) {
	HandlerFromMux(NewStrictHandler(Server{}, nil), r)
}

// NewHandler is the API alone, as an http.Handler (used by tests).
func NewHandler() http.Handler {
	r := chi.NewRouter()
	Mount(r)
	return r
}
