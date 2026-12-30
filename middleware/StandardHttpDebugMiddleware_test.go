package middleware_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Benjamin142857/clientcore"
	"github.com/Benjamin142857/clientcore/middleware"
)

func newDebugMiddleware(t *testing.T, options ...middleware.StandardHttpDebugOption) *middleware.StandardHttpDebugMiddleware {
	t.Helper()
	m, err := middleware.NewStandardHttpDebugMiddleware(options...)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

type typedNilWriter struct {
	buf bytes.Buffer
}

func (w *typedNilWriter) Write(p []byte) (int, error) { return w.buf.Write(p) }

func TestStandardHttpDebugMiddlewareConstructorValidation(t *testing.T) {
	var nilWriter *typedNilWriter
	for _, tt := range []struct {
		name    string
		options []middleware.StandardHttpDebugOption
	}{
		{"nil option", []middleware.StandardHttpDebugOption{nil}},
		{"negative size", []middleware.StandardHttpDebugOption{middleware.WithDebugBodyPreviewSize(-1)}},
		{"nil writer", []middleware.StandardHttpDebugOption{middleware.WithDebugWriter(nil)}},
		{"typed nil writer", []middleware.StandardHttpDebugOption{middleware.WithDebugWriter(nilWriter)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, err := middleware.NewStandardHttpDebugMiddleware(tt.options...)
			if m != nil || !errors.Is(err, clientcore.ErrInvalidConfig) {
				t.Fatalf("m=%v err=%v, want ErrInvalidConfig", m, err)
			}
		})
	}

	// MaxInt64 is valid like GetHttpRspBody limits; zero restores default.
	newDebugMiddleware(t, middleware.WithDebugBodyPreviewSize(1<<63-1), middleware.WithDebugWriter(&bytes.Buffer{}))

	// Zero restores default and later options override earlier ones.
	var buf bytes.Buffer
	m := newDebugMiddleware(t, middleware.WithDebugBodyPreviewSize(-1), middleware.WithDebugBodyPreviewSize(0), middleware.WithDebugWriter(&buf))
	if err := m.BeforeRequest(mustDebugRequest(t, http.MethodGet, "http://example.com", nil)); err != nil {
		t.Fatalf("zero size should restore default: %v", err)
	}
}

func TestStandardHttpDebugMiddlewareZeroValueAndNil(t *testing.T) {
	sentinel := errors.New("boom")
	req := mustDebugRequest(t, http.MethodGet, "http://example.com", nil)
	for _, m := range []*middleware.StandardHttpDebugMiddleware{nil, {}} {
		if err := m.BeforeRequest(req); !errors.Is(err, clientcore.ErrInvalidConfig) {
			t.Fatalf("BeforeRequest err=%v, want ErrInvalidConfig", err)
		}
		if got := m.AfterDecode(req, nil, sentinel); got != sentinel {
			t.Fatalf("AfterDecode changed err: %v", got)
		}
		if got := m.AfterDecode(req, nil, nil); got != nil {
			t.Fatalf("AfterDecode nil err = %v", got)
		}
	}
	m := newDebugMiddleware(t)
	if err := m.BeforeRequest(nil); !errors.Is(err, clientcore.ErrInvalidConfig) {
		t.Fatalf("nil request err=%v", err)
	}
}

func TestStandardHttpDebugMiddlewareRequestAndResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Reply", "yes")
		w.Header().Add("X-Multi", "b")
		w.Header().Add("X-Multi", "a")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(append([]byte(`{"received":`), append(body, '}')...))
	}))
	defer server.Close()

	var buf bytes.Buffer
	debug := newDebugMiddleware(t, middleware.WithDebugWriter(&buf))
	client, err := clientcore.NewClientCore(
		clientcore.WithHeader(map[string]string{"X-Default": "d1", "Host": "override.example"}),
		clientcore.WithHttpMiddlewares("debug", debug),
		clientcore.WithHttpMiddlewares("inner", debugHeaderMiddleware{"X-Inner", "added"}),
	)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Received map[string]string `json:"received"`
	}
	err = client.HttpPost(context.Background(), server.URL+"/items?q=1", map[string]string{"name": "hello"}, &out)
	if err != nil {
		t.Fatalf("HttpPost: %v", err)
	}
	if out.Received["name"] != "hello" {
		t.Fatalf("server did not receive full request body: %+v", out)
	}
	got := buf.String()
	for _, want := range []string{
		"REQUEST",
		"Method  : POST",
		"URL     : " + server.URL + "/items?q=1",
		"Proto   : HTTP/1.1",
		"Host    : override.example",
		"Content-Type: application/json",
		"X-Default: d1",
		"X-Inner: added",
		`{"name":"hello"}`,
		"RESPONSE",
		"Status  : 201 Created",
		"Elapsed : ",
		"X-Reply: yes",
		`{"received":{"name":"hello"}}`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("output missing %q:\n%s", want, got)
		}
	}
	if !(strings.Index(got, "X-Multi: b") > 0 && strings.Index(got, "X-Multi: a") > strings.Index(got, "X-Multi: b")) {
		t.Fatalf("header values should be printed in slice order: %s", got)
	}
	if strings.Index(got, "X-Multi:") > strings.Index(got, "X-Reply:") {
		t.Fatalf("header keys should be sorted: %s", got)
	}
	if strings.Contains(got, "Error   :") {
		t.Fatalf("unexpected error field on success:\n%s", got)
	}
}

