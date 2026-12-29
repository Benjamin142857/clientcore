package middleware_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"github.com/Benjamin142857/clientcore"
	"github.com/Benjamin142857/clientcore/config"
	"github.com/Benjamin142857/clientcore/middleware"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	collector "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"
)

func newTraceRecorder(t *testing.T) (*sdktrace.TracerProvider, *tracetest.SpanRecorder) {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	return provider, recorder
}

func traceAttributes(span sdktrace.ReadOnlySpan) map[string]attribute.Value {
	values := make(map[string]attribute.Value)
	for _, attr := range span.Attributes() {
		values[string(attr.Key)] = attr.Value
	}
	return values
}

func TestStandardHttpOtelTraceMiddlewareTracerName(t *testing.T) {
	const defaultName = "github.com/Benjamin142857/clientcore/middleware"
	for _, tt := range []struct {
		name    string
		options []middleware.StandardHttpOtelTraceOption
		want    string
	}{
		{"default", nil, defaultName},
		{"custom", []middleware.StandardHttpOtelTraceOption{middleware.WithOtelTracerName("example.com/payment-sdk")}, "example.com/payment-sdk"},
		{"empty", []middleware.StandardHttpOtelTraceOption{middleware.WithOtelTracerName("")}, defaultName},
		{"last option wins", []middleware.StandardHttpOtelTraceOption{middleware.WithOtelTracerName("first"), middleware.WithOtelTracerName("second")}, "second"},
		{"reset default", []middleware.StandardHttpOtelTraceOption{middleware.WithOtelTracerName("custom"), middleware.WithOtelTracerName("")}, defaultName},
	} {
		t.Run(tt.name, func(t *testing.T) {
			provider, recorder := newTraceRecorder(t)
			options := append([]middleware.StandardHttpOtelTraceOption{middleware.WithOtelTracerProvider(provider)}, tt.options...)
			m, err := middleware.NewStandardHttpOtelTraceMiddleware(options...)
			if err != nil {
				t.Fatal(err)
			}
			req, err := http.NewRequest(http.MethodGet, "http://example.invalid", nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.BeforeRequest(req); err != nil {
				t.Fatal(err)
			}
			if err := m.AfterDecode(req, &http.Response{StatusCode: 204}, nil); err != nil {
				t.Fatal(err)
			}
			spans := recorder.Ended()
			if len(spans) != 1 {
				t.Fatalf("ended spans=%d", len(spans))
			}
			if got := spans[0].InstrumentationScope().Name; got != tt.want {
				t.Fatalf("scope name=%q, want=%q", got, tt.want)
			}
			if spans[0].Name() != "HTTP GET" {
				t.Fatal("tracer name changed span name")
			}
		})
	}
}

type traceObserver struct {
	before func(*http.Request) error
	after  func(*http.Request, *http.Response, error) error
}

func (o traceObserver) BeforeRequest(req *http.Request) error {
	if o.before != nil {
		return o.before(req)
	}
	return nil
}
func (o traceObserver) AfterDecode(req *http.Request, rsp *http.Response, err error) error {
	if o.after != nil {
		return o.after(req, rsp, err)
	}
	return err
}

func TestStandardHttpOtelTraceMiddlewareParentAndPropagation(t *testing.T) {
	for _, parentKind := range []string{"root", "local", "remote", "unsampled"} {
		t.Run(parentKind, func(t *testing.T) {
			provider, recorder := newTraceRecorder(t)
			ctx := context.Background()
			var parent trace.Span
			if parentKind == "local" {
				ctx, parent = provider.Tracer("test").Start(ctx, "parent")
				defer parent.End()
			} else if parentKind == "remote" || parentKind == "unsampled" {
				flags := "01"
				if parentKind == "unsampled" {
					flags = "00"
				}
				ctx = (propagation.TraceContext{}).Extract(ctx, propagation.MapCarrier{
					"traceparent": "00-12345678901234567890123456789012-1234567890123456-" + flags,
					"tracestate":  "vendor=value",
				})
			}
			parentContext := trace.SpanContextFromContext(ctx)
			var downstream trace.SpanContext
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				downstream = trace.SpanContextFromContext((propagation.TraceContext{}).Extract(req.Context(), propagation.HeaderCarrier(req.Header)))
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()
			tracing, err := middleware.NewStandardHttpOtelTraceMiddleware(middleware.WithOtelTracerProvider(provider))
			if err != nil {
				t.Fatal(err)
			}
			var observed trace.SpanContext
			client, err := clientcore.NewClientCore(
				clientcore.WithHeader(map[string]string{"traceparent": "stale", "tracestate": "old=state", "Authorization": "secret"}),
				clientcore.WithHttpMiddlewares("observer", traceObserver{before: func(req *http.Request) error {
					observed = trace.SpanContextFromContext(req.Context())
					return nil
				}}),
				clientcore.WithHttpMiddlewares("trace", tracing),
			)
			if err != nil {
				t.Fatal(err)
			}
			if err := client.HttpGet(ctx, server.URL+"/secret-path?token=secret", nil, nil); err != nil {
				t.Fatal(err)
			}
			if !observed.IsValid() || downstream.TraceID() != observed.TraceID() || downstream.SpanID() != observed.SpanID() {
				t.Fatal("trace context was not propagated")
			}
			if parentContext.IsValid() && (parentContext.TraceID() != observed.TraceID() || parentContext.SpanID() == observed.SpanID()) {
				t.Fatal("child did not inherit trace or did not create a new span")
			}
			if parentKind == "root" && downstream.TraceState().String() != "" {
				t.Fatal("unrelated tracestate retained")
			}
			spans := recorder.Ended()
			if parentKind == "unsampled" {
				if len(spans) != 0 || observed.IsSampled() {
					t.Fatal("parent sampling decision not respected")
				}
				return
			}
			if len(spans) != 1 || spans[0].SpanKind() != trace.SpanKindClient || spans[0].Parent().SpanID() != parentContext.SpanID() {
				t.Fatalf("unexpected client span or parent: %d spans", len(spans))
			}
			attrs := traceAttributes(spans[0])
			if attrs["http.response.status_code"].AsInt64() != 204 || spans[0].Status().Code != codes.Unset {
				t.Fatal("incorrect successful response attributes")
			}
			for key, value := range attrs {
				if strings.Contains(value.Emit(), "secret") || strings.Contains(key, "body") || strings.Contains(key, "header") {
					t.Fatal("sensitive attributes recorded by default")
				}
			}
		})
	}
}

func TestStandardHttpOtelTraceMiddlewareErrorsAndBodies(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		body   string
		limit  int64
		cause  error
	}{
		{"success", 200, `{"ok":true}`, 0, nil},
		{"decode", 200, "not JSON", 0, clientcore.ErrHttpDecodeResponseError},
		{"status", 503, `{"ok":true}`, 0, middleware.ErrHttpStatus},
		{"limited", 200, `{"ok":true}`, 4, clientcore.ErrHttpResponseBodyTooLarge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			provider, recorder := newTraceRecorder(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				body, _ := io.ReadAll(req.Body)
				if string(body) != `{"payload":"unchanged"}` {
					t.Error("capture consumed or modified outgoing body")
				}
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			tracing, err := middleware.NewStandardHttpOtelTraceMiddleware(
				middleware.WithOtelTracerProvider(provider),
				middleware.WithOtelBodyCapture(middleware.OtelBodyCapture{Request: true, Response: true, MaxBytes: 8}),
			)
			if err != nil {
				t.Fatal(err)
			}
			options := []clientcore.ClientCoreOption{
				clientcore.WithHttpMiddlewares("status", newStatusMiddleware(t)),
				clientcore.WithHttpMiddlewares("trace", tracing),
			}
			if tt.limit > 0 {
				options = append(options, clientcore.WithMaxResponseBodySize(tt.limit))
			}
			client, err := clientcore.NewClientCore(options...)
			if err != nil {
				t.Fatal(err)
			}
			var result any
			err = client.HttpPost(context.Background(), server.URL, map[string]string{"payload": "unchanged"}, &result)
			if (tt.cause == nil && err != nil) || (tt.cause != nil && !errors.Is(err, tt.cause)) {
				t.Fatalf("operation error=%v", err)
			}
			spans := recorder.Ended()
			if len(spans) != 1 {
				t.Fatalf("ended spans=%d", len(spans))
			}
			attrs := traceAttributes(spans[0])
			if attrs["clientcore.http.request.body.content"].AsString() != `{"payloa` || !attrs["clientcore.http.request.body.truncated"].AsBool() {
				t.Fatal("request capture not bounded")
			}
			want := tt.body
			if tt.limit > 0 {
				want = want[:tt.limit]
			}
			if len(want) > 8 {
				want = want[:8]
			}
			if attrs["clientcore.http.response.body.content"].AsString() != want {
				t.Fatal("response capture bypassed bound or core limit")
			}
			if (spans[0].Status().Code == codes.Error) != (tt.cause != nil) {
				t.Fatal("span error classification does not match result")
			}
		})
	}
}

