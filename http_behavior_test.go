package clientcore

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Benjamin142857/clientcore/config"
)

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
