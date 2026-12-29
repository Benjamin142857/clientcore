package clientcore

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Benjamin142857/clientcore/config"
)

type testQuery struct {
	Page   int      `url:"page,omitempty"`
	Search string   `url:"q,omitempty"`
	Tags   []string `url:"tag,omitempty"`
	Skip   string   `url:"-"`
}

func TestHttpGetQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	var typedNil *testQuery
	for _, tt := range []struct {
		name  string
		query any
		want  url.Values
	}{
		{"struct", testQuery{Page: 2, Search: "a & b", Tags: []string{"one", "two"}, Skip: "hidden"}, url.Values{
			"page": {"2"}, "q": {"a & b"}, "tag": {"one", "two"}, "keep": {"yes"},
		}},
		{"pointer", &testQuery{Page: 3}, url.Values{"page": {"3"}, "keep": {"yes"}}},
		{"nil", nil, url.Values{"page": {"1"}, "keep": {"yes"}}},
		{"typed nil", typedNil, url.Values{"page": {"1"}, "keep": {"yes"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var observed url.Values
			var bodyReads int
			middleware := testHttpMiddleware{
				before: func(req *http.Request) error {
					observed = req.URL.Query()
					return nil
				},
				after: func(rsp *http.Response, err error) error {
					if err != nil {
						return err
					}
					for range 2 {
						data, readErr := GetHttpRspBody(rsp, 0)
						if readErr != nil || string(data) != `{"ok":true}` {
							t.Errorf("middleware body = %q, %v", data, readErr)
						}
						bodyReads++
					}
					return nil
				},
			}
			client, err := NewClientCore(WithHttpMiddlewares("inspect", middleware))
			if err != nil {
				t.Fatal(err)
			}
			var result struct{ OK bool }
			err = client.HttpGet(context.Background(), server.URL+"?keep=yes&page=1", tt.query, &result)
			if err != nil || !result.OK || bodyReads != 2 {
				t.Fatalf("request result=%+v, body reads=%d, error=%v", result, bodyReads, err)
			}
			if !reflect.DeepEqual(observed, tt.want) {
				t.Fatalf("query=%v, want=%v", observed, tt.want)
			}
		})
	}
}

type testHttpMiddleware struct {
	before       func(*http.Request) error
	after        func(*http.Response, error) error
	afterRequest func(*http.Request, *http.Response, error) error
}

func (m testHttpMiddleware) BeforeRequest(req *http.Request) error {
	if m.before != nil {
		return m.before(req)
	}
	return nil
}

func (m testHttpMiddleware) AfterDecode(req *http.Request, rsp *http.Response, err error) error {
	if m.afterRequest != nil {
		return m.afterRequest(req, rsp, err)
	}
	if m.after != nil {
		return m.after(rsp, err)
	}
	return err
}

