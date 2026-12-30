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

func newStatusMiddleware(t *testing.T, options ...middleware.StandardHttpStatusCodeOption) *middleware.StandardHttpStatusCodeMiddleware {
	t.Helper()
	m, err := middleware.NewStandardHttpStatusCodeMiddleware(options...)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStandardHttpStatusCodeMiddleware(t *testing.T) {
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
			options := []clientcore.ClientCoreOption{clientcore.WithHttpMiddlewares("status", newStatusMiddleware(t))}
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

func TestStandardHttpStatusCodeMiddlewareNoResponse(t *testing.T) {
	want := errors.New("request failed")
	err := newStatusMiddleware(t).AfterDecode(nil, nil, want)
	if err != want {
		t.Fatalf("original error replaced: %v", err)
	}
}

func TestStandardHttpStatusCodeMiddlewareCustomCodes(t *testing.T) {
	codes := []int{http.StatusAccepted, http.StatusNotFound, http.StatusNotFound}
	m := newStatusMiddleware(t, middleware.WithStatusSuccessCodes(codes...))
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

func TestStandardHttpStatusCodeMiddlewarePreservesReadFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "partial")
	}))
	defer server.Close()
	client, err := clientcore.NewClientCore(clientcore.WithHttpMiddlewares("status", newStatusMiddleware(t)))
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
	client, err := clientcore.NewClientCore(clientcore.WithHttpMiddlewares("status", newStatusMiddleware(t, middleware.WithStatusSuccessCodes(http.StatusOK))))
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

type previewResponseBody struct {
	io.Reader
	read   int
	closed int
}

func (b *previewResponseBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	b.read += n
	return n, err
}

func (b *previewResponseBody) Close() error {
	b.closed++
	return nil
}

func TestStandardHttpStatusCodeMiddlewarePreviewLimit(t *testing.T) {
	for _, tt := range []struct {
		name       string
		configured int64
		length     int
		cached     bool
	}{
		{"default exact", 0, 4096, false},
		{"default overflow", 0, 4097, false},
		{"custom below", 4, 3, false},
		{"custom exact", 4, 4, false},
		{"custom overflow", 4, 1 << 20, false},
		{"larger custom", 8192, 8193, false},
		{"cached exact", 4, 4, true},
		{"cached overflow", 4, 32, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newStatusMiddleware(t, middleware.WithStatusBodyPreviewSize(tt.configured))
			limit := tt.configured
			if limit == 0 {
				limit = clientcore.DefaultHttpStatusBodyPreviewSize
			}
			source := &previewResponseBody{Reader: strings.NewReader(strings.Repeat("x", tt.length))}
			rsp := &http.Response{StatusCode: http.StatusBadGateway, Body: source}
			if tt.cached {
				if _, err := clientcore.GetHttpRspBody(rsp, int64(tt.length+1)); err != nil {
					t.Fatal(err)
				}
			}
			readsBefore := source.read
			originalErr := errors.New("operation failed")
			err := m.AfterDecode(nil, rsp, originalErr)
			var statusErr *middleware.HttpStatusError
			if !errors.As(err, &statusErr) || !errors.Is(err, originalErr) || errors.Is(err, clientcore.ErrHttpResponseBodyTooLarge) {
				t.Fatalf("preview overflow changed operation classification: %v", err)
			}
			if len(statusErr.Body) != min(tt.length, int(limit)) || statusErr.BodyTruncated != (int64(tt.length) > limit) {
				t.Fatalf("body length=%d truncated=%v", len(statusErr.Body), statusErr.BodyTruncated)
			}
			if source.closed != 1 || (!tt.cached && int64(source.read) > limit+1) || (tt.cached && source.read != readsBefore) {
				t.Fatalf("read=%d closed=%d cached=%v", source.read, source.closed, tt.cached)
			}
		})
	}
}

