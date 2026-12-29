package middleware_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/Benjamin142857/clientcore"
	"github.com/Benjamin142857/clientcore/middleware"
)

func TestAuthenticators(t *testing.T) {
	for _, tt := range []struct {
		name    string
		handler middleware.Authenticator
		check   func(*testing.T, *http.Request)
	}{
		{"basic", &middleware.BasicAuthenticator{Username: "user", Password: "pass:word"}, func(t *testing.T, req *http.Request) {
			user, password, ok := req.BasicAuth()
			if !ok || user != "user" || password != "pass:word" {
				t.Fatal("basic credentials do not match")
			}
		}},
		{"empty basic", &middleware.BasicAuthenticator{}, func(t *testing.T, req *http.Request) {
			user, password, ok := req.BasicAuth()
			if !ok || user != "" || password != "" {
				t.Fatal("empty basic credentials do not match")
			}
		}},
		{"bearer", &middleware.BearerAuthenticator{Token: "aZ09-._~+/=="}, func(t *testing.T, req *http.Request) {
			if req.Header.Get("Authorization") != "Bearer aZ09-._~+/==" {
				t.Fatal("bearer authorization does not match")
			}
		}},
		{"header key", &middleware.APIKeyAuthenticator{Name: "x-api-key", Key: "secret", Location: middleware.APIKeyInHeader}, func(t *testing.T, req *http.Request) {
			if values := req.Header.Values("X-Api-Key"); len(values) != 1 || values[0] != "secret" {
				t.Fatal("API key header was not replaced")
			}
		}},
		{"query key", &middleware.APIKeyAuthenticator{Name: "api_key", Key: "a +&=/\u4e2d", Location: middleware.APIKeyInQuery}, func(t *testing.T, req *http.Request) {
			query := req.URL.Query()
			if values := query["api_key"]; len(values) != 1 || values[0] != "a +&=/\u4e2d" || query.Get("keep") != "yes" {
				t.Fatal("API key query did not preserve or replace parameters correctly")
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, "http://example.invalid/path?api_key=old&api_key=older&keep=yes", strings.NewReader("payload"))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "old")
			req.Header.Add("X-Api-Key", "old")
			req.Header.Add("X-Api-Key", "older")
			req.Header.Set("X-Keep", "yes")
			for range 2 {
				if err := tt.handler.Authorize(req); err != nil {
					t.Fatal(err)
				}
				tt.check(t, req)
			}
			body, err := io.ReadAll(req.Body)
			_ = req.Body.Close()
			if err != nil || string(body) != "payload" || req.Header.Get("X-Keep") != "yes" {
				t.Fatal("authenticator changed the body or unrelated header")
			}
		})
	}
}

func TestAuthenticatorValidation(t *testing.T) {
	for _, tt := range []struct {
		name    string
		handler middleware.Authenticator
		url     string
	}{
		{"basic colon", &middleware.BasicAuthenticator{Username: "bad:user", Password: "private-value"}, "http://example.invalid"},
		{"empty bearer", &middleware.BearerAuthenticator{}, "http://example.invalid"},
		{"bearer prefix", &middleware.BearerAuthenticator{Token: "Bearer private-value"}, "http://example.invalid"},
		{"bearer newline", &middleware.BearerAuthenticator{Token: "private-value\r\n"}, "http://example.invalid"},
		{"bearer embedded padding", &middleware.BearerAuthenticator{Token: "private=value"}, "http://example.invalid"},
		{"bearer only padding", &middleware.BearerAuthenticator{Token: "=="}, "http://example.invalid"},
		{"empty key name", &middleware.APIKeyAuthenticator{Key: "private-value"}, "http://example.invalid"},
		{"empty key", &middleware.APIKeyAuthenticator{Name: "X-Key"}, "http://example.invalid"},
		{"invalid location", &middleware.APIKeyAuthenticator{Name: "X-Key", Key: "private-value", Location: 9}, "http://example.invalid"},
		{"invalid name", &middleware.APIKeyAuthenticator{Name: "X Key", Key: "private-value"}, "http://example.invalid"},
		{"invalid value", &middleware.APIKeyAuthenticator{Name: "X-Key", Key: "private-value\n"}, "http://example.invalid"},
		{"host key", &middleware.APIKeyAuthenticator{Name: "host", Key: "private-value"}, "http://example.invalid"},
		{"length key", &middleware.APIKeyAuthenticator{Name: "Content-Length", Key: "private-value"}, "http://example.invalid"},
		{"transfer key", &middleware.APIKeyAuthenticator{Name: "Transfer-Encoding", Key: "private-value"}, "http://example.invalid"},
		{"trailer key", &middleware.APIKeyAuthenticator{Name: "Trailer", Key: "private-value"}, "http://example.invalid"},
		{"invalid query", &middleware.APIKeyAuthenticator{Name: "key", Key: "private-value", Location: middleware.APIKeyInQuery}, "http://example.invalid?bad=%zz"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, tt.url, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "original")
			originalQuery := req.URL.RawQuery
			err = tt.handler.Authorize(req)
			if !errors.Is(err, clientcore.ErrInvalidConfig) {
				t.Fatalf("validation error=%v", err)
			}
			if strings.Contains(err.Error(), "private-value") {
				t.Fatal("validation error exposed credentials")
			}
			if req.URL.RawQuery != originalQuery || req.Header.Get("Authorization") != "original" {
				t.Fatal("invalid authenticator mutated request")
			}
		})
	}
}