func TestStandardHttpOtelTraceMiddlewareRedaction(t *testing.T) {
	for _, fail := range []bool{false, true} {
		provider, recorder := newTraceRecorder(t)
		tracing, err := middleware.NewStandardHttpOtelTraceMiddleware(
			middleware.WithOtelTracerProvider(provider),
			middleware.WithOtelBodyCapture(middleware.OtelBodyCapture{
				Request: true, MaxBytes: 8,
				Redact: func(_ context.Context, data []byte) ([]byte, error) {
					if len(data) > 8 {
						t.Error("redactor received unbounded content")
					}
					if fail {
						return nil, errors.New("secret must not appear")
					}
					return []byte("REDACTED-long"), nil
				},
			}),
		)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest(http.MethodPost, "http://example.invalid", strings.NewReader("secretsecret"))
		if err := tracing.BeforeRequest(req); err != nil {
			t.Fatal(err)
		}
		want := errors.New("failure includes secret and URL")
		if err := tracing.AfterDecode(req, nil, want); err != want {
			t.Fatal("trace replaced operation error")
		}
		span := recorder.Ended()[0]
		attrs := traceAttributes(span)
		_, captured := attrs["clientcore.http.request.body.content"]
		if fail && captured || !fail && attrs["clientcore.http.request.body.content"].AsString() != "REDACTED" {
			t.Fatal("redaction failure leaked content or output limit missing")
		}
		for _, event := range span.Events() {
			for _, attr := range event.Attributes {
				if strings.Contains(attr.Value.Emit(), "secret") {
					t.Fatal("raw error exported")
				}
			}
		}
	}
}

func TestStandardHttpOtelTraceMiddlewareFailureAndConcurrency(t *testing.T) {
	provider, recorder := newTraceRecorder(t)
	tracing, err := middleware.NewStandardHttpOtelTraceMiddleware(middleware.WithOtelTracerProvider(provider))
	if err != nil {
		t.Fatal(err)
	}
	want := errors.New("auth failed")
	auth, _ := middleware.NewStandardHttpAuthMiddleware(middleware.AuthenticatorFunc(func(*http.Request) error { return want }))
	client, _ := clientcore.NewClientCore(clientcore.WithHttpMiddlewares("auth", auth), clientcore.WithHttpMiddlewares("trace", tracing))
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			if err := client.HttpGet(context.Background(), "http://example.invalid", nil, nil); !errors.Is(err, want) {
				t.Error("original middleware failure lost")
			}
		})
	}
	wg.Wait()
	spans := recorder.Ended()
	seen := make(map[trace.SpanID]bool)
	for _, span := range spans {
		seen[span.SpanContext().SpanID()] = true
		if span.Status().Code != codes.Error {
			t.Error("early failure not recorded")
		}
	}
	if len(spans) != 24 || len(seen) != 24 {
		t.Fatal("concurrent span state mixed or not ended")
	}
}