func TestStandardHttpStatusCodeMiddlewarePreviewErrors(t *testing.T) {
	for _, coreLimit := range []bool{false, true} {
		source := &previewResponseBody{Reader: strings.NewReader("long response")}
		rsp := &http.Response{StatusCode: 500, Body: source}
		var originalErr error
		if coreLimit {
			_, originalErr = clientcore.GetHttpRspBody(rsp, 2)
		}
		m := newStatusMiddleware(t, middleware.WithStatusBodyPreviewSize(4))
		err := m.AfterDecode(nil, rsp, originalErr)
		var statusErr *middleware.HttpStatusError
		if !errors.As(err, &statusErr) || !statusErr.BodyTruncated || errors.Is(err, clientcore.ErrHttpResponseBodyTooLarge) != coreLimit {
			t.Fatalf("coreLimit=%v error=%v", coreLimit, err)
		}
	}
	m := newStatusMiddleware(t, middleware.WithStatusBodyPreviewSize(4))
	source := &traceFailingBody{}
	rsp := &http.Response{StatusCode: 500, Body: source}
	err := m.AfterDecode(nil, rsp, nil)
	var statusErr *middleware.HttpStatusError
	if !errors.As(err, &statusErr) || statusErr.Cause == nil || !strings.Contains(statusErr.Cause.Error(), "sensitive read failure") || !statusErr.BodyTruncated {
		t.Fatalf("read error not retained: %v", err)
	}
}

func TestStandardHttpStatusCodeMiddlewarePreviewConfig(t *testing.T) {
	for _, options := range [][]middleware.StandardHttpStatusCodeOption{
		{nil},
		{middleware.WithStatusBodyPreviewSize(-1)},
	} {
		m, err := middleware.NewStandardHttpStatusCodeMiddleware(options...)
		if m != nil || !errors.Is(err, clientcore.ErrInvalidConfig) {
			t.Fatalf("invalid options accepted: middleware=%v error=%v", m, err)
		}
	}
	var zero middleware.StandardHttpStatusCodeMiddleware
	var nilMiddleware *middleware.StandardHttpStatusCodeMiddleware
	for _, m := range []*middleware.StandardHttpStatusCodeMiddleware{&zero, nilMiddleware} {
		if err := m.BeforeRequest(nil); !errors.Is(err, clientcore.ErrInvalidConfig) {
			t.Fatalf("uninitialized middleware error=%v", err)
		}
		want := errors.New("original error")
		err := m.AfterDecode(nil, &http.Response{StatusCode: 500}, want)
		if !errors.Is(err, want) || !errors.Is(err, clientcore.ErrInvalidConfig) {
			t.Fatalf("uninitialized after lost error=%v", err)
		}
	}
}

func TestStandardHttpStatusCodeMiddlewareOptionOrder(t *testing.T) {
	for _, tt := range []struct {
		name    string
		options []middleware.StandardHttpStatusCodeOption
		status  int
		success bool
		preview int
	}{
		{"success replacement", []middleware.StandardHttpStatusCodeOption{middleware.WithStatusSuccessCodes(200), middleware.WithStatusSuccessCodes(404)}, 200, false, 4096},
		{"custom success", []middleware.StandardHttpStatusCodeOption{middleware.WithStatusSuccessCodes(200), middleware.WithStatusSuccessCodes(404)}, 404, true, 0},
		{"restore 2xx", []middleware.StandardHttpStatusCodeOption{middleware.WithStatusSuccessCodes(404), middleware.WithStatusSuccessCodes()}, 201, true, 0},
		{"restore excludes custom", []middleware.StandardHttpStatusCodeOption{middleware.WithStatusSuccessCodes(404), middleware.WithStatusSuccessCodes()}, 404, false, 4096},
		{"preview replacement", []middleware.StandardHttpStatusCodeOption{middleware.WithStatusBodyPreviewSize(2), middleware.WithStatusBodyPreviewSize(8)}, 500, false, 8},
		{"restore preview default", []middleware.StandardHttpStatusCodeOption{middleware.WithStatusBodyPreviewSize(2), middleware.WithStatusBodyPreviewSize(0)}, 500, false, 4096},
		{"combined", []middleware.StandardHttpStatusCodeOption{middleware.WithStatusSuccessCodes(201), middleware.WithStatusBodyPreviewSize(16)}, 200, false, 16},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newStatusMiddleware(t, tt.options...)
			rsp := &http.Response{StatusCode: tt.status, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 5000)))}
			defer rsp.Body.Close()
			err := m.AfterDecode(nil, rsp, nil)
			if tt.success {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var statusErr *middleware.HttpStatusError
			if !errors.As(err, &statusErr) || len(statusErr.Body) != tt.preview || !statusErr.BodyTruncated {
				t.Fatalf("status or preview option ignored: %v", err)
			}
		})
	}
}