type debugHeaderMiddleware struct{ k, v string }

func (h debugHeaderMiddleware) BeforeRequest(req *http.Request) error {
	req.Header.Set(h.k, h.v)
	return nil
}
func (h debugHeaderMiddleware) AfterDecode(_ *http.Request, _ *http.Response, err error) error {
	return err
}

func TestStandardHttpDebugMiddlewarePreviewLimitDoesNotAffectResult(t *testing.T) {
	long := strings.Repeat("a", 100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = fmt.Fprintf(w, `{"data":%q}`, long)
	}))
	defer server.Close()

	var buf bytes.Buffer
	debug := newDebugMiddleware(t, middleware.WithDebugWriter(&buf), middleware.WithDebugBodyPreviewSize(16))
	client, err := clientcore.NewClientCore(clientcore.WithHttpMiddlewares("debug", debug))
	if err != nil {
		t.Fatal(err)
	}
	var rsp struct {
		Data string `json:"data"`
	}
	if err := client.HttpPost(context.Background(), server.URL, map[string]string{"data": long}, &rsp); err != nil {
		t.Fatalf("preview overflow must not fail call: %v", err)
	}
	if rsp.Data != long {
		t.Fatalf("decoded data length=%d, want=%d", len(rsp.Data), len(long))
	}
	out := buf.String()
	if !strings.Contains(out, "first 16 bytes, truncated") {
		t.Fatalf("truncation note missing:\n%s", out)
	}
	if strings.Contains(out, "read error:") {
		t.Fatalf("pure preview overflow must not be labeled read error:\n%s", out)
	}
	if strings.Count(out, strings.Repeat("a", 17)) != 0 {
		t.Fatalf("body preview was not bounded:\n%s", out)
	}
	// Cached body remains complete after debug preview.
}

func TestStandardHttpDebugMiddlewareErrorPassthrough(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "not-json")
	}))
	serverURL := server.URL
	server.Close() // closed server produces a transport error with nil response

	var buf bytes.Buffer
	debug := newDebugMiddleware(t, middleware.WithDebugWriter(&buf))
	client, err := clientcore.NewClientCore(clientcore.WithHttpMiddlewares("debug", debug))
	if err != nil {
		t.Fatal(err)
	}
	err = client.HttpGet(context.Background(), serverURL, nil, nil)
	if !errors.Is(err, clientcore.ErrHttpDoRequestError) {
		t.Fatalf("expected ErrHttpDoRequestError, got %v", err)
	}
	out := buf.String()
	for _, want := range []string{"Status  : <nil response>", "Error   : ", clientcore.ErrHttpDoRequestError.Error()} {
		if !strings.Contains(out, want) {
			t.Fatalf("network error output missing %q:\n%s", want, out)
		}
	}

	// Direct hook call must return the exact error value, never join or wrap it.
	sentinel := errors.New("original error")
	joined := errors.Join(sentinel, errors.New("secondary"))
	rsp := &http.Response{
		StatusCode: http.StatusBadGateway,
		Status:     "502 Bad Gateway",
		Header:     http.Header{"X-Err": {"1"}},
		Body:       io.NopCloser(strings.NewReader("bad gateway body")),
	}
	buf.Reset()
	if got := debug.AfterDecode(mustDebugRequest(t, http.MethodGet, "http://example.com", nil), rsp, joined); got != joined {
		t.Fatalf("AfterDecode returned %p, want exact %p", got, joined)
	}
	if got := debug.AfterDecode(mustDebugRequest(t, http.MethodGet, "http://example.com", nil), rsp, nil); got != nil {
		t.Fatalf("AfterDecode nil err = %v", got)
	}
	if !strings.Contains(buf.String(), "bad gateway body") || !strings.Contains(buf.String(), sentinel.Error()) {
		t.Fatalf("body or error text missing:\n%s", buf.String())
	}
}