func TestStandardHttpOtelTraceMiddlewareWithDynamicAuthContext(t *testing.T) {
	type contextKey struct{}
	for _, phase := range []string{"success", "provider failure", "canceled"} {
		t.Run(phase, func(t *testing.T) {
			provider, recorder := newTraceRecorder(t)
			tracing, err := middleware.NewStandardHttpOtelTraceMiddleware(middleware.WithOtelTracerProvider(provider))
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if phase != "success" || req.Header.Get("Authorization") != "Bearer token" {
					t.Error("unexpected request or authorization")
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()
			want := errors.New("provider unavailable")
			var observed trace.SpanContext
			var cancel context.CancelFunc = func() {}
			defer func() { cancel() }()
			auth, err := middleware.NewStandardHttpAuthMiddleware(&middleware.DynamicBearerAuthenticator{
				TokenProvider: func(ctx context.Context) (string, error) {
					if ctx.Value(contextKey{}) != "derived" || !trace.SpanContextFromContext(ctx).Equal(observed) {
						t.Error("dynamic auth did not inherit derived trace context")
					}
					switch phase {
					case "provider failure":
						return "", want
					case "canceled":
						cancel()
						return "token", nil
					}
					return "token", nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			afterCalled := false
			modifier := traceObserver{
				before: func(req *http.Request) error {
					observed = trace.SpanContextFromContext(req.Context())
					ctx, requestCancel := context.WithCancel(context.WithValue(req.Context(), contextKey{}, "derived"))
					cancel = requestCancel
					*req = *req.WithContext(ctx)
					return nil
				},
				after: func(req *http.Request, _ *http.Response, err error) error {
					afterCalled = true
					if !trace.SpanContextFromContext(req.Context()).Equal(observed) || req.Context().Value(contextKey{}) != "derived" {
						t.Error("after hook lost context")
					}
					if phase == "canceled" && !errors.Is(req.Context().Err(), context.Canceled) {
						t.Error("after hook did not observe cancellation")
					}
					return err
				},
			}
			client, err := clientcore.NewClientCore(
				clientcore.WithHttpMiddlewares("auth", auth),
				clientcore.WithHttpMiddlewares("modifier", modifier),
				clientcore.WithHttpMiddlewares("trace", tracing),
			)
			if err != nil {
				t.Fatal(err)
			}
			err = client.HttpGet(context.Background(), server.URL, nil, nil)
			if phase == "success" && err != nil || phase == "provider failure" && !errors.Is(err, want) || phase == "canceled" && !errors.Is(err, context.Canceled) {
				t.Fatalf("phase=%s error=%v", phase, err)
			}
			spans := recorder.Ended()
			if !afterCalled || !observed.IsValid() || len(spans) != 1 || !spans[0].SpanContext().Equal(observed) {
				t.Fatal("cleanup or trace completion failed")
			}
			if (spans[0].Status().Code == codes.Error) != (phase != "success") {
				t.Fatal("incorrect span failure status")
			}
		})
	}
}

func TestStandardHttpOtelTraceMiddlewareValidation(t *testing.T) {
	for _, opts := range [][]middleware.StandardHttpOtelTraceOption{
		{nil}, {middleware.WithOtelTracerProvider(nil)}, {middleware.WithOtelPropagator(nil)},
		{middleware.WithOtelTracerProvider((*sdktrace.TracerProvider)(nil))},
		{middleware.WithOtelBodyCapture(middleware.OtelBodyCapture{MaxBytes: -1})},
	} {
		m, err := middleware.NewStandardHttpOtelTraceMiddleware(opts...)
		if m != nil || !errors.Is(err, clientcore.ErrInvalidConfig) {
			t.Fatalf("middleware=%v error=%v", m, err)
		}
	}
	var zero middleware.StandardHttpOtelTraceMiddleware
	if err := zero.BeforeRequest(&http.Request{}); !errors.Is(err, clientcore.ErrInvalidConfig) {
		t.Fatal("zero middleware accepted")
	}
}

type traceFailingBody struct{ closed bool }

func (*traceFailingBody) Read(p []byte) (int, error) {
	return copy(p, "part"), errors.New("sensitive read failure")
}
func (b *traceFailingBody) Close() error { b.closed = true; return nil }

func TestStandardHttpOtelTraceMiddlewareCaptureFailures(t *testing.T) {
	for _, mode := range []string{"non-replayable", "copy-failure", "read-failure"} {
		t.Run(mode, func(t *testing.T) {
			provider, recorder := newTraceRecorder(t)
			m, err := middleware.NewStandardHttpOtelTraceMiddleware(
				middleware.WithOtelTracerProvider(provider),
				middleware.WithOtelBodyCapture(middleware.OtelBodyCapture{Request: true, MaxBytes: 16}),
			)
			if err != nil {
				t.Fatal(err)
			}
			req, _ := http.NewRequest(http.MethodPost, "http://example.invalid", strings.NewReader("unchanged"))
			body := &traceFailingBody{}
			switch mode {
			case "non-replayable":
				req.GetBody = nil
			case "copy-failure":
				req.GetBody = func() (io.ReadCloser, error) { return body, errors.New("sensitive copy failure") }
			case "read-failure":
				req.GetBody = func() (io.ReadCloser, error) { return body, nil }
			}
			if err := m.BeforeRequest(req); err != nil {
				t.Fatal(err)
			}
			m.AfterDecode(req, nil, nil)
			attrs := traceAttributes(recorder.Ended()[0])
			if attrs["clientcore.http.request.body.capture_error"].AsString() == "" {
				t.Fatal("capture failure not marked")
			}
			if mode != "non-replayable" && !body.closed {
				t.Fatal("body copy not closed")
			}
			data, err := io.ReadAll(req.Body)
			_ = req.Body.Close()
			if err != nil || string(data) != "unchanged" {
				t.Fatal("capture changed original stream")
			}
			for _, value := range attrs {
				if strings.Contains(value.Emit(), "sensitive") {
					t.Fatal("raw capture error leaked")
				}
			}
		})
	}
}

func TestStandardHttpOtelTraceMiddlewareCaptureSwitches(t *testing.T) {
	for _, capture := range []middleware.OtelBodyCapture{
		{}, {Request: true}, {Response: true},
	} {
		provider, recorder := newTraceRecorder(t)
		m, err := middleware.NewStandardHttpOtelTraceMiddleware(middleware.WithOtelTracerProvider(provider), middleware.WithOtelBodyCapture(capture))
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest(http.MethodPost, "http://example.invalid", strings.NewReader("request"))
		rsp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("response"))}
		if _, err := clientcore.GetHttpRspBody(rsp, 0); err != nil {
			t.Fatal(err)
		}
		if err := m.BeforeRequest(req); err != nil {
			t.Fatal(err)
		}
		m.AfterDecode(req, rsp, nil)
		attrs := traceAttributes(recorder.Ended()[0])
		_, request := attrs["clientcore.http.request.body.content"]
		_, response := attrs["clientcore.http.response.body.content"]
		if request != capture.Request || response != capture.Response {
			t.Fatal("capture switches not independent")
		}
		_ = req.Body.Close()
	}
}

func TestStandardHttpOtelTraceMiddlewareOTLPExport(t *testing.T) {
	var received collector.ExportTraceServiceRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/traces" {
			t.Error("unexpected OTLP path")
		}
		body, _ := io.ReadAll(req.Body)
		if err := proto.Unmarshal(body, &received); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	defer server.Close()
	exporter, err := otlptracehttp.New(context.Background(), otlptracehttp.WithEndpointURL(server.URL), otlptracehttp.WithURLPath("/v1/traces"))
	if err != nil {
		t.Fatal(err)
	}
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	defer provider.Shutdown(context.Background())
	m, err := middleware.NewStandardHttpOtelTraceMiddleware(middleware.WithOtelTracerProvider(provider))
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://example.invalid", nil)
	if err := m.BeforeRequest(req); err != nil {
		t.Fatal(err)
	}
	traceID := trace.SpanContextFromContext(req.Context()).TraceID()
	m.AfterDecode(req, &http.Response{StatusCode: 204}, nil)
	if len(received.ResourceSpans) != 1 || len(received.ResourceSpans[0].ScopeSpans) != 1 || len(received.ResourceSpans[0].ScopeSpans[0].Spans) != 1 {
		t.Fatal("client span not exported over OTLP")
	}
	span := received.ResourceSpans[0].ScopeSpans[0].Spans[0]
	if !reflect.DeepEqual(span.TraceId, traceID[:]) {
		t.Fatal("exported trace ID mismatch")
	}
}

func TestStandardHttpOtelTraceMiddlewareRestoresParent(t *testing.T) {
	for _, sameInstance := range []bool{false, true} {
		for _, parentKind := range []string{"none", "local", "remote"} {
			t.Run(fmt.Sprintf("sameInstance=%t/parent=%s", sameInstance, parentKind), func(t *testing.T) {
				provider, recorder := newTraceRecorder(t)
				ctx := context.Background()
				var parent trace.Span
				if parentKind == "local" {
					ctx, parent = provider.Tracer("test").Start(ctx, "parent")
					defer parent.End()
				} else if parentKind == "remote" {
					ctx = (propagation.TraceContext{}).Extract(ctx, propagation.MapCarrier{
						"traceparent": "00-12345678901234567890123456789012-1234567890123456-01",
						"tracestate":  "vendor=value",
					})
				}
				originalParent := trace.SpanFromContext(ctx)
				outer, err := middleware.NewStandardHttpOtelTraceMiddleware(middleware.WithOtelTracerProvider(provider))
				if err != nil {
					t.Fatal(err)
				}
				inner := outer
				if !sameInstance {
					inner, err = middleware.NewStandardHttpOtelTraceMiddleware(middleware.WithOtelTracerProvider(provider))
					if err != nil {
						t.Fatal(err)
					}
				}
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.invalid", nil)
				if err != nil {
					t.Fatal(err)
				}
				if err := outer.BeforeRequest(req); err != nil {
					t.Fatal(err)
				}
				outerSpan := trace.SpanFromContext(req.Context())
				if err := inner.BeforeRequest(req); err != nil {
					t.Fatal(err)
				}
				innerSpan := trace.SpanFromContext(req.Context())
				type contextKey struct{}
				derived, cancel := context.WithDeadline(context.WithValue(req.Context(), contextKey{}, "retained"), time.Now().Add(time.Minute))
				defer cancel()
				*req = *req.WithContext(derived)
				deadline, _ := derived.Deadline()
				cancel()
				wantErr := errors.New("operation failed")
				if got := inner.AfterDecode(req, nil, wantErr); got != wantErr {
					t.Fatal("inner replaced operation error")
				}
				if trace.SpanFromContext(req.Context()) != outerSpan || !outerSpan.IsRecording() || innerSpan.IsRecording() {
					t.Fatal("inner cleanup did not restore the active outer span")
				}
				trace.SpanFromContext(req.Context()).AddEvent("outer cleanup event")
				if got := outer.AfterDecode(req, nil, wantErr); got != wantErr {
					t.Fatal("outer replaced operation error")
				}
				restored := trace.SpanFromContext(req.Context())
				if !restored.SpanContext().Equal(originalParent.SpanContext()) || outerSpan.IsRecording() {
					t.Fatal("outer cleanup did not restore original parent")
				}
				if parentKind == "local" && restored != parent {
					t.Fatal("local parent span instance was not restored")
				}
				if req.Context().Value(contextKey{}) != "retained" || !errors.Is(req.Context().Err(), context.Canceled) {
					t.Fatal("cleanup lost derived values or cancellation")
				}
				if got, ok := req.Context().Deadline(); !ok || !got.Equal(deadline) {
					t.Fatal("cleanup lost derived deadline")
				}
				spans := recorder.Ended()
				if len(spans) != 2 || spans[0].Parent().SpanID() != outerSpan.SpanContext().SpanID() || spans[1].Parent().SpanID() != originalParent.SpanContext().SpanID() {
					t.Fatal("nested spans ended incorrectly or parent relationship changed")
				}
				found := false
				for _, event := range spans[1].Events() {
					found = found || event.Name == "outer cleanup event"
				}
				if !found {
					t.Fatal("outer span could not record after inner ended")
				}
				outer.AfterDecode(req, nil, nil)
				if len(recorder.Ended()) != 2 {
					t.Fatal("cleanup ended a span more than once")
				}
			})
		}
	}
}

func TestStandardHttpOtelTraceMiddlewarePreviewLimits(t *testing.T) {
	for _, tt := range []struct {
		name       string
		configured int64
		length     int
		cached     bool
	}{
		{"default exact", 0, 32 << 10, false},
		{"default overflow", 0, 1 << 20, false},
		{"custom below", 4, 3, false},
		{"custom exact", 4, 4, false},
		{"custom overflow", 4, 1 << 20, false},
		{"cached exact", 4, 4, true},
		{"cached overflow", 4, 32, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			provider, recorder := newTraceRecorder(t)
			m, err := middleware.NewStandardHttpOtelTraceMiddleware(
				middleware.WithOtelTracerProvider(provider),
				middleware.WithOtelBodyCapture(middleware.OtelBodyCapture{Request: true, Response: true, MaxBytes: tt.configured}),
			)
			if err != nil {
				t.Fatal(err)
			}
			limit := tt.configured
			if limit == 0 {
				limit = clientcore.DefaultOtelBodyCaptureSize
			}
			payload := strings.Repeat("x", tt.length)
			req, err := http.NewRequest(http.MethodPost, "http://example.invalid", strings.NewReader(payload))
			if err != nil {
				t.Fatal(err)
			}
			source := &previewResponseBody{Reader: strings.NewReader(payload)}
			rsp := &http.Response{StatusCode: 200, Body: source}
			if tt.cached {
				if _, err := clientcore.GetHttpRspBody(rsp, int64(tt.length+1)); err != nil {
					t.Fatal(err)
				}
			}
			readsBefore := source.read
			if err := m.BeforeRequest(req); err != nil {
				t.Fatal(err)
			}
			if err := m.AfterDecode(req, rsp, nil); err != nil {
				t.Fatalf("capture changed operation result: %v", err)
			}
			span := recorder.Ended()[0]
			attrs := traceAttributes(span)
			for _, direction := range []string{"request", "response"} {
				prefix := "clientcore.http." + direction + ".body."
				if len(attrs[prefix+"content"].AsString()) != min(tt.length, int(limit)) || attrs[prefix+"truncated"].AsBool() != (int64(tt.length) > limit) {
					t.Fatalf("incorrect %s preview length or truncation", direction)
				}
				if _, ok := attrs[prefix+"capture_error"]; ok {
					t.Fatalf("%s preview overflow incorrectly classified as capture failure", direction)
				}
			}
			if span.Status().Code != codes.Unset || source.closed != 1 || (!tt.cached && int64(source.read) > limit+1) || (tt.cached && source.read != readsBefore) {
				t.Fatalf("status=%v read=%d closed=%d", span.Status(), source.read, source.closed)
			}
			data, err := io.ReadAll(req.Body)
			_ = req.Body.Close()
			if err != nil || string(data) != payload {
				t.Fatal("request preview affected outgoing body")
			}
		})
	}
}

