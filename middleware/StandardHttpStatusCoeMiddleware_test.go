package middleware_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Benjamin142857/clientcore"
	"github.com/Benjamin142857/clientcore/middleware"
)

func TestStandardHttpStatusCoeMiddleware(t *testing.T) {
	for _, tt := range []struct {
		name          string
		status        int
		body          string
		ignore        bool
		limit         int64
		wantCause     error
		wantTruncated bool
	}{
		{"success", 200, `{}`, false, 0, nil, false},
		{"created", 201, `{}`, false, 0, nil, false},
		{"uncommon success", 299, `{}`, false, 0, nil, false},
		{"no content", 204, "", false, 0, nil, false},
		{"success boundary", 300, `{}`, false, 0, nil, false},
		{"success malformed", 200, "bad JSON", false, 0, clientcore.ErrHttpDecodeResponseError, false},
		{"JSON error", 500, `{}`, false, 0, nil, false},
		{"HTML error", 502, "<html>bad gateway</html>", false, 0, clientcore.ErrHttpDecodeResponseError, false},
		{"ignored error result", 404, "not found", true, 0, nil, false},
		{"preview truncated", 500, strings.Repeat("x", 5000), true, 0, nil, true},
		{"size error retained", 500, strings.Repeat("x", 50), true, 8, clientcore.ErrHttpResponseBodyTooLarge, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-Request-Id", "test-id")
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			options := []clientcore.ClientCoreOption{clientcore.WithHttpMiddlewares("status", middleware.NewStandardHttpStatusCoeMiddleware())}
			if tt.limit > 0 {
				options = append(options, clientcore.WithMaxResponseBodySize(tt.limit))
			}
			client, err := clientcore.NewClientCore(options...)
			if err != nil {
				t.Fatal(err)
			}
			var value any
			var result any = &value
			if tt.ignore {
				result = nil
			}
			err = client.HttpGet(context.Background(), server.URL, nil, result)
			var statusErr *middleware.HttpStatusError
			if tt.status >= 200 && tt.status < 300 {
				if errors.As(err, &statusErr) || (tt.wantCause == nil && err != nil) || (tt.wantCause != nil && !errors.Is(err, tt.wantCause)) {
					t.Fatalf("2xx error = %v", err)
				}
				return
			}
			if !errors.As(err, &statusErr) || !errors.Is(err, middleware.ErrHttpStatus) || !errors.Is(err, clientcore.ErrClientCoreError) {
				t.Fatalf("status error chain lost: %v", err)
			}
			if tt.wantCause != nil && !errors.Is(err, tt.wantCause) {
				t.Fatalf("cause lost: %v", err)
			}
			if statusErr.StatusCode != tt.status || statusErr.Header.Get("X-Request-Id") != "test-id" || statusErr.BodyTruncated != tt.wantTruncated {
				t.Fatalf("metadata = %+v", statusErr)
			}
			wantBody := tt.body
			if tt.limit > 0 && int64(len(wantBody)) > tt.limit {
				wantBody = wantBody[:tt.limit]
			}
			if len(wantBody) > 4096 {
				wantBody = wantBody[:4096]
			}
			if string(statusErr.Body) != wantBody {
				t.Fatalf("preview length=%d, want=%d", len(statusErr.Body), len(wantBody))
			}
		})
	}
}

func TestStandardHttpStatusCoeMiddlewareNoResponse(t *testing.T) {
	want := errors.New("request failed")
	err := middleware.NewStandardHttpStatusCoeMiddleware().AfterDecode(context.Background(), nil, nil, want)
	if err != want {
		t.Fatalf("original error replaced: %v", err)
	}
}

func TestStandardHttpStatusCoeMiddlewareCustomCodes(t *testing.T) {
	codes := []int{http.StatusAccepted, http.StatusNotFound, http.StatusNotFound}
	m := middleware.NewStandardHttpStatusCoeMiddleware(codes...)
	codes[0] = http.StatusOK
	for _, tt := range []struct {
		name    string
		status  int
		body    string
		success bool
		cause   error
	}{
		{"custom success", http.StatusAccepted, `{}`, true, nil},
		{"non-2xx success", http.StatusNotFound, `{}`, true, nil},
		{"custom success preserves decode error", http.StatusNotFound, "bad JSON", true, clientcore.ErrHttpDecodeResponseError},
		{"200 excluded", http.StatusOK, `{}`, false, nil},
		{"201 excluded", http.StatusCreated, `{}`, false, nil},
		{"unlisted failure", http.StatusInternalServerError, `{}`, false, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			client, err := clientcore.NewClientCore(clientcore.WithHttpMiddlewares("status", m))
			if err != nil {
				t.Fatal(err)
			}
			var value any
			err = client.HttpGet(context.Background(), server.URL, nil, &value)
			if errors.Is(err, middleware.ErrHttpStatus) == tt.success {
				t.Fatalf("status=%d success=%v error=%v", tt.status, tt.success, err)
			}
			if tt.success && tt.cause == nil && err != nil {
				t.Fatalf("accepted status returned error: %v", err)
			}
			if tt.cause != nil && !errors.Is(err, tt.cause) {
				t.Fatalf("cause lost: %v", err)
			}
		})
	}
}

func TestStandardHttpStatusCoeMiddlewarePreservesReadFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "partial")
	}))
	defer server.Close()
	client, err := clientcore.NewClientCore(clientcore.WithHttpMiddlewares("status", middleware.NewStandardHttpStatusCoeMiddleware()))
	if err != nil {
		t.Fatal(err)
	}
	err = client.HttpGet(context.Background(), server.URL, nil, nil)
	var statusErr *middleware.HttpStatusError
	if !errors.As(err, &statusErr) || !errors.Is(err, clientcore.ErrHttpReadResponseError) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("read failure chain lost: %v", err)
	}
	if !statusErr.BodyTruncated || string(statusErr.Body) != "partial" {
		t.Fatalf("partial response metadata = %+v", statusErr)
	}
}

func TestSharedClientConcurrentRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":%q}`, req.URL.Query().Get("id"))
	}))
	defer server.Close()
	client, err := clientcore.NewClientCore(clientcore.WithHttpMiddlewares("status", middleware.NewStandardHttpStatusCoeMiddleware(http.StatusOK)))
	if err != nil {
		t.Fatal(err)
	}
	const count = 24
	results := make(chan error, count)
	for id := range count {
		go func() {
			query := struct {
				ID int `url:"id"`
			}{ID: id}
			var result struct{ ID string }
			err := client.HttpGet(context.Background(), server.URL, query, &result)
			if err == nil && result.ID != fmt.Sprint(id) {
				err = fmt.Errorf("request %d received id %q", id, result.ID)
			}
			results <- err
		}()
	}
	for range count {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}