func TestStandardHttpDebugMiddlewareCoreReadErrorPreserved(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("z", 200))
	}))
	defer server.Close()

	var buf bytes.Buffer
	debug := newDebugMiddleware(t, middleware.WithDebugWriter(&buf), middleware.WithDebugBodyPreviewSize(8))
	client, err := clientcore.NewClientCore(
		clientcore.WithMaxResponseBodySize(32),
		clientcore.WithHttpMiddlewares("debug", debug),
	)
	if err != nil {
		t.Fatal(err)
	}
	err = client.HttpGet(context.Background(), server.URL, nil, nil)
	if !errors.Is(err, clientcore.ErrHttpResponseBodyTooLarge) || !errors.Is(err, clientcore.ErrHttpReadResponseError) {
		t.Fatalf("core size error chain lost: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, strings.Repeat("z", 8)) || strings.Contains(out, strings.Repeat("z", 9)) {
		t.Fatalf("debug preview should show at most 8 bytes:\n%s", out)
	}
	if !strings.Contains(out, "Error   : ") {
		t.Fatalf("core error not printed:\n%s", out)
	}
}

type failAfterReader struct {
	data []byte
	err  error
}

func (r *failAfterReader) Close() error { return nil }

func (r *failAfterReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, r.err
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestStandardHttpDebugMiddlewareBodyReadFailureIgnored(t *testing.T) {
	var buf bytes.Buffer
	m := newDebugMiddleware(t, middleware.WithDebugWriter(&buf))
	rsp := &http.Response{
		StatusCode: http.StatusOK,
		Body:       &failAfterReader{data: []byte("partial-data"), err: errors.New("stream broken")},
	}
	// Even a non-size read failure during preview must not turn a nil operation
	// error into a failure, nor replace a non-nil incoming error.
	if got := m.AfterDecode(mustDebugRequest(t, http.MethodGet, "http://example.com", nil), rsp, nil); got != nil {
		t.Fatalf("read failure altered nil error: %v", got)
	}
	out := buf.String()
	if !strings.Contains(out, "partial-data") || !strings.Contains(out, "read error: stream broken") {
		t.Fatalf("partial body or read error note missing:\n%s", out)
	}
}

type trackingBody struct {
	io.Reader
	closed bool
}

func (b *trackingBody) Close() error { b.closed = true; return nil }

func TestStandardHttpDebugMiddlewareNonReplayableRequestBody(t *testing.T) {
	var buf bytes.Buffer
	m := newDebugMiddleware(t, middleware.WithDebugWriter(&buf), middleware.WithDebugBodyPreviewSize(10))
	full := "0123456789abcdefghijklmnopqrstuvwxyz"
	underlying := &trackingBody{Reader: strings.NewReader(full)}
	req := mustDebugRequest(t, http.MethodPost, "http://example.com", underlying)
	req.GetBody = nil // non-replayable stream installed by another component

	if err := m.BeforeRequest(req); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "0123456789") || strings.Contains(buf.String(), "0123456789a") {
		t.Fatalf("preview not truncated to 10 bytes:\n%s", buf.String())
	}
	got, err := io.ReadAll(req.Body)
	if err != nil || string(got) != full {
		t.Fatalf("request body changed: %q err=%v", got, err)
	}
	if err := req.Body.Close(); err != nil || !underlying.closed {
		t.Fatalf("underlying Close not propagated: %v closed=%v", err, underlying.closed)
	}
}