func TestStandardHttpOtelTraceMiddlewareReplacedResponsePreview(t *testing.T) {
	for _, coreLimit := range []bool{false, true} {
		provider, recorder := newTraceRecorder(t)
		m, err := middleware.NewStandardHttpOtelTraceMiddleware(
			middleware.WithOtelTracerProvider(provider),
			middleware.WithOtelBodyCapture(middleware.OtelBodyCapture{Response: true, MaxBytes: 4}),
		)
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "original response")
		}))
		source := &previewResponseBody{Reader: strings.NewReader(strings.Repeat("x", 1<<20))}
		options := []clientcore.ClientCoreOption{
			clientcore.WithHttpMiddlewares("replace", traceObserver{after: func(_ *http.Request, rsp *http.Response, err error) error {
				rsp.Body = source
				return err
			}}),
			clientcore.WithHttpMiddlewares("trace", m),
		}
		if coreLimit {
			options = append(options, clientcore.WithMaxResponseBodySize(2))
		}
		client, err := clientcore.NewClientCore(options...)
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		err = client.HttpGet(context.Background(), server.URL, nil, nil)
		server.Close()
		if !coreLimit && err != nil || coreLimit && !errors.Is(err, clientcore.ErrHttpResponseBodyTooLarge) {
			t.Fatalf("coreLimit=%v error=%v", coreLimit, err)
		}
		span := recorder.Ended()[0]
		attrs := traceAttributes(span)
		if attrs["clientcore.http.response.body.content"].AsString() != "xxxx" || !attrs["clientcore.http.response.body.truncated"].AsBool() || source.read != 5 || source.closed != 1 {
			t.Fatalf("replacement read=%d closed=%d or incorrect preview", source.read, source.closed)
		}
		if (span.Status().Code == codes.Error) != coreLimit {
			t.Fatal("preview overflow altered operation status")
		}
	}
}