func TestAuthenticatorNilRequestAndHeaders(t *testing.T) {
	for _, handler := range []middleware.Authenticator{
		(*middleware.BasicAuthenticator)(nil),
		(*middleware.BearerAuthenticator)(nil),
		(*middleware.APIKeyAuthenticator)(nil),
		(*middleware.DynamicBearerAuthenticator)(nil),
	} {
		if err := handler.Authorize(&http.Request{}); !errors.Is(err, clientcore.ErrInvalidConfig) {
			t.Fatalf("nil receiver error=%v", err)
		}
	}
	for _, handler := range []middleware.Authenticator{
		&middleware.BasicAuthenticator{Username: "user"},
		&middleware.BearerAuthenticator{Token: "token"},
		&middleware.APIKeyAuthenticator{Name: "X-Key", Key: "key"},
		&middleware.APIKeyAuthenticator{Name: "key", Key: "key", Location: middleware.APIKeyInQuery},
	} {
		if err := handler.Authorize(nil); !errors.Is(err, clientcore.ErrInvalidConfig) {
			t.Fatalf("nil request error=%v", err)
		}
	}
	for _, handler := range []middleware.Authenticator{
		&middleware.BasicAuthenticator{Username: "user"},
		&middleware.BearerAuthenticator{Token: "token"},
		&middleware.APIKeyAuthenticator{Name: "X-Key", Key: "key"},
	} {
		req := &http.Request{}
		if err := handler.Authorize(req); err != nil || len(req.Header) == 0 {
			t.Fatalf("nil header initialization failed: %v", err)
		}
	}
	query := &middleware.APIKeyAuthenticator{Name: "key", Key: "key", Location: middleware.APIKeyInQuery}
	if err := query.Authorize(&http.Request{}); !errors.Is(err, clientcore.ErrInvalidConfig) {
		t.Fatalf("missing URL error=%v", err)
	}
}

func TestAuthenticatorFunc(t *testing.T) {
	want := errors.New("custom authorization failure")
	req := &http.Request{}
	var received *http.Request
	handler := middleware.AuthenticatorFunc(func(r *http.Request) error {
		received = r
		return want
	})
	if err := handler.Authorize(req); err != want || received != req {
		t.Fatalf("request forwarded=%v error=%v", received == req, err)
	}
	if err := handler.Authorize(nil); !errors.Is(err, clientcore.ErrInvalidConfig) {
		t.Fatalf("nil request error=%v", err)
	}
	var nilFunc middleware.AuthenticatorFunc
	if err := nilFunc.Authorize(req); !errors.Is(err, clientcore.ErrInvalidConfig) {
		t.Fatalf("nil function error=%v", err)
	}
}

func TestDynamicBearerAuthenticator(t *testing.T) {
	type contextKey struct{}
	ctx := context.WithValue(context.Background(), contextKey{}, "value")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.invalid", nil)
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	a := &middleware.DynamicBearerAuthenticator{TokenProvider: func(got context.Context) (string, error) {
		if got != ctx {
			t.Error("provider did not receive request context")
		}
		calls++
		if calls == 1 {
			return "first", nil
		}
		return "second", nil
	}}
	for _, token := range []string{"first", "second"} {
		if err := a.Authorize(req); err != nil || req.Header.Get("Authorization") != "Bearer "+token {
			t.Fatalf("dynamic token was not applied: %v", err)
		}
	}
	if calls != 2 {
		t.Fatalf("provider calls=%d", calls)
	}
}

