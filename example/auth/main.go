// Run from the module root: go run ./example/auth -mode all
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"time"

	"github.com/Benjamin142857/clientcore"
	"github.com/Benjamin142857/clientcore/middleware"
)

// tenantAuthenticator demonstrates implementing Authenticator with a struct.
type tenantAuthenticator struct {
	tenant string
	key    string
}

func (a *tenantAuthenticator) Authorize(req *http.Request) error {
	req.Header.Set("X-Tenant-ID", a.tenant)
	return (&middleware.APIKeyAuthenticator{
		Name:     "X-API-Key",
		Key:      a.key,
		Location: middleware.APIKeyInHeader,
	}).Authorize(req)
}

type authExample struct {
	name     string
	handler  middleware.Authenticator
	verify   func(*http.Request) bool
	requests int
}

func main() {
	mode := flag.String("mode", "all", "all, basic, bearer, header, query, dynamic, func, custom, composite")
	flag.Parse()
	if err := run(*mode); err != nil {
		log.New(os.Stderr, "", 0).Fatal(err)
	}
}

func run(mode string) error {
	composite, err := middleware.NewCompositeAuthenticator(
		&middleware.BearerAuthenticator{Token: "demo-access-token"},
		&middleware.APIKeyAuthenticator{
			Name:     "X-API-Key",
			Key:      "demo-api-key",
			Location: middleware.APIKeyInHeader,
		},
	)
	if err != nil {
		return err
	}

	var tokenCalls atomic.Int32
	examples := []authExample{
		{
			name:    "basic",
			handler: &middleware.BasicAuthenticator{Username: "demo-user", Password: "demo-password"},
			verify: func(req *http.Request) bool {
				username, password, ok := req.BasicAuth()
				return ok && username == "demo-user" && password == "demo-password"
			},
		},
		{
			name:    "bearer",
			handler: &middleware.BearerAuthenticator{Token: "demo-access-token"},
			verify: func(req *http.Request) bool {
				return req.Header.Get("Authorization") == "Bearer demo-access-token"
			},
		},
		{
			name: "header",
			handler: &middleware.APIKeyAuthenticator{
				Name: "X-API-Key", Key: "demo-api-key", Location: middleware.APIKeyInHeader,
			},
			verify: func(req *http.Request) bool {
				return req.Header.Get("X-API-Key") == "demo-api-key"
			},
		},
		{
			name: "query",
			handler: &middleware.APIKeyAuthenticator{
				Name: "api_key", Key: "demo-query-key", Location: middleware.APIKeyInQuery,
			},
			verify: func(req *http.Request) bool {
				query := req.URL.Query()
				return query.Get("api_key") == "demo-query-key" && query.Get("keep") == "yes" && len(query["api_key"]) == 1
			},
		},
		{
			name: "dynamic",
			handler: &middleware.DynamicBearerAuthenticator{
				TokenProvider: func(ctx context.Context) (string, error) {
					if err := ctx.Err(); err != nil {
						return "", err
					}
					// Replace with a concurrent-safe credential provider in a real SDK.
					return fmt.Sprintf("demo-dynamic-%d", tokenCalls.Add(1)), nil
				},
			},
			verify: func(req *http.Request) bool {
				return req.Header.Get("Authorization") == fmt.Sprintf("Bearer demo-dynamic-%d", tokenCalls.Load())
			},
			requests: 2,
		},
		{
			name: "func",
			handler: middleware.AuthenticatorFunc(func(req *http.Request) error {
				req.Header.Set("Authorization", "Custom demo-token")
				return nil
			}),
			verify: func(req *http.Request) bool {
				return req.Header.Get("Authorization") == "Custom demo-token"
			},
		},
		{
			name:    "custom",
			handler: &tenantAuthenticator{tenant: "demo-tenant", key: "demo-tenant-key"},
			verify: func(req *http.Request) bool {
				return req.Header.Get("X-Tenant-ID") == "demo-tenant" && req.Header.Get("X-API-Key") == "demo-tenant-key"
			},
		},
		{
			name:    "composite",
			handler: composite,
			verify: func(req *http.Request) bool {
				return req.Header.Get("Authorization") == "Bearer demo-access-token" && req.Header.Get("X-API-Key") == "demo-api-key"
			},
		},
	}

	found := false
	for _, example := range examples {
		if mode != "all" && mode != example.name {
			continue
		}
		found = true
		if err := runExample(example); err != nil {
			return fmt.Errorf("%s: %w", example.name, err)
		}
	}
	if !found {
		return fmt.Errorf("unknown mode %q; use -help for available modes", mode)
	}
	return nil
}

func runExample(example authExample) error {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !example.verify(req) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"authenticated":false}`))
			return
		}
		_ = json.NewEncoder(w).Encode(struct {
			Authenticated bool   `json:"authenticated"`
			Mode          string `json:"mode"`
		}{Authenticated: true, Mode: example.name})
	}))
	defer server.Close()

	auth, err := middleware.NewStandardHttpAuthMiddleware(example.handler)
	if err != nil {
		return err
	}
	status, err := middleware.NewStandardHttpStatusCodeMiddleware()
	if err != nil {
		return err
	}
	client, err := clientcore.NewClientCore(
		clientcore.WithHttpMiddlewares("auth", auth),
		clientcore.WithHttpMiddlewares("status", status),
	)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := 0; i < max(1, example.requests); i++ {
		var result struct {
			Authenticated bool   `json:"authenticated"`
			Mode          string `json:"mode"`
		}
		if err := client.HttpGet(ctx, server.URL+"?keep=yes&api_key=old", nil, &result); err != nil {
			return err
		}
		if !result.Authenticated || result.Mode != example.name {
			return fmt.Errorf("unexpected authentication response")
		}
		fmt.Printf("%-9s request=%d authenticated=%t\n", result.Mode, i+1, result.Authenticated)
	}
	return nil
}
