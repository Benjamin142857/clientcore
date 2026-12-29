package middleware_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Benjamin142857/clientcore"
	"github.com/Benjamin142857/clientcore/middleware"
)

func TestStandardHttpAuthMiddlewareValidation(t *testing.T) {
	var nilPointer *middleware.BasicAuthenticator
	var nilFunc middleware.AuthenticatorFunc
	for _, handler := range []middleware.Authenticator{nil, nilPointer, nilFunc} {
		m, err := middleware.NewStandardHttpAuthMiddleware(handler)
		if m != nil || !errors.Is(err, clientcore.ErrInvalidConfig) {
			t.Fatalf("middleware=%v error=%v", m, err)
		}
	}
	var zero middleware.StandardHttpAuthMiddleware
	if err := zero.BeforeRequest(&http.Request{}); !errors.Is(err, clientcore.ErrInvalidConfig) {
		t.Fatalf("zero middleware error=%v", err)
	}
	m, err := middleware.NewStandardHttpAuthMiddleware(&middleware.BearerAuthenticator{Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.BeforeRequest(nil); !errors.Is(err, clientcore.ErrInvalidConfig) {
		t.Fatalf("nil request error=%v", err)
	}
	want := errors.New("decode failed")
	if got := m.AfterDecode(nil, nil, want); got != want {
		t.Fatalf("original error replaced: %v", got)
	}
	if err := m.AfterDecode(nil, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestStandardHttpAuthMiddlewareFailure(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	want := errors.New("credentials unavailable")
	m, err := middleware.NewStandardHttpAuthMiddleware(middleware.AuthenticatorFunc(func(*http.Request) error { return want }))
	if err != nil {
		t.Fatal(err)
	}
	client, err := clientcore.NewClientCore(clientcore.WithHttpMiddlewares("auth", m))
	if err != nil {
		t.Fatal(err)
	}
	err = client.HttpGet(context.Background(), server.URL, nil, nil)
	if !errors.Is(err, want) || !errors.Is(err, clientcore.ErrMiddleWareError) || requests.Load() != 0 {
		t.Fatalf("error=%v requests=%d", err, requests.Load())
	}
}

func TestStandardHttpAuthMiddlewareCustomHandler(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		if req.Host != "virtual.example" || req.Header.Get("Authorization") != "Custom token" || string(body) != `{"OK":true}` {
			t.Error("server received unexpected host, credentials or payload")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	type contextKey struct{}
	ctx := context.WithValue(context.Background(), contextKey{}, "context-value")
	calls := 0
	m, err := middleware.NewStandardHttpAuthMiddleware(middleware.AuthenticatorFunc(func(req *http.Request) error {
		calls++
		if req.Context() != ctx || req.Host != "virtual.example" || req.Header.Get("X-Configured") != "yes" {
			t.Error("authenticator did not receive context or configured request fields")
		}
		body, err := req.GetBody()
		if err != nil {
			return err
		}
		defer body.Close()
		data, err := io.ReadAll(body)
		if err != nil || string(data) != `{"OK":true}` {
			t.Error("authenticator could not inspect body copy")
		}
		req.Header.Set("Authorization", "Custom token")
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	client, err := clientcore.NewClientCore(
		clientcore.WithHeader(map[string]string{"Host": "virtual.example", "X-Configured": "yes"}),
		clientcore.WithHttpMiddlewares("auth", m),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.HttpPost(ctx, server.URL, struct{ OK bool }{true}, nil); err != nil || calls != 1 {
		t.Fatalf("calls=%d error=%v", calls, err)
	}
}

func TestStandardHttpAuthMiddlewareConcurrentRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"authorization": req.Header.Get("Authorization"),
			"key":           req.Header.Get("X-Api-Key"),
			"query":         req.URL.Query().Get("api_key"),
			"id":            req.URL.Query().Get("id"),
		})
	}))
	defer server.Close()
	composite, err := middleware.NewCompositeAuthenticator(
		&middleware.APIKeyAuthenticator{Name: "X-Api-Key", Key: "key"},
		&middleware.APIKeyAuthenticator{Name: "api_key", Key: "key", Location: middleware.APIKeyInQuery},
		&middleware.DynamicBearerAuthenticator{TokenProvider: func(context.Context) (string, error) { return "token", nil }},
		middleware.AuthenticatorFunc(func(req *http.Request) error {
			if req.Header.Get("X-Api-Key") != "key" || req.URL.Query().Get("api_key") != "key" || req.Header.Get("Authorization") != "Bearer token" {
				return errors.New("composed authentication fields missing")
			}
			return nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name    string
		handler middleware.Authenticator
		field   string
		want    string
	}{
		{"basic", &middleware.BasicAuthenticator{Username: "user", Password: "pass"}, "authorization", "Basic dXNlcjpwYXNz"},
		{"bearer", &middleware.BearerAuthenticator{Token: "token"}, "authorization", "Bearer token"},
		{"header", &middleware.APIKeyAuthenticator{Name: "X-Api-Key", Key: "key"}, "key", "key"},
		{"query", &middleware.APIKeyAuthenticator{Name: "api_key", Key: "key", Location: middleware.APIKeyInQuery}, "query", "key"},
		{"dynamic bearer", &middleware.DynamicBearerAuthenticator{TokenProvider: func(context.Context) (string, error) { return "token", nil }}, "authorization", "Bearer token"},
		{"composite", composite, "authorization", "Bearer token"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, err := middleware.NewStandardHttpAuthMiddleware(tt.handler)
			if err != nil {
				t.Fatal(err)
			}
			client, err := clientcore.NewClientCore(
				clientcore.WithHeader(map[string]string{"Authorization": "old", "X-Api-Key": "old"}),
				clientcore.WithHttpMiddlewares("auth", m),
			)
			if err != nil {
				t.Fatal(err)
			}
			const count = 12
			results := make(chan error, count)
			for id := range count {
				go func() {
					query := struct {
						ID int `url:"id"`
					}{id}
					var value map[string]string
					err := client.HttpGet(context.Background(), server.URL+"?api_key=old", query, &value)
					if err == nil && (value[tt.field] != tt.want || value["id"] != fmt.Sprint(id)) {
						err = fmt.Errorf("request %d received unexpected authentication or id", id)
					}
					results <- err
				}()
			}
			for range count {
				if err := <-results; err != nil {
					t.Error(err)
				}
			}
		})
	}
}

func TestStandardHttpAuthMiddlewareOrderAndRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/" {
			http.Redirect(w, req, "/final", http.StatusFound)
			return
		}
		if req.Header.Get("Authorization") != "Custom final" {
			t.Error("authentication did not use the final request fields")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	var calls int
	auth, err := middleware.NewStandardHttpAuthMiddleware(middleware.AuthenticatorFunc(func(req *http.Request) error {
		calls++
		req.Header.Set("Authorization", "Custom "+req.Header.Get("X-Final"))
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	modifier, err := middleware.NewStandardHttpAuthMiddleware(middleware.AuthenticatorFunc(func(req *http.Request) error {
		req.Header.Set("X-Final", "final")
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	client, err := clientcore.NewClientCore(
		clientcore.WithHttpMiddlewares("auth", auth),
		clientcore.WithHttpMiddlewares("modifier", modifier),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.HttpGet(context.Background(), server.URL, nil, nil); err != nil || calls != 1 {
		t.Fatalf("authentication calls=%d error=%v", calls, err)
	}
}
