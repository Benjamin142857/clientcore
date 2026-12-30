# OpenTelemetry Trace Example

Run from this `example/` directory (standalone Go module). From the repository root,
use `go -C example run ./trace` instead:

```sh
go run ./trace
go run ./trace -body
```

The example starts a temporary loopback HTTP server and exports an application
span, a ClientCore client span, and a downstream server span to stdout. It verifies
that all three use the same Trace ID and shuts down the provider to flush exports.
No external service is required for stdout mode.

To export OTLP/HTTP to your own Collector, set standard exporter environment
variables and run OTLP mode (PowerShell example):

```powershell
$env:OTEL_EXPORTER_OTLP_ENDPOINT = "http://localhost:4318"
go run ./trace -exporter otlp
```

The Collector must be running separately. Configure production endpoint, TLS,
headers and credentials through the official exporter settings. Export errors
are handled by OTel; requests are not failed by asynchronous export errors.
The library middleware does not own, flush or shut down your provider.

To customize the instrumentation scope name, pass
`middleware.WithOtelTracerName("example.com/payment-sdk")` to
`NewStandardHttpOtelTraceMiddleware`. An omitted or empty name defaults to
`github.com/Benjamin142857/clientcore/middleware`. This is independent of the
resource's `service.name` and the individual span names such as `HTTP POST`.

Register trace middleware last so it starts before auth and status middleware and
ends after their hooks. The client span covers subsequent middleware, HTTP,
response reads and decoding; configuration and encoding occur before it starts.
Hooks use req.Context() as their only context source, without a separate context
argument. Custom middleware must derive new contexts from req.Context() and
assign `*req = *req.WithContext(ctx)` to preserve and propagate trace state.

W3C TraceContext is injected by default. Baggage is not enabled by default; use
WithOtelPropagator with a composite propagator to opt in. Inbound servers must
extract incoming trace headers, as this example does. With a configured SDK,
missing or invalid parent context starts a new trace. Without an SDK provider,
the default OTel API does not record or export spans.

## Optional Body Capture

`-body` enables independent request and response capture switches through
`WithOtelBodyCapture`. Both are off by default. A zero MaxBytes selects 32 KiB per
body; a positive value sets a byte bound. The bound applies before and after
redaction. Captured attributes are custom `clientcore.http.request.body.*` and
`clientcore.http.response.body.*`, with content, truncated and capture_error fields.

The demo redacts top-level password/token fields and omits content on JSON parse
failure. This is example-specific, not a general redaction policy. The callback
receives a possibly truncated prefix (which may be invalid JSON), must be
concurrent-safe, and must not panic. Failed redaction never falls back to raw data.
Choose a production redactor appropriate for your schema. Traces can contain
sensitive data when body capture is enabled; use only in controlled debug sessions.
OTel processors/exporters may apply additional attribute limits.

Request capture reads a GetBody copy and leaves the outgoing stream untouched;
non-replayable bodies are omitted. Response capture uses the core response cache,
retains the core size limit, and does not turn an HTTP/decode failure into success.
Positive GetHttpRspBody limits also bound copies returned from an existing cache;
smaller previews do not shrink the retained cache or change its original error.
Capture errors are attributes, not operation errors. Preview overflow only marks
truncation. Fresh reads of a Body replaced by another
hook also use the capture limit; the existing core error is never cleared.
Body read failures also set truncated=true and capture_error=body_read_failed,
because captured content may be incomplete even when it is below the size limit.
Ordinary headers, query, URL path and raw error messages are not recorded by default. Error events contain
only categories, so a network error containing query credentials is not exported.

The middleware produces one client span for the whole SDK operation, including
redirects, rather than one per network attempt. Default net/http redirect behavior
remains in effect. Avoid overlapping automatic instrumentation unless additional
nested client spans are intentional.