func TestStandardHttpOtelTraceMiddlewareCachedPreviewReadFailure(t *testing.T) {
	provider, recorder := newTraceRecorder(t)
	m, err := middleware.NewStandardHttpOtelTraceMiddleware(
		middleware.WithOtelTracerProvider(provider),
		middleware.WithOtelBodyCapture(middleware.OtelBodyCapture{Response: true, MaxBytes: 2}),
	)
	if err != nil {
		t.Fatal(err)
	}
	rsp := &http.Response{StatusCode: 200, Body: &traceFailingBody{}}
	_, readErr := clientcore.GetHttpRspBody(rsp, 16)
	req, _ := http.NewRequest(http.MethodGet, "http://example.invalid", nil)
	if err := m.BeforeRequest(req); err != nil {
		t.Fatal(err)
	}
	if err := m.AfterDecode(req, rsp, readErr); err != readErr {
		t.Fatal("capture changed original read error")
	}
	attrs := traceAttributes(recorder.Ended()[0])
	if attrs["clientcore.http.response.body.content"].AsString() != "pa" || !attrs["clientcore.http.response.body.truncated"].AsBool() || attrs["clientcore.http.response.body.capture_error"].AsString() != "body_read_failed" {
		t.Fatal("preview overflow masked cached read failure")
	}
}