func TestStandardHttpDebugMiddlewarePreservesContextAndEmptyBody(t *testing.T) {
	var buf bytes.Buffer
	m := newDebugMiddleware(t, middleware.WithDebugWriter(&buf))
	type key struct{}
	ctx := context.WithValue(context.Background(), key{}, "kept")
	req := mustDebugRequest(t, http.MethodGet, "http://example.com", nil).WithContext(ctx)
	if err := m.BeforeRequest(req); err != nil {
		t.Fatal(err)
	}
	if req.Context().Value(key{}) != "kept" {
		t.Fatal("context value lost")
	}
	if err := m.AfterDecode(req, &http.Response{StatusCode: http.StatusNoContent, Status: "204 No Content", Body: http.NoBody}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Body    : <empty>") {
		t.Fatalf("empty body label missing:\n%s", buf.String())
	}
}

func TestStandardHttpDebugMiddlewareDefaultStdout(t *testing.T) {
	m := newDebugMiddleware(t) // no WithDebugWriter: writes to os.Stdout
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = oldStdout }()

	req := mustDebugRequest(t, http.MethodGet, "http://127.0.0.1/debug-stdout", nil)
	hookErr := m.BeforeRequest(req)
	_ = w.Close()
	os.Stdout = oldStdout
	outBytes, readErr := io.ReadAll(r)
	_ = r.Close()
	if hookErr != nil || readErr != nil {
		t.Fatalf("hookErr=%v readErr=%v", hookErr, readErr)
	}
	if !strings.Contains(string(outBytes), "http://127.0.0.1/debug-stdout") {
		t.Fatalf("default writer did not write to stdout: %s", outBytes)
	}
}

func TestStandardHttpDebugMiddlewareConcurrent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	// Intentionally pass an unsynchronized bytes.Buffer: the middleware's own
	// mutex must serialize complete block writes (verified with -race).
	var buf bytes.Buffer
	debug := newDebugMiddleware(t, middleware.WithDebugWriter(&buf))
	client, err := clientcore.NewClientCore(clientcore.WithHttpMiddlewares("debug", debug))
	if err != nil {
		t.Fatal(err)
	}
	const goroutines = 16
	const perG = 10
	var wg sync.WaitGroup
	errCh := make(chan error, goroutines*perG)
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perG; i++ {
				var rsp map[string]bool
				if err := client.HttpGet(context.Background(), server.URL, nil, &rsp); err != nil {
					errCh <- err
					continue
				}
				if !rsp["ok"] {
					errCh <- errors.New("unexpected response")
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	out := buf.String()
	if got := strings.Count(out, "[ClientCore Debug] REQUEST"); got != goroutines*perG {
		t.Fatalf("request blocks=%d, want=%d", got, goroutines*perG)
	}
	if got := strings.Count(out, "[ClientCore Debug] RESPONSE"); got != goroutines*perG {
		t.Fatalf("response blocks=%d, want=%d", got, goroutines*perG)
	}
}
func mustDebugRequest(t *testing.T, method, rawURL string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, rawURL, body)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestStandardHttpDebugStdoutMiddlewareGlobal(t *testing.T) {
	if middleware.HttpDebugStdoutMiddleware == nil {
		t.Fatal("HttpDebugStdoutMiddleware is nil")
	}
	// Writes to current os.Stdout (resolved at write time).
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = oldStdout }()

	req := mustDebugRequest(t, http.MethodGet, "http://127.0.0.1/global-stdout", nil)
	hookErr := middleware.HttpDebugStdoutMiddleware.BeforeRequest(req)
	_ = w.Close()
	os.Stdout = oldStdout
	outBytes, readErr := io.ReadAll(r)
	_ = r.Close()
	if hookErr != nil || readErr != nil || !strings.Contains(string(outBytes), "http://127.0.0.1/global-stdout") {
		t.Fatalf("hookErr=%v readErr=%v out=%s", hookErr, readErr, outBytes)
	}
}