func TestMiddlewareRequestContext(t *testing.T) {
	type contextKey string
	wantBeforeErr := errors.New("inner before failed")
	for _, phase := range []string{"success", "before failure", "canceled", "deadline", "read failure", "decode failure", "body limit"} {
		t.Run(phase, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Header.Get("X-Context") != "derived" {
					t.Error("request did not observe derived context")
				}
				if phase == "read failure" {
					w.Header().Set("Content-Length", "100")
				}
				if phase == "decode failure" {
					_, _ = io.WriteString(w, "invalid JSON")
					return
				}
				_, _ = io.WriteString(w, `{"ok":true}`)
			}))
			defer server.Close()
			ctx := context.WithValue(context.Background(), contextKey("caller"), "original")
			var events []string
			var cancel context.CancelFunc = func() {}
			defer func() { cancel() }()
			var request *http.Request
			outer := testHttpMiddleware{
				before: func(req *http.Request) error {
					if req == nil || req.Context() != ctx {
						t.Fatal("outer did not receive initial request context")
					}
					request = req
					events = append(events, "outer before")
					derived := context.WithValue(req.Context(), contextKey("derived"), "derived")
					if phase == "deadline" {
						derived, cancel = context.WithDeadline(derived, time.Now().Add(-time.Second))
					} else {
						derived, cancel = context.WithCancel(derived)
					}
					*req = *req.WithContext(derived)
					return nil
				},
				afterRequest: func(req *http.Request, rsp *http.Response, err error) error {
					events = append(events, "outer after")
					if req != request || req.Context().Value(contextKey("derived")) != "derived" {
						t.Error("outer after lost request or derived context")
					}
					if phase != "before failure" && req.Context().Value(contextKey("after")) != "inner" {
						t.Error("outer after did not observe inner after context update")
					}
					if (phase == "canceled" || phase == "deadline") && req.Context().Err() == nil {
						t.Error("canceled context not visible during cleanup")
					}
					if (phase == "canceled" || phase == "deadline" || phase == "before failure") && rsp != nil {
						t.Error("unexpected response before HTTP execution")
					}
					return err
				},
			}
			inner := testHttpMiddleware{
				before: func(req *http.Request) error {
					if req != request || req.Context().Value(contextKey("caller")) != "original" || req.Context().Value(contextKey("derived")) != "derived" {
						t.Error("inner did not inherit derived context")
					}
					events = append(events, "inner before")
					req.Header.Set("X-Context", req.Context().Value(contextKey("derived")).(string))
					if phase == "before failure" {
						return wantBeforeErr
					}
					if phase == "canceled" {
						cancel()
					}
					return nil
				},
				afterRequest: func(req *http.Request, _ *http.Response, err error) error {
					events = append(events, "inner after")
					*req = *req.WithContext(context.WithValue(req.Context(), contextKey("after"), "inner"))
					return err
				},
			}
			opts := []ClientCoreOption{WithHttpMiddlewares("inner", inner), WithHttpMiddlewares("outer", outer)}
			if phase == "body limit" {
				opts = append(opts, WithMaxResponseBodySize(4))
			}
			client, err := NewClientCore(opts...)
			if err != nil {
				t.Fatal(err)
			}
			var value any
			err = client.HttpGet(ctx, server.URL, nil, &value)
			var cause error
			switch phase {
			case "before failure":
				cause = wantBeforeErr
			case "canceled":
				cause = context.Canceled
			case "deadline":
				cause = context.DeadlineExceeded
			case "read failure":
				cause = io.ErrUnexpectedEOF
			case "decode failure":
				cause = ErrHttpDecodeResponseError
			case "body limit":
				cause = ErrHttpResponseBodyTooLarge
			}
			if cause == nil && err != nil || cause != nil && !errors.Is(err, cause) {
				t.Fatalf("error=%v, want=%v", err, cause)
			}
			wantEvents := []string{"outer before", "inner before", "inner after", "outer after"}
			if phase == "before failure" {
				wantEvents = []string{"outer before", "inner before", "outer after"}
			}
			if !reflect.DeepEqual(events, wantEvents) {
				t.Fatalf("events=%v, want=%v", events, wantEvents)
			}
			if ctx.Err() != nil || ctx.Value(contextKey("derived")) != nil || ctx.Value(contextKey("after")) != nil {
				t.Error("request context derivation affected caller context")
			}
		})
	}
}

type failingQueryValue struct{ err error }

func (v failingQueryValue) EncodeValues(string, *url.Values) error { return v.err }

func TestHttpGetQueryErrors(t *testing.T) {
	want := errors.New("query encoder failed")
	for _, tt := range []struct {
		name  string
		url   string
		query any
		cause error
	}{
		{"invalid type", "http://example.invalid", map[string]string{"page": "1"}, nil},
		{"invalid existing query", "http://example.invalid?bad=%zz", testQuery{Page: 2}, url.EscapeError("%zz")},
		{"encoder failure", "http://example.invalid", struct{ Value failingQueryValue }{failingQueryValue{want}}, want},
	} {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			client, err := NewClientCore(WithHttpMiddlewares("inspect", testHttpMiddleware{
				before: func(*http.Request) error { called = true; return nil },
			}))
			if err != nil {
				t.Fatal(err)
			}
			var result any
			err = client.HttpGet(context.Background(), tt.url, tt.query, &result)
			if !errors.Is(err, ErrHttpEncodeQueryError) || !errors.Is(err, ErrClientCoreError) {
				t.Fatalf("query error category lost: %v", err)
			}
			if tt.cause != nil && !errors.Is(err, tt.cause) {
				t.Fatalf("query error cause lost: %v", err)
			}
			if called {
				t.Fatal("request reached middleware despite query encoding failure")
			}
		})
	}
}

func TestHttpGetPreservesResponseReadFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	client, err := NewClientCore()
	if err != nil {
		t.Fatal(err)
	}
	var result any
	err = client.HttpGet(context.Background(), server.URL, nil, &result)
	if !errors.Is(err, ErrHttpReadResponseError) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("response read error lost: %v", err)
	}
	if result != nil {
		t.Fatal("truncated response was decoded")
	}
}

func TestRequestConfigValidation(t *testing.T) {
	called := false
	client, err := NewClientCore(WithHttpMiddlewares("inspect", testHttpMiddleware{
		before: func(_ *http.Request) error { called = true; return nil },
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, option := range []config.ClientConfigOption{
		nil,
		config.WithTimeout(-time.Second),
		config.WithHeader(map[string]string{"X-Token": "first", "x-token": "second"}),
		func(cfg *config.ClientConfig) {
			cfg.Header = map[string]string{"X-Token": "same", "x-token": "same"}
		},
	} {
		err := client.HttpGet(context.Background(), "http://example.invalid", nil, nil, option)
		if !errors.Is(err, ErrInvalidConfig) || called {
			t.Fatalf("invalid config reached middleware: called=%v err=%v", called, err)
		}
	}
	var zero ClientCore
	if err := zero.HttpGet(context.Background(), "http://example.invalid", nil, nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("uninitialized client error = %v", err)
	}
}

func TestDecodePolicy(t *testing.T) {
	for _, tt := range []struct {
		name      string
		method    string
		status    int
		body      string
		ignore    bool
		decodeErr bool
	}{
		{"head", http.MethodHead, 200, "", false, false},
		{"no content", http.MethodGet, 204, "", false, false},
		{"reset content", http.MethodGet, 205, "", false, false},
		{"ignore invalid JSON", http.MethodGet, 200, "not JSON", true, false},
		{"ignore empty", http.MethodGet, 200, "", true, false},
		{"unexpected empty", http.MethodGet, 200, "", false, true},
		{"status alone not error", http.MethodGet, 500, `{"OK":true}`, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			after := false
			client, err := NewClientCore(WithHttpMiddlewares("observe", testHttpMiddleware{after: func(rsp *http.Response, err error) error {
				after = true
				if rsp == nil {
					t.Error("missing response")
				}
				return err
			}}))
			if err != nil {
				t.Fatal(err)
			}
			var value struct{ OK bool }
			var result any = &value
			if tt.ignore {
				result = nil
			}
			err = client.HttpSend(context.Background(), tt.method, server.URL, nil, nil, result)
			if errors.Is(err, ErrHttpDecodeResponseError) != tt.decodeErr || (!tt.decodeErr && err != nil) || !after {
				t.Fatalf("error=%v after=%v", err, after)
			}
		})
	}
}

func TestJSONContentType(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{}`) }))
	defer server.Close()
	for _, tt := range []struct {
		name     string
		req      any
		override string
		want     string
	}{
		{"JSON", struct{}{}, "", "application/json"},
		{"none", nil, "", ""},
		{"override", struct{}{}, "application/custom+json", "application/custom+json"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClientCore(WithHttpMiddlewares("headers", testHttpMiddleware{before: func(req *http.Request) error {
				if tt.req != nil && req.Header.Get("Content-Type") != "application/json" {
					t.Error("default unavailable to middleware")
				}
				if tt.override != "" {
					req.Header.Set("Content-Type", tt.override)
				}
				if req.Header.Get("Content-Type") != tt.want {
					t.Errorf("Content-Type=%q", req.Header.Get("Content-Type"))
				}
				return nil
			}}))
			if err != nil {
				t.Fatal(err)
			}
			if err := client.HttpPost(context.Background(), server.URL, tt.req, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestHTTPResponseLimitAfterDecompression(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		writer := gzip.NewWriter(w)
		_, _ = io.WriteString(writer, strings.Repeat("x", 128))
		_ = writer.Close()
	}))
	defer server.Close()
	for _, tt := range []struct {
		limit    int64
		tooLarge bool
	}{{64, true}, {128, false}, {0, false}} {
		client, err := NewClientCore(WithMaxResponseBodySize(tt.limit))
		if err != nil {
			t.Fatal(err)
		}
		err = client.HttpGet(context.Background(), server.URL, nil, nil)
		if errors.Is(err, ErrHttpResponseBodyTooLarge) != tt.tooLarge || (!tt.tooLarge && err != nil) {
			t.Fatalf("limit=%d error=%v", tt.limit, err)
		}
	}
}

func TestHTTPTimeoutAndCancellation(t *testing.T) {
	for _, phase := range []string{"headers", "body"} {
		t.Run(phase, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if phase == "body" {
					w.WriteHeader(200)
					w.(http.Flusher).Flush()
				}
				<-req.Context().Done()
			}))
			defer server.Close()
			client, err := NewClientCore(WithTimeout(time.Second))
			if err != nil {
				t.Fatal(err)
			}
			for _, source := range []string{"client", "context"} {
				ctx := context.Background()
				cancel := func() {}
				options := []config.ClientConfigOption{config.WithTimeout(50 * time.Millisecond)}
				if source == "context" {
					ctx, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
					options = nil
				}
				err := client.HttpGet(ctx, server.URL, nil, nil, options...)
				cancel()
				var netErr net.Error
				category := ErrHttpDoRequestError
				if phase == "body" {
					category = ErrHttpReadResponseError
				}
				if !errors.Is(err, ErrHttpTimeout) || !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, category) || !errors.As(err, &netErr) || !netErr.Timeout() {
					t.Fatalf("%s timeout chain lost: %v", source, err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			err = client.HttpGet(ctx, server.URL, nil, nil)
			if !errors.Is(err, context.Canceled) || errors.Is(err, ErrHttpTimeout) {
				t.Fatalf("cancellation=%v", err)
			}
		})
	}
}

func TestMiddlewareUnwind(t *testing.T) {
	want := errors.New("before failed")
	var events []string
	inner := testHttpMiddleware{before: func(*http.Request) error { events = append(events, "inner before"); return want }, after: func(*http.Response, error) error { t.Error("failed before must not register after"); return nil }}
	outer := testHttpMiddleware{before: func(*http.Request) error { events = append(events, "outer before"); return nil }, after: func(rsp *http.Response, err error) error {
		events = append(events, "outer after")
		if rsp != nil || !errors.Is(err, want) {
			t.Errorf("response=%v error=%v", rsp, err)
		}
		return nil
	}}
	client, err := NewClientCore(WithHttpMiddlewares("inner", inner), WithHttpMiddlewares("outer", outer))
	if err != nil {
		t.Fatal(err)
	}
	err = client.HttpGet(context.Background(), "http://example.invalid", nil, nil)
	if err != nil || !reflect.DeepEqual(events, []string{"outer before", "inner before", "outer after"}) {
		t.Fatalf("events=%v error=%v", events, err)
	}
}

func TestHttpHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_ = json.NewEncoder(w).Encode(req.Header)
	}))
	defer server.Close()
	defaults := map[string]string{"X-Default": "default", "Content-Type": "application/default+json"}
	var expectedContentType string
	var middlewareOverride string
	client, err := NewClientCore(WithHeader(defaults), WithHttpMiddlewares("headers", testHttpMiddleware{
		before: func(req *http.Request) error {
			if got := req.Header.Get("Content-Type"); got != expectedContentType {
				t.Errorf("middleware Content-Type=%q, want=%q", got, expectedContentType)
			}
			if middlewareOverride != "" {
				req.Header.Set("Content-Type", middlewareOverride)
			}
			return nil
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	defaults["X-Default"] = "changed after construction"
	for _, tt := range []struct {
		name        string
		options     []config.ClientConfigOption
		contentType string
		defaultVal  string
		requestVal  string
		override    string
	}{
		{"defaults", nil, "application/default+json", "default", "", ""},
		{"request replaces defaults", []config.ClientConfigOption{config.WithHeader(map[string]string{"x-request": "request", "content-type": "application/request+json"})}, "application/request+json", "", "request", ""},
		{"nil clears defaults", []config.ClientConfigOption{config.WithHeader(nil)}, "application/json", "", "", ""},
		{"empty clears defaults", []config.ClientConfigOption{config.WithHeader(map[string]string{})}, "application/json", "", "", ""},
		{"custom option mutation", []config.ClientConfigOption{func(cfg *config.ClientConfig) { cfg.Header["X-Default"] = "local" }}, "application/default+json", "local", "", ""},
		{"defaults unchanged", nil, "application/default+json", "default", "", ""},
		{"middleware overrides config", nil, "application/default+json", "default", "", "application/middleware+json"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			expectedContentType, middlewareOverride = tt.contentType, tt.override
			var headers http.Header
			if err := client.HttpPost(context.Background(), server.URL, struct{}{}, &headers, tt.options...); err != nil {
				t.Fatal(err)
			}
			wantContentType := tt.contentType
			if tt.override != "" {
				wantContentType = tt.override
			}
			if headers.Get("Content-Type") != wantContentType || headers.Get("X-Default") != tt.defaultVal || headers.Get("X-Request") != tt.requestVal {
				t.Fatalf("server headers=%v", headers)
			}
		})
	}
}

func TestHttpHeadersConcurrentRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_ = json.NewEncoder(w).Encode(req.Header)
	}))
	defer server.Close()
	client, err := NewClientCore(WithHeader(map[string]string{"X-Default": "default"}))
	if err != nil {
		t.Fatal(err)
	}
	const count = 24
	results := make(chan error, count)
	for id := range count {
		go func() {
			var headers http.Header
			err := client.HttpGet(context.Background(), server.URL, nil, &headers, func(cfg *config.ClientConfig) {
				cfg.Header["X-Request"] = fmt.Sprint(id)
			})
			if err == nil && (headers.Get("X-Request") != fmt.Sprint(id) || headers.Get("X-Default") != "default") {
				err = fmt.Errorf("request %d headers=%v", id, headers)
			}
			results <- err
		}()
	}
	for range count {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if _, ok := client.defaultConfig.Header["X-Request"]; ok {
		t.Fatalf("request mutated defaults: %v", client.defaultConfig.Header)
	}
}

func TestHttpHostHeader(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_ = json.NewEncoder(w).Encode(req.Host)
	}))
	defer server.Close()
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name       string
		header     map[string]string
		options    []config.ClientConfigOption
		beforeHost string
		override   string
		reset      bool
		want       string
	}{
		{"URL default", nil, nil, serverURL.Host, "", false, serverURL.Host},
		{"configured host", map[string]string{"Host": "configured.example"}, nil, "configured.example", "", false, "configured.example"},
		{"lowercase host", map[string]string{"host": "lower.example"}, nil, "lower.example", "", false, "lower.example"},
		{"uppercase host", map[string]string{"HOST": "upper.example"}, nil, "upper.example", "", false, "upper.example"},
		{"empty host", map[string]string{"Host": ""}, nil, "", "", false, serverURL.Host},
		{"request overrides default", map[string]string{"Host": "default.example"}, []config.ClientConfigOption{config.WithHeader(map[string]string{"host": "request.example"})}, "request.example", "", false, "request.example"},
		{"request clears defaults", map[string]string{"Host": "default.example"}, []config.ClientConfigOption{config.WithHeader(nil)}, serverURL.Host, "", false, serverURL.Host},
		{"middleware overrides host", map[string]string{"Host": "configured.example"}, nil, "configured.example", "middleware.example", false, "middleware.example"},
		{"middleware restores URL host", map[string]string{"Host": "configured.example"}, nil, "configured.example", "", true, serverURL.Host},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClientCore(
				WithHeader(tt.header),
				WithHttpMiddlewares("host", testHttpMiddleware{before: func(req *http.Request) error {
					if req.Host != tt.beforeHost {
						t.Errorf("middleware Host=%q, want=%q", req.Host, tt.beforeHost)
					}
					if _, ok := req.Header["Host"]; ok {
						t.Error("Host must be stored in Request.Host only")
					}
					if req.URL.Host != serverURL.Host {
						t.Errorf("connection address changed: %q", req.URL.Host)
					}
					if tt.override != "" || tt.reset {
						req.Host = tt.override
					}
					return nil
				}}),
			)
			if err != nil {
				t.Fatal(err)
			}
			var host string
			if err := client.HttpGet(context.Background(), server.URL, nil, &host, tt.options...); err != nil {
				t.Fatal(err)
			}
			if host != tt.want {
				t.Fatalf("server Host=%q, want=%q", host, tt.want)
			}
		})
	}
}