func TestStandardHttpOtelTraceMiddlewarePartialBodyRead(t *testing.T) {
	for _, mode := range []string{"request", "response", "cached response"} {
		for _, readErr := range []error{io.ErrUnexpectedEOF, context.Canceled, errors.New("sensitive read failure")} {
			t.Run(mode+"/"+readErr.Error(), func(t *testing.T) {
				provider, recorder := newTraceRecorder(t)
				m, err := middleware.NewStandardHttpOtelTraceMiddleware(
					middleware.WithOtelTracerProvider(provider),
					middleware.WithOtelBodyCapture(middleware.OtelBodyCapture{
						Request: mode == "request", Response: mode != "request", MaxBytes: 16,
					}),
				)
				if err != nil {
					t.Fatal(err)
				}
				newBody := func() io.ReadCloser {
					return io.NopCloser(io.MultiReader(strings.NewReader("part"), iotest.ErrReader(readErr)))
				}
				req, err := http.NewRequest(http.MethodPost, "http://example.invalid", strings.NewReader("original"))
				if err != nil {
					t.Fatal(err)
				}
				var rsp *http.Response
				var operationErr error
				direction := "request"
				if mode == "request" {
					req.GetBody = func() (io.ReadCloser, error) { return newBody(), nil }
				} else {
					direction = "response"
					rsp = &http.Response{StatusCode: 200, Body: newBody()}
					if mode == "cached response" {
						_, operationErr = clientcore.GetHttpRspBody(rsp, 16)
						if !errors.Is(operationErr, readErr) {
							t.Fatalf("cached error=%v", operationErr)
						}
					}
				}
				if err := m.BeforeRequest(req); err != nil {
					t.Fatal(err)
				}
				if err := m.AfterDecode(req, rsp, operationErr); err != operationErr {
					t.Fatalf("capture changed operation result: %v", err)
				}
				attrs := traceAttributes(recorder.Ended()[0])
				prefix := "clientcore.http." + direction + ".body."
				if attrs[prefix+"content"].AsString() != "part" || !attrs[prefix+"truncated"].AsBool() || attrs[prefix+"capture_error"].AsString() != "body_read_failed" {
					t.Fatal("partial content must be marked truncated with a read failure")
				}
				body, err := io.ReadAll(req.Body)
				_ = req.Body.Close()
				if err != nil || string(body) != "original" {
					t.Fatal("capture modified the outgoing body")
				}
			})
		}
	}
}

