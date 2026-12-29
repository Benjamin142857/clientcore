package middleware

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Benjamin142857/clientcore"
)

// Authenticator applies credentials to a request, replacing its authentication
// fields as needed. Shared implementations must support concurrent calls.
// Use req.Context() for cancellation and req.GetBody() to inspect a body copy;
// do not consume the body that will be sent. Close any body copy after use.
type Authenticator interface {
	Authorize(req *http.Request) error
}

// AuthenticatorFunc adapts a function to Authenticator. Shared functions must
// support concurrent calls. A nil function returns ErrInvalidConfig.
type AuthenticatorFunc func(req *http.Request) error

var _ Authenticator = AuthenticatorFunc(nil)

func (f AuthenticatorFunc) Authorize(req *http.Request) error {
	if f == nil {
		return fmt.Errorf("[%w]: nil authenticator function", clientcore.ErrInvalidConfig)
	}
	if req == nil {
		return fmt.Errorf("[%w]: nil authentication request", clientcore.ErrInvalidConfig)
	}
	return f(req)
}

// DynamicBearerAuthenticator obtains a token using the request context and
// applies it through BearerAuthenticator. TokenProvider is called once per
// authorization and must support concurrent calls and honor cancellation.
// The provider owns caching, expiry and refresh (for example via an OAuth library).
// Provider errors are returned unchanged and may contain provider-specific data.
// Do not modify TokenProvider while the authenticator is shared.
type DynamicBearerAuthenticator struct {
	TokenProvider func(context.Context) (string, error)
}

var _ Authenticator = (*DynamicBearerAuthenticator)(nil)

func (a *DynamicBearerAuthenticator) Authorize(req *http.Request) error {
	if req == nil {
		return fmt.Errorf("[%w]: nil authentication request", clientcore.ErrInvalidConfig)
	}
	if a == nil || a.TokenProvider == nil {
		return fmt.Errorf("[%w]: nil bearer token provider", clientcore.ErrInvalidConfig)
	}
	if err := req.Context().Err(); err != nil {
		return err
	}
	token, err := a.TokenProvider(req.Context())
	if err != nil {
		return err
	}
	if err := req.Context().Err(); err != nil {
		return err
	}
	return (&BearerAuthenticator{Token: token}).Authorize(req)
}

// CompositeAuthenticator applies handlers in order, stopping at the first error.
// Later handlers may overwrite earlier fields. Completed changes are not rolled
// back on failure. Initialize with NewCompositeAuthenticator; shared handlers
// must support concurrent calls and must not be modified during shared use.
type CompositeAuthenticator struct {
	handlers []Authenticator
}

var _ Authenticator = (*CompositeAuthenticator)(nil)

// NewCompositeAuthenticator copies the handler list and rejects empty lists and
// nil or typed nil handlers. Individual handlers retain ownership of their state.
func NewCompositeAuthenticator(handlers ...Authenticator) (*CompositeAuthenticator, error) {
	if len(handlers) == 0 {
		return nil, fmt.Errorf("[%w]: at least one authenticator is required", clientcore.ErrInvalidConfig)
	}
	for i, handler := range handlers {
		if clientcore.IsNil(handler) {
			return nil, fmt.Errorf("[%w]: nil authenticator at index %d", clientcore.ErrInvalidConfig, i)
		}
	}
	return &CompositeAuthenticator{handlers: append([]Authenticator(nil), handlers...)}, nil
}

func (a *CompositeAuthenticator) Authorize(req *http.Request) error {
	if a == nil || len(a.handlers) == 0 {
		return fmt.Errorf("[%w]: use NewCompositeAuthenticator to initialize the authenticator", clientcore.ErrInvalidConfig)
	}
	if req == nil {
		return fmt.Errorf("[%w]: nil authentication request", clientcore.ErrInvalidConfig)
	}
	for _, handler := range a.handlers {
		if err := req.Context().Err(); err != nil {
			return err
		}
		if err := handler.Authorize(req); err != nil {
			return err
		}
	}
	return nil
}

// BasicAuthenticator replaces Authorization with HTTP Basic credentials.
// Empty credentials are allowed; Username must not contain a colon.
// Do not modify its fields while it is shared by concurrent requests.
type BasicAuthenticator struct {
	Username string
	Password string
}