func TestDynamicBearerAuthenticatorFailures(t *testing.T) {
	want := errors.New("provider failed")
	for _, tt := range []struct {
		name     string
		provider func(context.Context) (string, error)
		want     error
	}{
		{"nil provider", nil, clientcore.ErrInvalidConfig},
		{"provider error", func(context.Context) (string, error) { return "private-value", want }, want},
		{"empty token", func(context.Context) (string, error) { return "", nil }, clientcore.ErrInvalidConfig},
		{"invalid token", func(context.Context) (string, error) { return "private-value\n", nil }, clientcore.ErrInvalidConfig},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := &http.Request{Header: http.Header{"Authorization": {"original"}}}
			a := &middleware.DynamicBearerAuthenticator{TokenProvider: tt.provider}
			err := a.Authorize(req)
			if !errors.Is(err, tt.want) || req.Header.Get("Authorization") != "original" {
				t.Fatalf("error=%v; original authorization preserved=%v", err, req.Header.Get("Authorization") == "original")
			}
			if strings.Contains(err.Error(), "private-value") {
				t.Fatal("built-in error exposed token")
			}
		})
	}
	if err := (&middleware.DynamicBearerAuthenticator{}).Authorize(nil); !errors.Is(err, clientcore.ErrInvalidConfig) {
		t.Fatalf("nil request error=%v", err)
	}
}

func TestDynamicBearerAuthenticatorCancellation(t *testing.T) {
	for _, phase := range []string{"before", "during", "after"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.invalid", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "original")
			if phase == "before" {
				cancel()
			}
			started := make(chan struct{})
			calls := 0
			a := &middleware.DynamicBearerAuthenticator{TokenProvider: func(ctx context.Context) (string, error) {
				calls++
				close(started)
				if phase == "during" {
					<-ctx.Done()
					return "", ctx.Err()
				}
				cancel()
				return "token", nil
			}}
			if phase == "during" {
				go func() { <-started; cancel() }()
			}
			err = a.Authorize(req)
			if !errors.Is(err, context.Canceled) || req.Header.Get("Authorization") != "original" {
				t.Fatalf("cancellation error=%v", err)
			}
			if phase == "before" && calls != 0 {
				t.Fatal("provider called after cancellation")
			}
		})
	}
}

func TestCompositeAuthenticator(t *testing.T) {
	want := errors.New("stop")
	var events []int
	handlers := []middleware.Authenticator{
		middleware.AuthenticatorFunc(func(req *http.Request) error {
			events = append(events, 1)
			req.Header.Set("Authorization", "first")
			return nil
		}),
		middleware.AuthenticatorFunc(func(req *http.Request) error {
			events = append(events, 2)
			if req.Header.Get("Authorization") != "first" {
				t.Error("prior handler changes were not visible")
			}
			req.Header.Set("Authorization", "second")
			return want
		}),
		middleware.AuthenticatorFunc(func(*http.Request) error { events = append(events, 3); return nil }),
	}
	a, err := middleware.NewCompositeAuthenticator(handlers...)
	if err != nil {
		t.Fatal(err)
	}
	handlers[0] = nil
	req := &http.Request{Header: make(http.Header)}
	if err := a.Authorize(req); err != want || !reflect.DeepEqual(events, []int{1, 2}) || req.Header.Get("Authorization") != "second" {
		t.Fatalf("events=%v error=%v", events, err)
	}
}

func TestCompositeAuthenticatorValidation(t *testing.T) {
	var nilPointer *middleware.BasicAuthenticator
	var nilFunc middleware.AuthenticatorFunc
	for _, handlers := range [][]middleware.Authenticator{nil, {nil}, {nilPointer}, {nilFunc}} {
		a, err := middleware.NewCompositeAuthenticator(handlers...)
		if a != nil || !errors.Is(err, clientcore.ErrInvalidConfig) {
			t.Fatalf("composite=%v error=%v", a, err)
		}
	}
	var zero middleware.CompositeAuthenticator
	var nilComposite *middleware.CompositeAuthenticator
	for _, a := range []*middleware.CompositeAuthenticator{&zero, nilComposite} {
		if err := a.Authorize(&http.Request{}); !errors.Is(err, clientcore.ErrInvalidConfig) {
			t.Fatalf("uninitialized composite error=%v", err)
		}
	}
	a, err := middleware.NewCompositeAuthenticator(&middleware.BearerAuthenticator{Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Authorize(nil); !errors.Is(err, clientcore.ErrInvalidConfig) {
		t.Fatalf("nil request error=%v", err)
	}
}

func TestCompositeAuthenticatorCancellation(t *testing.T) {
	for _, cancelBefore := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		a, err := middleware.NewCompositeAuthenticator(
			middleware.AuthenticatorFunc(func(*http.Request) error { calls++; cancel(); return nil }),
			middleware.AuthenticatorFunc(func(*http.Request) error { t.Error("handler ran after cancellation"); return nil }),
		)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if cancelBefore {
			cancel()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.invalid", nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		err = a.Authorize(req)
		cancel()
		if !errors.Is(err, context.Canceled) || (cancelBefore && calls != 0) || (!cancelBefore && calls != 1) {
			t.Fatalf("cancelBefore=%v calls=%d error=%v", cancelBefore, calls, err)
		}
	}
}
