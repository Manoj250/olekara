// Package httpserver enforces an OpenAPI spec in front of the code generated from it.
package httpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"uuid"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/Manoj250/olekara/libs/go/fault"
)

type Options struct {
	Auth    Auth
	MaxBody int64
	Log     *slog.Logger

	requests *prometheus.HistogramVec
}

// NewOptions measures requests, unless the registry is nil. Handlers may share the options.
func NewOptions(maxBody int64, log *slog.Logger, registry prometheus.Registerer) Options {
	return Options{MaxBody: maxBody, Log: log, requests: newRequests(registry)}
}

var errPanic = errors.New("handler panicked")

type requestIDKey struct{}

func MustSpec(spec *openapi3.T, err error) *openapi3.T {
	if err != nil {
		panic(err)
	}

	return spec
}

type handler struct {
	Options

	router routers.Router
	next   http.Handler
}

func NewHandler(spec *openapi3.T, next http.Handler, options Options) http.Handler {
	spec.Servers = nil // Match paths on any host.
	router, err := legacy.NewRouter(spec)
	if err != nil {
		panic(err)
	}

	return &handler{Options: options, router: router, next: next}
}

func (h *handler) ServeHTTP(out http.ResponseWriter, r *http.Request) {
	w := &recorder{ResponseWriter: out, status: http.StatusOK}
	route, params, err := h.router.FindRoute(r)
	timer := prometheus.NewTimer(prometheus.ObserverFunc(func(seconds float64) {
		h.requests.WithLabelValues(routeName(route), strconv.Itoa(w.status)).Observe(seconds)
	}))
	defer timer.ObserveDuration()
	r = r.WithContext(context.WithValue(r.Context(), requestIDKey{}, uuid.NewV7().String()))
	defer func() {
		if cause := recover(); cause != nil {
			h.Fail(w, r, fault.ErrInternal.Wrap(fmt.Errorf("%w: %v", errPanic, cause)))
		}
	}()
	r.Body = http.MaxBytesReader(out, r.Body, h.MaxBody)
	if err != nil {
		h.Fail(w, r, fault.ErrRouteNotFound.Wrap(err))

		return
	}
	ctx, err := h.admit(r, route, params)
	if err != nil {
		h.Fail(w, r, err)

		return
	}
	h.next.ServeHTTP(w, r.WithContext(ctx)) //nolint:contextcheck // built from r
}

// admit checks identity before content, so an outsider learns nothing about the API's rules.
func (h *handler) admit(
	r *http.Request, route *routers.Route, params map[string]string,
) (context.Context, error) {
	ctx, err := h.Auth.check(r, route)
	if err != nil {
		return nil, err
	}
	rules := &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}
	rules.WithCustomSchemaErrorFunc(withoutValue)
	err = openapi3filter.ValidateRequest(ctx, &openapi3filter.RequestValidationInput{
		Request: r, PathParams: params, Route: route, Options: rules,
	})
	if err != nil {
		return nil, fault.ErrRequestInvalid.Wrap(err)
	}

	return ctx, nil
}

// withoutValue keeps a rejected password or message out of the logs.
func withoutValue(err *openapi3.SchemaError) string {
	return "/" + strings.Join(err.JSONPointer(), "/") + " breaks " + err.SchemaField
}
