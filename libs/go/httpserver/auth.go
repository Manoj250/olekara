package httpserver

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers"

	"github.com/Manoj250/olekara/libs/go/fault"
)

const KeyHeader = "X-Api-Key"

type Caller struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
	DeviceID  uuid.UUID
	ExpiresAt time.Time
}

type Verify func(ctx context.Context, token string) (Caller, error)

// Auth holds one check per security scheme named in the spec.
type Auth map[string]func(r *http.Request) (context.Context, error)

type callerKey struct{}

// CallerFrom panics when the spec marks an endpoint as open but its handler needs a caller.
func CallerFrom(ctx context.Context) Caller {
	return ctx.Value(callerKey{}).(Caller) //nolint:forcetypeassert,errcheck // see above
}

func Bearer(verify Verify) func(*http.Request) (context.Context, error) {
	return func(r *http.Request) (context.Context, error) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			return nil, fault.ErrTokenInvalid
		}
		caller, err := verify(r.Context(), token)
		if err != nil {
			return nil, err
		}

		return context.WithValue(r.Context(), callerKey{}, caller), nil
	}
}

func ServiceKey(key string) func(*http.Request) (context.Context, error) {
	if key == "" {
		panic("service API key is not configured")
	}
	want := sha256.Sum256([]byte(key))

	return func(r *http.Request) (context.Context, error) {
		// Hashing first gives both sides one length, so the compare leaks nothing.
		got := sha256.Sum256([]byte(r.Header.Get(KeyHeader)))
		if subtle.ConstantTimeCompare(got[:], want[:]) == 0 {
			return nil, fault.ErrServiceKeyInvalid
		}

		return r.Context(), nil
	}
}

func (a Auth) check(r *http.Request, route *routers.Route) (context.Context, error) {
	required := route.Spec.Security
	if route.Operation.Security != nil {
		required = *route.Operation.Security
	}
	if len(required) == 0 {
		return r.Context(), nil
	}

	return a[scheme(required[0])](r)
}

func scheme(requirement openapi3.SecurityRequirement) string {
	for name := range requirement {
		return name
	}

	return ""
}
