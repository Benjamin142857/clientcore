package middleware

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Benjamin142857/clientcore"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	"go.opentelemetry.io/otel/trace"
)

// OtelBodyCapture configures opt-in debug attributes. Zero MaxBytes means 32 KiB
// per body; negative values are invalid. Redact receives an independent, bounded
// prefix, which may be incomplete JSON. An error omits the content. Its output
// is also bounded. Redact must support concurrent use and must not panic.
// Captured content is marked truncated on read failure as well as size overflow.
// Capture can expose credentials and business data; no automatic redaction occurs.
type OtelBodyCapture struct {
	Request  bool
	Response bool
	MaxBytes int64
	Redact   func(context.Context, []byte) ([]byte, error)
}

// StandardHttpOtelTraceMiddleware creates one client span per SDK operation.
// Register it last so it starts first and ends after other middleware. Configure
// exporters, sampling and shutdown on the application's TracerProvider.
type StandardHttpOtelTraceMiddleware struct {
	tracerName string
	provider   trace.TracerProvider
	propagator propagation.TextMapPropagator
	body       OtelBodyCapture
}

type StandardHttpOtelTraceOption func(*StandardHttpOtelTraceMiddleware)

// WithOtelTracerName sets the instrumentation scope name, not service.name or
// individual span names. An empty name uses the middleware package path.
func WithOtelTracerName(name string) StandardHttpOtelTraceOption {
	return func(m *StandardHttpOtelTraceMiddleware) { m.tracerName = name }
}

func WithOtelTracerProvider(provider trace.TracerProvider) StandardHttpOtelTraceOption {
	return func(m *StandardHttpOtelTraceMiddleware) { m.provider = provider }
}

// WithOtelPropagator overrides W3C TraceContext. Include propagation.Baggage
// explicitly if required; baggage is not sent by default.
func WithOtelPropagator(propagator propagation.TextMapPropagator) StandardHttpOtelTraceOption {
	return func(m *StandardHttpOtelTraceMiddleware) { m.propagator = propagator }
}

func WithOtelBodyCapture(capture OtelBodyCapture) StandardHttpOtelTraceOption {
	return func(m *StandardHttpOtelTraceMiddleware) { m.body = capture }
}

func NewStandardHttpOtelTraceMiddleware(options ...StandardHttpOtelTraceOption) (*StandardHttpOtelTraceMiddleware, error) {
	m := &StandardHttpOtelTraceMiddleware{
		provider: otel.GetTracerProvider(), propagator: propagation.TraceContext{},
	}
	for _, option := range options {
		if option == nil {
			return nil, fmt.Errorf("[%w]: nil OTel option", clientcore.ErrInvalidConfig)
		}
		option(m)
	}
	if m.tracerName == "" {
		m.tracerName = "github.com/Benjamin142857/clientcore/middleware"
	}
	for _, component := range []any{m.provider, m.propagator} {
		if clientcore.IsNil(component) {
			return nil, fmt.Errorf("[%w]: nil OTel provider or propagator", clientcore.ErrInvalidConfig)
		}
	}
	if m.body.MaxBytes < 0 || m.body.MaxBytes == 1<<63-1 {
		return nil, fmt.Errorf("[%w]: invalid OTel body capture limit", clientcore.ErrInvalidConfig)
	}
	if m.body.MaxBytes == 0 {
		m.body.MaxBytes = clientcore.DefaultOtelBodyCaptureSize
	}
	return m, nil
}

var _ clientcore.HttpMiddleware = (*StandardHttpOtelTraceMiddleware)(nil)

type otelRequestKey struct {
	middleware *StandardHttpOtelTraceMiddleware
}
type otelRequestState struct {
	span     trace.Span
	parent   trace.Span
	previous *otelRequestState
}