func TestStandardHttpOtelTraceMiddlewareHTTP2TLS(t *testing.T) {
	for _, phase := range []string{"success", "body limit", "timeout", "cancel"} {
		t.Run(phase, func(t *testing.T) {
			provider, recorder := newTraceRecorder(t)
			headersSent := make(chan struct{})
			handlerDone := make(chan struct{})
			var downstream trace.SpanContext
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				defer close(handlerDone)
				if req.ProtoMajor != 2 || req.TLS == nil || req.TLS.NegotiatedProtocol != "h2" {
					t.Error("request did not negotiate HTTP/2 over TLS")
				}
				if req.Host != "virtual.example" || req.TLS.ServerName != "example.com" {
					t.Errorf("authority=%q SNI=%q", req.Host, req.TLS.ServerName)
				}
				body, err := io.ReadAll(req.Body)
				if err != nil || string(body) != `{"message":"hello"}` || req.Header.Get("Authorization") != "Bearer token" {
					t.Error("incorrect HTTP/2 payload or credentials")
				}
				downstream = trace.SpanContextFromContext((propagation.TraceContext{}).Extract(req.Context(), propagation.HeaderCarrier(req.Header)))
				w.Header().Set("Content-Type", "application/json")
				if phase == "timeout" || phase == "cancel" {
					w.WriteHeader(http.StatusOK)
					w.(http.Flusher).Flush()
					close(headersSent)
					select {
					case <-req.Context().Done():
					case <-time.After(5 * time.Second):
						t.Error("server did not observe HTTP/2 stream cancellation")
					}
					return
				}
				_, _ = io.WriteString(w, `{"ok":true,"message":"response"}`)
			}))
			server.EnableHTTP2 = true
			server.StartTLS()
			defer server.Close()

			// Trust only this test certificate; preserve normal hostname verification.
			roots := x509.NewCertPool()
			roots.AddCert(server.Certificate())
			transport := &http.Transport{
				TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
				ForceAttemptHTTP2: true,
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
				},
			}
			originalTransport := http.DefaultTransport
			http.DefaultTransport = transport
			defer func() {
				http.DefaultTransport = originalTransport
				transport.CloseIdleConnections()
			}()
			_, port, err := net.SplitHostPort(server.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			endpoint := "https://" + net.JoinHostPort("example.com", port)
			tracing, err := middleware.NewStandardHttpOtelTraceMiddleware(
				middleware.WithOtelTracerProvider(provider),
				middleware.WithOtelBodyCapture(middleware.OtelBodyCapture{Request: true, Response: true}),
			)
			if err != nil {
				t.Fatal(err)
			}
			auth, err := middleware.NewStandardHttpAuthMiddleware(&middleware.BearerAuthenticator{Token: "token"})
			if err != nil {
				t.Fatal(err)
			}
			var current trace.SpanContext
			var afterCalled bool
			client, err := clientcore.NewClientCore(
				clientcore.WithHeader(map[string]string{"Host": "virtual.example"}),
				clientcore.WithHttpMiddlewares("auth", auth),
				clientcore.WithHttpMiddlewares("status", newStatusMiddleware(t)),
				clientcore.WithHttpMiddlewares("observer", traceObserver{
					before: func(req *http.Request) error { current = trace.SpanContextFromContext(req.Context()); return nil },
					after: func(_ *http.Request, rsp *http.Response, err error) error {
						afterCalled = true
						if rsp == nil && phase != "cancel" || rsp != nil && rsp.ProtoMajor != 2 {
							t.Error("missing HTTP/2 response during cleanup")
						}
						return err
					},
				}),
				clientcore.WithHttpMiddlewares("trace", tracing),
			)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			ctx, parent := provider.Tracer("test").Start(ctx, "parent")
			defer parent.End()
			var options []config.ClientConfigOption
			if phase == "body limit" {
				options = append(options, config.WithMaxResponseBodySize(8))
			} else if phase == "timeout" {
				options = append(options, config.WithTimeout(200*time.Millisecond))
			}
			var cancelDone chan struct{}
			if phase == "cancel" {
				cancelDone = make(chan struct{})
				go func() {
					defer close(cancelDone)
					select {
					case <-headersSent:
						cancel()
					case <-ctx.Done():
					}
				}()
			}
			var result struct{ OK bool }
			err = client.HttpPost(ctx, endpoint, map[string]string{"message": "hello"}, &result, options...)
			if cancelDone != nil {
				<-cancelDone
			}
			select {
			case <-handlerDone:
			case <-time.After(6 * time.Second):
				t.Fatal("HTTP/2 handler did not finish")
			}
			switch phase {
			case "success":
				if err != nil || !result.OK {
					t.Fatalf("result=%+v error=%v", result, err)
				}
			case "body limit":
				if !errors.Is(err, clientcore.ErrHttpResponseBodyTooLarge) || !errors.Is(err, clientcore.ErrHttpReadResponseError) {
					t.Fatalf("limit error=%v", err)
				}
			case "timeout":
				if !errors.Is(err, clientcore.ErrHttpTimeout) || !errors.Is(err, clientcore.ErrHttpReadResponseError) {
					t.Fatalf("timeout error=%v", err)
				}
			case "cancel":
				if !errors.Is(err, context.Canceled) || errors.Is(err, clientcore.ErrHttpTimeout) {
					t.Fatalf("cancellation error=%v", err)
				}
			}
			if !afterCalled || !current.IsValid() || current.TraceID() != parent.SpanContext().TraceID() || downstream.SpanID() != current.SpanID() || downstream.TraceID() != current.TraceID() {
				t.Fatal("HTTP/2 trace propagation or cleanup failed")
			}
			spans := recorder.Ended()
			if len(spans) != 1 || (spans[0].Status().Code == codes.Error) != (phase != "success") {
				t.Fatal("HTTP/2 client span not ended with correct status")
			}
		})
	}
}

// A custom wire format that delegates trace encoding/validation to TraceContext.
type testTracePropagator struct{}

func (testTracePropagator) Fields() []string { return []string{"X-Test-Trace"} }
func (testTracePropagator) Inject(ctx context.Context, carrier propagation.TextMapCarrier) {
	values := propagation.MapCarrier{}
	(propagation.TraceContext{}).Inject(ctx, values)
	carrier.Set("X-Test-Trace", values.Get("traceparent"))
}
func (testTracePropagator) Extract(ctx context.Context, carrier propagation.TextMapCarrier) context.Context {
	return (propagation.TraceContext{}).Extract(ctx, propagation.MapCarrier{"traceparent": carrier.Get("X-Test-Trace")})
}

func TestStandardHttpOtelTraceMiddlewareCustomPropagation(t *testing.T) {
	for _, mode := range []string{"default", "baggage", "custom"} {
		t.Run(mode, func(t *testing.T) {
			provider, recorder := newTraceRecorder(t)
			member, err := baggage.NewMember("tenant", "demo-tenant")
			if err != nil {
				t.Fatal(err)
			}
			bag, err := baggage.New(member)
			if err != nil {
				t.Fatal(err)
			}
			ctx, parent := provider.Tracer("test").Start(baggage.ContextWithBaggage(context.Background(), bag), "parent")
			defer parent.End()
			var propagator propagation.TextMapPropagator = propagation.TraceContext{}
			var customOptions []middleware.StandardHttpOtelTraceOption
			if mode == "baggage" {
				propagator = propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{})
				customOptions = append(customOptions, middleware.WithOtelPropagator(propagator))
			} else if mode == "custom" {
				propagator = testTracePropagator{}
				customOptions = append(customOptions, middleware.WithOtelPropagator(propagator))
			}
			type receivedContext struct {
				TraceID        string
				SpanID         string
				Tenant         string
				StandardHeader string
				CustomHeader   string
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				extracted := propagator.Extract(req.Context(), propagation.HeaderCarrier(req.Header))
				sc := trace.SpanContextFromContext(extracted)
				_ = json.NewEncoder(w).Encode(receivedContext{
					TraceID: sc.TraceID().String(), SpanID: sc.SpanID().String(), Tenant: baggage.FromContext(extracted).Member("tenant").Value(),
					StandardHeader: req.Header.Get("traceparent"), CustomHeader: req.Header.Get("X-Test-Trace"),
				})
			}))
			defer server.Close()
			options := append([]middleware.StandardHttpOtelTraceOption{middleware.WithOtelTracerProvider(provider)}, customOptions...)
			tracing, err := middleware.NewStandardHttpOtelTraceMiddleware(options...)
			if err != nil {
				t.Fatal(err)
			}
			headers := map[string]string{}
			if mode == "baggage" {
				headers = map[string]string{"traceparent": "stale", "tracestate": "stale=value", "baggage": "tenant=stale"}
			}
			if mode == "custom" {
				headers["X-Test-Trace"] = "stale"
			}
			client, err := clientcore.NewClientCore(clientcore.WithHeader(headers), clientcore.WithHttpMiddlewares("trace", tracing))
			if err != nil {
				t.Fatal(err)
			}
			var result receivedContext
			if err := client.HttpGet(ctx, server.URL, nil, &result); err != nil {
				t.Fatal(err)
			}
			spans := recorder.Ended()
			if len(spans) != 1 || result.TraceID != parent.SpanContext().TraceID().String() || result.SpanID != spans[0].SpanContext().SpanID().String() {
				t.Fatal("configured propagator did not carry client span context")
			}
			wantTenant := ""
			if mode == "baggage" {
				wantTenant = "demo-tenant"
			}
			if result.Tenant != wantTenant {
				t.Fatalf("tenant=%q, want=%q", result.Tenant, wantTenant)
			}
			if mode == "custom" && (result.CustomHeader == "" || result.StandardHeader != "") {
				t.Fatal("custom propagator was not used exclusively")
			}
		})
	}
}

