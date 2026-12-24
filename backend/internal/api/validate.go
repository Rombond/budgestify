package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"
)

// MaxBodyBytes caps every API request body.
const MaxBodyBytes = 64 << 10

// limitBody refuses bodies over MaxBodyBytes (413 too_large, from validateRequest or the decoder).
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > MaxBodyBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "request body too large")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

// schemaErrorMessage names the field and the rule it breaks. The default message quotes the refused value and ends in the
// logs: a login with a missing field would leave its password there.
func schemaErrorMessage(err *openapi3.SchemaError) string {
	msg := fmt.Sprintf("/%s breaks %q", strings.Join(err.JSONPointer(), "/"), err.SchemaField)
	if err.SchemaField == "required" || err.SchemaField == "properties" {
		msg += ": " + err.Reason // names the missing or unknown property
	}
	return msg
}

// newValidator checks every request against the embedded spec (parameters, Content-Type, body schema: lengths,
// ranges, additionalProperties) before it reaches a handler. Authentication is the session middleware's job.
// Requests that match no route pass through to the router's 404/405.
func newValidator() (func(http.Handler) http.Handler, error) {
	spec, err := GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("load embedded spec: %w", err)
	}
	spec.Servers = nil // routes are matched on the path below BasePath
	router, err := legacy.NewRouter(spec)
	if err != nil {
		return nil, fmt.Errorf("spec router: %w", err)
	}
	opts := &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}
	opts.WithCustomSchemaErrorFunc(schemaErrorMessage)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sub, ok := strings.CutPrefix(r.URL.Path, BasePath)
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			rr := r.Clone(r.Context())
			rr.URL.Path, rr.URL.RawPath = sub, ""
			route, params, err := router.FindRoute(rr)
			if _, noRoute := errors.AsType[*routers.RouteError](err); noRoute { // the router answers 404/405
				next.ServeHTTP(w, r)
				return
			}
			if err == nil {
				err = openapi3filter.ValidateRequest(r.Context(), &openapi3filter.RequestValidationInput{
					Request: rr, PathParams: params, Route: route, Options: opts})
			}
			if err != nil {
				var tooBig *http.MaxBytesError
				if errors.As(err, &tooBig) {
					writeError(w, http.StatusRequestEntityTooLarge, "too_large", "request body too large")
					return
				}
				logInfo(r, "request does not match the spec", err)
				writeError(w, http.StatusBadRequest, "bad_request", "the request is not valid")
				return
			}
			r.Body = rr.Body // the validator consumed and replaced the body
			next.ServeHTTP(w, r)
		})
	}, nil
}
