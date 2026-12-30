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
	"time"

	"github.com/Benjamin142857/clientcore"
	"github.com/Benjamin142857/clientcore/middleware"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func main() {
	exporter := flag.String("exporter", "stdout", "stdout or otlp (uses OTEL_EXPORTER_OTLP_* environment variables)")
	body := flag.Bool("body", false, "capture demo request and response bodies with JSON redaction")
	flag.Parse()
	if err := run(*exporter, *body); err != nil {
		log.New(os.Stderr, "", 0).Fatal(err)
	}
}

func run(kind string, capture bool) (runErr error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var exporter sdktrace.SpanExporter
	var err error
	switch kind {
	case "stdout":
		exporter, err = stdouttrace.New(stdouttrace.WithPrettyPrint())
	case "otlp":
		exporter, err = otlptracehttp.New(ctx)
	default:
		return fmt.Errorf("unknown exporter %q", kind)
	}
	if err != nil {
		return err
	}
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", "clientcore-trace-example"))),
	)
	defer func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := provider.Shutdown(shutdownCtx); err != nil && runErr == nil {
			runErr = err
		}
	}()
	tracer := provider.Tracer("clientcore-example")
	propagator := propagation.TraceContext{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := propagator.Extract(req.Context(), propagation.HeaderCarrier(req.Header))
		ctx, span := tracer.Start(ctx, "demo-server", trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"trace_id": trace.SpanContextFromContext(ctx).TraceID().String(),
			"message":  "ok", "token": "demo-response-secret",
		})
	}))
	defer server.Close()
	tracing, err := middleware.NewStandardHttpOtelTraceMiddleware(
		middleware.WithOtelTracerProvider(provider),
		middleware.WithOtelBodyCapture(middleware.OtelBodyCapture{
			Request: capture, Response: capture, MaxBytes: 1024,
			Redact: func(_ context.Context, body []byte) ([]byte, error) {
				var value map[string]any
				if err := json.Unmarshal(body, &value); err != nil {
					return nil, err // Incomplete or unknown bodies are omitted.
				}
				for _, key := range []string{"password", "token"} {
					if _, ok := value[key]; ok {
						value[key] = "[REDACTED]"
					}
				}
				return json.Marshal(value)
			},
		}),
	)
	if err != nil {
		return err
	}
	status, err := middleware.NewStandardHttpStatusCodeMiddleware()
	if err != nil {
		return err
	}
	client, err := clientcore.NewClientCore(
		clientcore.WithHttpMiddlewares("status", status),
		clientcore.WithHttpMiddlewares("trace", tracing), // Last registered, outermost span.
	)
	if err != nil {
		return err
	}
	ctx, parent := tracer.Start(ctx, "demo-operation")
	defer parent.End()
	var result struct {
		TraceID string `json:"trace_id"`
	}
	if err := client.HttpPost(ctx, server.URL, map[string]string{"message": "hello", "password": "demo-request-secret"}, &result); err != nil {
		return err
	}
	if result.TraceID != parent.SpanContext().TraceID().String() {
		return fmt.Errorf("downstream trace ID does not match parent")
	}
	fmt.Fprintf(os.Stderr, "Trace propagated: %s\n", result.TraceID)
	return nil
}