func TestStandardHttpOtelTraceMiddlewareRedirectReplay(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
			for _, crossHost := range []bool{false, true} {
				t.Run(fmt.Sprintf("status=%d/method=%s/crossHost=%t", status, method, crossHost), func(t *testing.T) {
					provider, recorder := newTraceRecorder(t)
					const payload = `{"message":"replayed"}`
					var requests atomic.Int32
					var requestMu sync.Mutex
					var initialTrace string
					var sourceHost string
					check := func(req *http.Request, final bool) {
						requestMu.Lock()
						defer requestMu.Unlock()
						requests.Add(1)
						body, err := io.ReadAll(req.Body)
						if err != nil || string(body) != payload || req.Method != method || req.ContentLength != int64(len(payload)) || req.Header.Get("Content-Type") != "application/json" {
							t.Error("redirect changed method, payload, length or Content-Type")
						}
						if req.Header.Get("X-API-Key") != "custom-key" {
							t.Error("custom credential did not follow default forwarding behavior")
						}
						wantAuth := "Bearer token"
						if final && crossHost {
							wantAuth = ""
						}
						if req.Header.Get("Authorization") != wantAuth {
							t.Error("unexpected default Authorization forwarding")
						}
						if !final {
							initialTrace = req.Header.Get("traceparent")
							if req.Host != "virtual.example" {
								t.Error("initial Host override missing")
							}
						} else {
							if initialTrace == "" || req.Header.Get("traceparent") != initialTrace {
								t.Error("redirect trace context changed")
							}
							if !crossHost && req.Host != "virtual.example" {
								t.Error("relative redirect lost Host override")
							}
							if crossHost && (req.Host == "virtual.example" || req.Host == sourceHost) {
								t.Error("cross-host redirect retained old Host")
							}
						}
					}
					var destination string
					if crossHost {
						target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
							check(req, true)
							_, _ = io.WriteString(w, `{"ok":true}`)
						}))
						defer target.Close()
						destination = strings.Replace(target.URL, "127.0.0.1", "localhost", 1) + "/final"
					}
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
						if req.URL.Path == "/final" {
							check(req, true)
							_, _ = io.WriteString(w, `{"ok":true}`)
							return
						}
						check(req, false)
						location := destination
						if !crossHost {
							location = "/final"
						}
						w.Header().Set("Location", location)
						w.WriteHeader(status)
					}))
					defer server.Close()
					sourceHost = strings.TrimPrefix(server.URL, "http://")
					tracing, err := middleware.NewStandardHttpOtelTraceMiddleware(middleware.WithOtelTracerProvider(provider))
					if err != nil {
						t.Fatal(err)
					}
					var authCalls atomic.Int32
					auth, err := middleware.NewStandardHttpAuthMiddleware(middleware.AuthenticatorFunc(func(req *http.Request) error {
						authCalls.Add(1)
						req.Header.Set("Authorization", "Bearer token")
						return nil
					}))
					if err != nil {
						t.Fatal(err)
					}
					client, err := clientcore.NewClientCore(
						clientcore.WithHeader(map[string]string{"Host": "virtual.example", "X-API-Key": "custom-key"}),
						clientcore.WithHttpMiddlewares("auth", auth),
						clientcore.WithHttpMiddlewares("status", newStatusMiddleware(t)),
						clientcore.WithHttpMiddlewares("trace", tracing),
					)
					if err != nil {
						t.Fatal(err)
					}
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					var result struct{ OK bool }
					if err := client.HttpSend(ctx, method, server.URL, nil, json.RawMessage(payload), &result); err != nil || !result.OK {
						t.Fatalf("result=%+v error=%v", result, err)
					}
					spans := recorder.Ended()
					if requests.Load() != 2 || authCalls.Load() != 1 || len(spans) != 1 || spans[0].Status().Code != codes.Unset {
						t.Fatalf("requests=%d authCalls=%d spans=%d", requests.Load(), authCalls.Load(), len(spans))
					}
					requestMu.Lock()
					propagatedTrace := initialTrace
					requestMu.Unlock()
					sc := trace.SpanContextFromContext((propagation.TraceContext{}).Extract(ctx, propagation.MapCarrier{"traceparent": propagatedTrace}))
					if !sc.IsValid() || sc.SpanID() != spans[0].SpanContext().SpanID() {
						t.Fatal("replayed header does not identify client span")
					}
				})
			}
		}
	}
}