func (m *StandardHttpOtelTraceMiddleware) BeforeRequest(req *http.Request) error {
	if m == nil || m.provider == nil || m.propagator == nil || m.body.MaxBytes <= 0 {
		return fmt.Errorf("[%w]: use NewStandardHttpOtelTraceMiddleware to initialize the middleware", clientcore.ErrInvalidConfig)
	}
	if req == nil || req.URL == nil {
		return fmt.Errorf("[%w]: trace requires a request URL", clientcore.ErrInvalidConfig)
	}
	method := req.Method
	switch method {
	case "GET", "HEAD", "POST", "PUT", "DELETE", "CONNECT", "OPTIONS", "TRACE", "PATCH":
	default:
		method = "_OTHER"
	}
	parent := trace.SpanFromContext(req.Context())
	ctx, span := m.provider.Tracer(m.tracerName, trace.WithSchemaURL(semconv.SchemaURL)).Start(
		req.Context(), "HTTP "+method, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(semconv.HTTPRequestMethodKey.String(method),
			semconv.ServerAddress(req.URL.Hostname()), semconv.URLScheme(req.URL.Scheme)),
	)
	if port, err := strconv.Atoi(req.URL.Port()); err == nil {
		span.SetAttributes(semconv.ServerPort(port))
	}
	key := otelRequestKey{m}
	previous, _ := ctx.Value(key).(*otelRequestState)
	ctx = context.WithValue(ctx, key, &otelRequestState{span: span, parent: parent, previous: previous})
	*req = *req.WithContext(ctx)
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	// Injection must not retain trace headers from an unrelated configured trace.
	for _, field := range m.propagator.Fields() {
		req.Header.Del(field)
	}
	m.propagator.Inject(ctx, propagation.HeaderCarrier(req.Header))
	if m.body.Request && span.IsRecording() {
		if req.Body == nil || req.Body == http.NoBody {
			m.captureBody(ctx, span, "request", nil, false, nil)
		} else if req.GetBody == nil {
			span.SetAttributes(attribute.String("clientcore.http.request.body.capture_error", "body_not_replayable"))
		} else {
			body, err := req.GetBody()
			if err != nil || body == nil {
				if body != nil {
					_ = body.Close()
				}
				span.SetAttributes(attribute.String("clientcore.http.request.body.capture_error", "body_copy_failed"))
			} else {
				data, readErr := io.ReadAll(io.LimitReader(body, m.body.MaxBytes+1))
				_ = body.Close()
				m.captureBody(ctx, span, "request", data, false, readErr)
			}
		}
	}
	return nil
}

func (m *StandardHttpOtelTraceMiddleware) AfterDecode(req *http.Request, rsp *http.Response, err error) error {
	if m == nil || req == nil {
		return err
	}
	key := otelRequestKey{m}
	state, _ := req.Context().Value(key).(*otelRequestState)
	if state == nil {
		return err
	}
	defer func() {
		defer state.span.End()
		// Restore only tracing state, retaining later context values and cancellation.
		ctx := trace.ContextWithSpan(req.Context(), state.parent)
		*req = *req.WithContext(context.WithValue(ctx, key, state.previous))
	}()
	if rsp != nil {
		state.span.SetAttributes(semconv.HTTPResponseStatusCode(rsp.StatusCode))
	}
	errorType := ""
	if err != nil {
		errorType = otelErrorType(err)
		// Raw error messages can contain URLs, query credentials and response data.
		state.span.RecordError(errors.New(errorType))
	} else if rsp != nil && rsp.StatusCode >= 400 {
		errorType = strconv.Itoa(rsp.StatusCode)
	}
	if errorType != "" {
		state.span.SetAttributes(semconv.ErrorTypeKey.String(errorType))
		state.span.SetStatus(codes.Error, "")
	}
	if m.body.Response && state.span.IsRecording() && rsp != nil && !errors.Is(err, clientcore.ErrHttpDoRequestError) {
		// Bound fresh reads too, in case an earlier hook replaced the cached Body.
		data, readErr := clientcore.GetHttpRspBody(rsp, m.body.MaxBytes)
		m.captureBody(req.Context(), state.span, "response", data,
			errors.Is(readErr, clientcore.ErrHttpResponseBodyTooLarge), readErr)
	}
	return err
}

func (m *StandardHttpOtelTraceMiddleware) captureBody(ctx context.Context, span trace.Span, direction string, data []byte, truncated bool, readErr error) {
	prefix := "clientcore.http." + direction + ".body."
	if readErr != nil {
		truncated = true
	}
	if int64(len(data)) > m.body.MaxBytes {
		data = data[:m.body.MaxBytes]
		truncated = true
	}
	if bodyPreviewReadError(readErr) != nil {
		span.SetAttributes(attribute.String(prefix+"capture_error", "body_read_failed"))
	}
	if m.body.Redact != nil {
		var err error
		data, err = m.body.Redact(ctx, data)
		if err != nil {
			span.SetAttributes(attribute.String(prefix+"capture_error", "redaction_failed"))
			return
		}
	}
	if int64(len(data)) > m.body.MaxBytes {
		data = data[:m.body.MaxBytes]
		truncated = true
	}
	span.SetAttributes(attribute.String(prefix+"content", strings.ToValidUTF8(string(data), "")),
		attribute.Bool(prefix+"truncated", truncated))
}

func otelErrorType(err error) string {
	for _, category := range []struct {
		err  error
		name string
	}{
		{context.Canceled, "context.Canceled"},
		{clientcore.ErrHttpTimeout, "timeout"},
		{context.DeadlineExceeded, "timeout"},
		{clientcore.ErrHttpResponseBodyTooLarge, "response_body_too_large"},
		{clientcore.ErrInvalidConfig, "invalid_config"},
		{clientcore.ErrHttpReadResponseError, "response_read_error"},
		{clientcore.ErrHttpDecodeResponseError, "response_decode_error"},
		{clientcore.ErrHttpDoRequestError, "request_error"},
		{ErrHttpStatus, "http_status_error"},
	} {
		if errors.Is(err, category.err) {
			return category.name
		}
	}
	return "middleware_error"
}