var _ Authenticator = (*BasicAuthenticator)(nil)

func (a *BasicAuthenticator) Authorize(req *http.Request) error {
	if req == nil {
		return fmt.Errorf("[%w]: nil authentication request", clientcore.ErrInvalidConfig)
	}
	if a == nil {
		return fmt.Errorf("[%w]: nil basic authenticator", clientcore.ErrInvalidConfig)
	}
	if strings.Contains(a.Username, ":") {
		return fmt.Errorf("[%w]: basic authentication username must not contain a colon", clientcore.ErrInvalidConfig)
	}
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	req.SetBasicAuth(a.Username, a.Password)
	return nil
}

// BearerAuthenticator replaces Authorization with a static Bearer token.
// Token follows the RFC 6750 b64token syntax and must not include "Bearer ".
// Do not modify its fields while it is shared by concurrent requests.
type BearerAuthenticator struct {
	Token string
}

var _ Authenticator = (*BearerAuthenticator)(nil)

func (a *BearerAuthenticator) Authorize(req *http.Request) error {
	if req == nil {
		return fmt.Errorf("[%w]: nil authentication request", clientcore.ErrInvalidConfig)
	}
	if a == nil {
		return fmt.Errorf("[%w]: nil bearer authenticator", clientcore.ErrInvalidConfig)
	}
	token := strings.TrimRight(a.Token, "=")
	if token == "" || strings.ContainsFunc(token, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-._~+/", r))
	}) {
		return fmt.Errorf("[%w]: invalid bearer token", clientcore.ErrInvalidConfig)
	}
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	return nil
}

// APIKeyLocation selects where APIKeyAuthenticator writes its key.
type APIKeyLocation int

const (
	APIKeyInHeader APIKeyLocation = iota
	APIKeyInQuery
)

// APIKeyAuthenticator replaces a named header or query parameter with Key.
// Header locations must use ordinary headers, not Host or transport fields.
// Query keys may appear in URLs and logs. Do not modify fields during shared use.
type APIKeyAuthenticator struct {
	Name     string
	Key      string
	Location APIKeyLocation
}

var _ Authenticator = (*APIKeyAuthenticator)(nil)

func (a *APIKeyAuthenticator) Authorize(req *http.Request) error {
	if req == nil {
		return fmt.Errorf("[%w]: nil authentication request", clientcore.ErrInvalidConfig)
	}
	if a == nil {
		return fmt.Errorf("[%w]: nil API key authenticator", clientcore.ErrInvalidConfig)
	}
	if a.Name == "" || a.Key == "" {
		return fmt.Errorf("[%w]: API key name and value must not be empty", clientcore.ErrInvalidConfig)
	}
	switch a.Location {
	case APIKeyInHeader:
		if strings.ContainsFunc(a.Name, func(r rune) bool {
			return r <= 32 || r >= 127 || strings.ContainsRune("()<>@,;:\\\"/[]?={}", r)
		}) || strings.ContainsFunc(a.Key, func(r rune) bool {
			return r == 127 || r < 32 && r != '\t'
		}) {
			return fmt.Errorf("[%w]: invalid API key header", clientcore.ErrInvalidConfig)
		}
		switch http.CanonicalHeaderKey(a.Name) {
		case "Host", "Content-Length", "Transfer-Encoding", "Trailer":
			return fmt.Errorf("[%w]: API key requires an ordinary HTTP header", clientcore.ErrInvalidConfig)
		}
		if req.Header == nil {
			req.Header = make(http.Header)
		}
		req.Header.Set(a.Name, a.Key)
	case APIKeyInQuery:
		if req.URL == nil {
			return fmt.Errorf("[%w]: API key query requires a request URL", clientcore.ErrInvalidConfig)
		}
		query, err := url.ParseQuery(req.URL.RawQuery)
		if err != nil {
			return fmt.Errorf("[%w]: invalid request query for API key authentication", clientcore.ErrInvalidConfig)
		}
		query.Set(a.Name, a.Key)
		req.URL.RawQuery = query.Encode()
	default:
		return fmt.Errorf("[%w]: invalid API key location", clientcore.ErrInvalidConfig)
	}
	return nil
}