func TestStandardHttpStatusCodeMiddlewareCachedPreviewReadFailure(t *testing.T) {
	rsp := &http.Response{StatusCode: 502, Body: &traceFailingBody{}}
	_, readErr := clientcore.GetHttpRspBody(rsp, 16)
	if readErr == nil {
		t.Fatal("expected read failure")
	}
	m := newStatusMiddleware(t, middleware.WithStatusBodyPreviewSize(2))
	err := m.AfterDecode(nil, rsp, nil)
	var statusErr *middleware.HttpStatusError
	if !errors.As(err, &statusErr) || !errors.Is(err, readErr) || errors.Is(err, clientcore.ErrHttpResponseBodyTooLarge) || string(statusErr.Body) != "pa" {
		t.Fatalf("cached preview lost original read error: %v", err)
	}
}

func TestStandardHttpStatusCodeMiddlewareReplacedResponsePreview(t *testing.T) {
	for _, coreLimit := range []bool{false, true} {
		t.Run(fmt.Sprintf("coreLimit=%t", coreLimit), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = io.WriteString(w, "original response")
			}))
			defer server.Close()
			source := &previewResponseBody{Reader: strings.NewReader(strings.Repeat("x", 1<<20))}
			status := newStatusMiddleware(t, middleware.WithStatusBodyPreviewSize(4))
			options := []clientcore.ClientCoreOption{
				clientcore.WithHttpMiddlewares("replace", traceObserver{after: func(_ *http.Request, rsp *http.Response, err error) error {
					rsp.Body = source
					return err
				}}),
				clientcore.WithHttpMiddlewares("status", status),
			}
			if coreLimit {
				options = append(options, clientcore.WithMaxResponseBodySize(2))
			}
			client, err := clientcore.NewClientCore(options...)
			if err != nil {
				t.Fatal(err)
			}
			err = client.HttpGet(context.Background(), server.URL, nil, nil)
			var statusErr *middleware.HttpStatusError
			if !errors.As(err, &statusErr) || errors.Is(err, clientcore.ErrHttpResponseBodyTooLarge) != coreLimit {
				t.Fatalf("operation classification changed: %v", err)
			}
			if string(statusErr.Body) != "xxxx" || !statusErr.BodyTruncated || source.read != 5 || source.closed != 1 {
				t.Fatalf("replacement read=%d closed=%d or incorrect preview", source.read, source.closed)
			}
		})
	}
}

func TestStandardHttpStatusCodeDeprecatedAliases(t *testing.T) {
	// Type aliases are identical types; v1.0.0 source compiles unchanged.
	var legacyType *middleware.StandardHttpStatusCoeMiddleware
	legacy, err := middleware.NewStandardHttpStatusCoeMiddleware(middleware.WithStatusSuccessCodes(201))
	if err != nil {
		t.Fatal(err)
	}
	legacyType = legacy
	var modern *middleware.StandardHttpStatusCodeMiddleware = legacyType
	if modern == nil {
		t.Fatal("alias returned nil middleware")
	}
	rsp201 := func() *http.Response {
		return &http.Response{StatusCode: http.StatusCreated, Status: "201 Created", Body: io.NopCloser(strings.NewReader(`{}`))}
	}
	if err := legacy.AfterDecode(nil, rsp201(), nil); err != nil {
		t.Fatalf("201 should succeed in legacy set: %v", err)
	}

	var legacyOpt middleware.StandardHttpStatusCoeOption = middleware.WithStatusSuccessCodes(202)
	m2, err := middleware.NewStandardHttpStatusCoeMiddleware(legacyOpt)
	if err != nil {
		t.Fatal(err)
	}
	rsp202 := &http.Response{StatusCode: http.StatusAccepted, Status: "202 Accepted", Body: io.NopCloser(strings.NewReader(`{}`))}
	if err := m2.AfterDecode(nil, rsp202, nil); err != nil {
		t.Fatalf("202 should succeed in m2 set: %v", err)
	}
	if err := m2.AfterDecode(nil, rsp201(), nil); err == nil {
		t.Fatal("201 should be rejected when only 202 is configured")
	}
}
