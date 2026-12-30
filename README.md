<p align="center">
  <img src="assets/logo.svg" width="112" height="112" alt="ClientCore logo">
</p>

<h1 align="center">ClientCore</h1>

<p align="center">
  A Go foundation for JSON HTTP SDK clients, with composable middleware,<br>
  authentication and OpenTelemetry tracing.
</p>

<p align="center">
  <a href="https://github.com/Benjamin142857/clientcore/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/Benjamin142857/clientcore/ci.yml?label=CI&amp;logo=githubactions&amp;logoColor=white" alt="CI status"></a>
  <a href="https://pkg.go.dev/github.com/Benjamin142857/clientcore"><img src="https://pkg.go.dev/badge/github.com/Benjamin142857/clientcore.svg" alt="Go Reference"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.26.9%2B-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.26.9 or newer"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-087F8C" alt="MIT License"></a>
</p>

<p align="center">
  <strong>English</strong> | <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/Benjamin142857/clientcore">API reference</a> ·
  <a href="example/">Examples</a> · <a href="CHANGELOG.md">Changelog</a> ·
  <a href="CONTRIBUTING.md">Contributing</a> · <a href="SECURITY.md">Security</a> · <a href="LICENSE">MIT License</a>
</p>

## Project Status

`v1.0.0` was released on 2026-12-29 (09:34 UTC): the [GitHub Release and tag](https://github.com/Benjamin142857/clientcore/releases/tag/v1.0.0)
point to commit [`ffc282b`](https://github.com/Benjamin142857/clientcore/commit/ffc282b06c8dcbf4d4c99d7e4d206fc195482513).
`v1.1.0` release notes are prepared in [CHANGELOG](CHANGELOG.md) (`1.1.0 - 2026-12-30`),
and the `v1.1.0` tag and GitHub release are created separately from the release commit.
`v1.1.0` is source-compatible with `v1.0.0` (old status names remain as deprecated
aliases); see [Unreleased](CHANGELOG.md#unreleased) for later changes. Consumers
should pin a specific tag or commit in `go.mod`.

## Why ClientCore

Downstream SDKs can embed or compose `ClientCore` to reuse request construction,
JSON encoding/decoding, query encoding, response limits, error classification,
authentication and tracing. Service-specific endpoints, models, business errors
and credential acquisition remain in the downstream SDK or application.

- GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS and TRACE convenience methods.
- Struct query parameters using `url` tags from `go-querystring`.
- Client defaults and per-call configuration, validated before middleware runs.
- JSON request bodies, bounded response reads and reusable response caches.
- Context cancellation, network timeouts and errors compatible with `errors.Is`.
- Optional status validation, Basic/Bearer/API Key auth and OTel client spans.
- Local, runnable auth and tracing examples with no account required.

## Requirements and Installation

The current module declares **Go 1.26.9 or newer**. That is a module requirement,
not a recommendation to stay on an old patch: use a current security-patched Go
toolchain. Compatibility with earlier Go versions is not claimed.

```sh
go get github.com/Benjamin142857/clientcore
```

During development, examples are a separate module under `example/`: run `go -C example run ./auth` from the repository root, or `go run ./auth` inside `example/`.
Consumers should pin an available reviewed version or commit in their `go.mod`.

## Quick Start

This complete program starts its own local endpoint. Save it in your application
module after installing ClientCore, then run it with `go run .`.

```go
package main

import (
    "context"
    "fmt"
    "io"
    "log"
    "net/http"
    "net/http/httptest"
    "time"

    "github.com/Benjamin142857/clientcore"
    "github.com/Benjamin142857/clientcore/middleware"
)

func main() {
    server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "application/json")
        _, _ = io.WriteString(w, `{"message":"hello"}`)
    }))
    defer server.Close()

    status, err := middleware.NewStandardHttpStatusCodeMiddleware()
    if err != nil {
        log.Fatal(err)
    }
    client, err := clientcore.NewClientCore(
        clientcore.WithTimeout(5*time.Second),
        clientcore.WithHttpMiddlewares("status", status),
    )
    if err != nil {
        log.Fatal(err)
    }

    query := struct {
        Page int `url:"page,omitempty"`
    }{Page: 1}
    var result struct {
        Message string `json:"message"`
    }
    ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
    defer cancel()
    if err := client.HttpGet(ctx, server.URL, query, &result); err != nil {
        log.Fatal(err)
    }
    fmt.Println(result.Message)
}
```

Always initialize through `NewClientCore`; a nil or zero-value client returns
`ErrInvalidConfig`. A constructed client may be shared when its middleware and
authenticators are concurrency-safe. Apply options during construction only.

## Requests and Configuration

### HTTP Methods

Every convenience method delegates to:

```go
func (c *ClientCore) HttpSend(
    ctx context.Context, method, url string,
    query, req, rsp interface{}, options ...config.ClientConfigOption,
) error
```

| Method | Parameter before response destination |
| --- | --- |
| `HttpGet`, `HttpHead`, `HttpDelete`, `HttpOptions`, `HttpTrace` | Query struct or struct pointer |
| `HttpPost`, `HttpPut`, `HttpPatch` | JSON request value |
| `HttpSend` | Separate query and JSON request values |

Query fields use `url` tags (`omitempty`, slices and `url:"-"` are supported by
the underlying encoder). Encoded keys replace the same keys already in the URL;
other URL parameters remain. Arbitrary query maps are not accepted by this API.
Non-nil request values are JSON encoded, including strings and byte slices
according to `encoding/json`; they are not sent as raw bodies.

### Defaults and Per-Call Overrides

Import per-call options from `github.com/Benjamin142857/clientcore/config`.
The snippets below are fragments used inside your application.

```go
err := client.HttpGet(ctx, endpoint, query, &result,
    config.WithTimeout(2*time.Second),
    config.WithMaxResponseBodySize(2<<20),
    config.WithHeader(map[string]string{"X-Request-ID": "request-123"}),
)
```

| Setting | Client option | Per-call option | Default / zero |
| --- | --- | --- | --- |
| Timeout | `clientcore.WithTimeout` | `config.WithTimeout` | 10 seconds / disabled |
| Response body limit | `clientcore.WithMaxResponseBodySize` | `config.WithMaxResponseBodySize` | 10 MiB / unlimited |
| Headers | `clientcore.WithHeader` | `config.WithHeader` | None / nil clears the configured set |

Negative timeouts/limits, nil options, nil or typed nil middleware, duplicate
middleware IDs and header names differing only in case are rejected. Even equal
values under `X-Key` and `x-key` are a configuration conflict.

The timeout covers HTTP execution (including default redirects) and response
network reads. Encoding, in-memory decoding, middleware, credential providers,
body redaction and synchronous tracing callbacks are outside that timeout.
A request context with an earlier deadline still takes precedence for network IO.

### Headers and Host

Header maps are copied when options are applied, and client default headers are
copied for each call. A per-call header option **replaces the whole default set**;
it does not merge with it. Setting a per-call trace/request ID this way also drops
default auth headers unless you include them or use auth middleware.

Payload requests initially get `Content-Type: application/json`. Configured
headers override that default, and middleware may override them again. `Accept`
is not automatically set. `Host` (case-insensitive) maps to `Request.Host`, not
the header map; an empty value falls back to the URL host. This changes HTTP
Host/HTTP2 authority, not the connection address or TLS SNI.

`Content-Length`, `Transfer-Encoding` and `Trailer` retain Go's dedicated request
field semantics. Header values do not automatically populate those fields.
Changing Content-Type/Content-Encoding does not change JSON encoding or compress
the body; changing Accept does not select another response decoder. Explicitly
setting `Accept-Encoding: gzip` disables Go's automatic gzip decompression for
that request; this package adds none. Use `identity` to request no compression.

### Responses and Cache

Pass a pointer to receive JSON. A nil destination skips decoding but still reads,
limits and closes the response. HEAD, 204 and 205 also skip decoding. Other empty
responses are decoding errors when a JSON destination is supplied.

`GetHttpRspBody(rsp, limit)` is available for response inspection:

- The first read closes the original Body once and caches bytes and its error.
- Limits count actual bytes read, including Transport-decompressed bytes.
- Overflow returns the allowed prefix and an error matching
  `ErrHttpResponseBodyTooLarge`; exact fits succeed (one extra byte is probed).
- A positive limit also bounds returned copies from an existing cache, without
  shrinking the cache or losing the original read error.
- Zero returns the retained cache, or reads without a limit on the first call;
  it cannot recover bytes discarded by an earlier limited read.
- Returned bytes are independent. Repeated calls reset the cached reader;
  its `Close` is a no-op. Access one response sequentially.
- Negative limits fail without consuming, closing, replacing or resetting Body.
- Replacing Body discards its cache. A subsequent first reader establishes a new
  cache and limit; previously consumed stream bytes cannot be recovered.

`GetHttpReqBody(req, limit)` is the request counterpart for inspection (`[]byte, error`).
It matches `ErrHttpRequestBodyTooLarge` on overflow (returning the allowed prefix)
and rejects negative limits with `ErrInvalidConfig` before touching `req.Body`.
Unlike `GetHttpRspBody`, it never truncates or caches on `req.Body`: it reads a
`GetBody()` copy (closing it) or splices consumed bytes back into non-replayable
streams so the full outgoing body and its `Close` remain intact. Zero limit reads
without a limit.

## Middleware

```go
type HttpMiddleware interface {
    BeforeRequest(req *http.Request) error
    AfterDecode(req *http.Request, rsp *http.Response, err error) error
}
```

Register middleware with a unique ID using `WithHttpMiddlewares`.
**Later registration runs BeforeRequest earlier**. Successful before hooks
register after hooks that unwind in reverse execution order:

```text
Registration: status -> auth -> trace
Before:       trace -> auth -> status -> HTTP -> read -> decode
After:        status -> auth -> trace
```

Hooks receive a non-nil request. Read context only from `req.Context()`; derive
from it and assign `*req = *req.WithContext(ctx)` to propagate a new context.
`AfterDecode` runs even when later stages fail or the context is canceled, and
`rsp` may be nil. A middleware whose own before hook fails must clean up its own
resources; its after hook is not registered. After hooks can replace or clear an
error, so return the incoming error unchanged unless intentionally handling it.

### Status Validation

```go
status, err := middleware.NewStandardHttpStatusCodeMiddleware(
    middleware.WithStatusSuccessCodes(200, 201, 204),
    middleware.WithStatusBodyPreviewSize(8<<10),
)
```

Handle `err` before registration. Since `v1.1.0` the primary type, constructor and option type
use the full `Code` spelling; the v1.0.0 `Coe` spellings remain as `Deprecated` aliases so
`v1.0.0` code compiles unchanged. Defaults accept all 200-299 codes with a 4 KiB response preview; no status
middleware is installed automatically. `WithStatusSuccessCodes()` restores all
2xx, and a preview size of zero restores its default. Nil options and negative
sizes fail construction. Later options replace earlier ones.

Rejected statuses produce `middleware.HttpStatusError` with StatusCode, cloned
Header, bounded Body, BodyTruncated and Cause. Existing core read/decode/size
errors remain discoverable. Diagnostic preview overflow marks truncation and
does not add a new operation-size failure; other read failures are preserved.
Successful statuses do not clear incoming errors.

### Authentication

Create a handler, wrap it, check the constructor error, then register `auth`:

```go
auth, err := middleware.NewStandardHttpAuthMiddleware(
    &middleware.BearerAuthenticator{Token: token},
)
```

| Handler | Configuration |
| --- | --- |
| `BasicAuthenticator` | Username, Password; usernames cannot contain `:` |
| `BearerAuthenticator` | Token without the `Bearer ` prefix; RFC 6750 token syntax |
| `APIKeyAuthenticator` | Name, Key, Location (`APIKeyInHeader` or `APIKeyInQuery`) |
| `DynamicBearerAuthenticator` | `TokenProvider func(context.Context) (string, error)` |
| `AuthenticatorFunc` | Adapts `func(*http.Request) error` |
| `CompositeAuthenticator` | Created by `NewCompositeAuthenticator(handlers...)` |

Struct handlers implement `Authorize` on pointers. Nil/typed nil handlers are
rejected by middleware/composite constructors; handler settings are validated
when Authorize runs. Built-in validation errors omit credential values. API Key
Header mode rejects Host and dedicated transport fields. Auth fields are replaced,
not appended. Built-ins leave the request body untouched.

```go
handler, err := middleware.NewCompositeAuthenticator(
    &middleware.DynamicBearerAuthenticator{
        TokenProvider: func(ctx context.Context) (string, error) {
            return credentials.AccessToken(ctx) // your provider
        },
    },
    &middleware.APIKeyAuthenticator{
        Name: "X-API-Key", Key: apiKey, Location: middleware.APIKeyInHeader,
    },
)
```

The provider owns token acquisition, caching, expiration and refresh, must honor
context cancellation and support concurrent calls. OAuth libraries can be adapted
there; this package does not implement OAuth flows or caching. Provider errors
are preserved. Composite handlers execute in supplied order, stop on first error,
allow later values to overwrite earlier ones, and do not roll back prior changes.
Do not mutate shared handler fields during requests.

Custom handlers implement `Authorize(req *http.Request) error`. Inspect Body using
`GetBody()` when available, close the copy, and never consume the outgoing stream.
Register auth before request-mutating middleware if auth must see their changes.

### OpenTelemetry Tracing

```go
tracing, err := middleware.NewStandardHttpOtelTraceMiddleware(
    middleware.WithOtelTracerProvider(provider),
    middleware.WithOtelTracerName("example.com/my-sdk"),
)
```

The application supplies or globally configures an OTel TracerProvider, sampler,
SpanProcessor and exporter, and owns flush/shutdown. The library uses the OTel API;
SDK/exporters in this module support tests/examples and are not initialized by
the middleware. Without an SDK, default API tracing does not record/export spans.

Trace middleware creates one CLIENT child Span per SDK operation, inheriting a
valid parent Trace ID and creating a new Span ID; an SDK creates a root trace if
there is no parent. It injects W3C TraceContext by default. Incoming servers must
extract context themselves. `WithOtelPropagator` supports custom/composite formats;
Baggage requires explicit opt-in. Tracer name identifies instrumentation scope,
not `service.name` or the operation Span name; empty uses the middleware package.

Register trace **last** to start first and finish last. It covers following hooks,
HTTP, response reads and decoding, not earlier configuration/encoding. Cleanup
restores the parent Span while retaining derived context values and cancellation.
Default attributes exclude URL path/query, headers, bodies and raw error messages;
error events use categories. Provider operations may block if a platform SDK is
synchronous. Avoid duplicate instrumentation unless nested spans are intentional.

Optional controlled debugging:

```go
capture := middleware.OtelBodyCapture{
    Request: true, Response: true, MaxBytes: 32<<10,
    Redact: redactBody, // func(context.Context, []byte) ([]byte, error)
}
// Pass middleware.WithOtelBodyCapture(capture) to the trace constructor.
```

Both switches default off. Zero MaxBytes means **32 KiB for each body**. Content
is bounded before and after optional redaction; the input may be incomplete JSON.
Redaction failure omits content, with no raw fallback. The callback must be
concurrency-safe and must not panic. Capture uses GetBody copies/core response
caches; it does not change operation results. Read failure marks truncated and
capture_error; pure preview overflow only marks truncated. Custom attributes use
`clientcore.http.request.body.*` and `clientcore.http.response.body.*` with content,
truncated and capture_error fields. Exporters may impose additional limits.
No automatic redaction is performed: captured bodies can contain secrets.

### Debug Output

`middleware.StandardHttpDebugMiddleware` is an optional local debugging helper that
prints one formatted block to standard output for each stage:

```go
debug, err := middleware.NewStandardHttpDebugMiddleware(
    middleware.WithDebugBodyPreviewSize(8<<10), // optional; 0 uses 4 KiB
)
// Check err, then register with clientcore.WithHttpMiddlewares("debug", debug).
```

- `BeforeRequest` prints Method, URL, Proto, effective `req.Host` (when non-empty),
  sorted headers and a bounded body string read via `GetHttpReqBody`, which
  never consumes or truncates the outgoing request body.
- `AfterDecode` prints Status, elapsed time, sorted headers, a bounded copy from
  `GetHttpRspBody`, and the `Error` field when `err != nil`. It **always returns
  `err` unchanged**; preview overflow or debug read failures never alter the
  operation result, and the core response cache stays intact for downstream code.
- Defaults: writes to `os.Stdout` (resolved at write time) and previews up to
  **4 KiB per body** (`DefaultHttpDebugBodyPreviewSize`). `WithDebugWriter`
  redirects output (nil/typed nil rejected); `WithDebugBodyPreviewSize(0)` uses
  the default and negative sizes fail construction. Nil options and
  uninitialized (nil/zero-value) instances return `ErrInvalidConfig` from
  `BeforeRequest` (their `AfterDecode` still returns `err` unchanged).
- Whole blocks are serialized with an internal mutex for concurrent callers.
  **Output is never redacted**: Authorization/API Key headers, query credentials
  and bodies appear verbatim. Use only for controlled local debugging.

Ordering: register `debug` first (before other `WithHttpMiddlewares` calls) to
observe the request closest to the wire (after other before hooks) and the raw
operation result before other after hooks rewrite errors; register it last to
wrap other middleware like trace.

## Errors

Use `errors.Is` for categories and `errors.As` for status details. For example,
inside an application function after a call:

```go
if errors.Is(err, clientcore.ErrHttpTimeout) {
    // Network timeout; underlying deadline/net errors remain available.
}
if errors.Is(err, clientcore.ErrHttpResponseBodyTooLarge) {
    // The core retained only the allowed response prefix.
}
var statusErr *middleware.HttpStatusError
if errors.As(err, &statusErr) {
    fmt.Println(statusErr.StatusCode, statusErr.BodyTruncated)
}
```

| Category | Meaning |
| --- | --- |
| `ErrClientCoreError` | Common root for framework errors |
| `ErrInvalidConfig` | Invalid initialization or call configuration |
| `ErrHttpEncodeRequestError`, `ErrHttpEncodeQueryError` | Encoding failed |
| `ErrHttpNewRequestError`, `ErrHttpDoRequestError` | Request creation/execution failed |
| `ErrHttpReadResponseError`, `ErrHttpDecodeResponseError` | Response reading/JSON decoding failed |
| `ErrHttpTimeout` | Additional network timeout marker |
| `ErrHttpResponseBodyTooLarge` | Response/view exceeded its byte limit |
| `ErrHttpRequestBodyTooLarge` | `GetHttpReqBody` request body exceeded its byte limit |
| `ErrHttpResponseIsNil` | Missing response |
| `ErrMiddleWareError` | Middleware failure (public spelling retained) |
| `middleware.ErrHttpStatus` | Rejected HTTP status |

An error may match multiple categories. Active `context.Canceled` is not a
timeout. Raw network/provider errors and status previews may contain sensitive
data; avoid logging them indiscriminately.

## Runnable Examples

```sh
go -C example run ./auth
go -C example run ./auth -mode composite
go -C example run ./trace
go -C example run ./trace -body
go -C example run ./trace -exporter otlp
```

Examples are a separate Go module under `example/` (with `replace` to the local
checkout) so their exporter dependencies are not added to library consumers; the
commands above run from the repository root (or run `go run ./auth` / `go run ./trace`
inside `example/`).

[Auth examples](example/auth/README.md) cover eight modes.
[Trace examples](example/trace/README.md) demonstrate parent/client/server spans,
redaction and stdout or OTLP/HTTP export. Only OTLP mode needs an external
Collector and its environment configuration; the others use local dummy services.

## Boundaries and Security

- This is a JSON SDK base, not a raw/streaming HTTP client. It has no automatic
  SDK retry, multipart/form encoder, download API, BeforeDecode or CONNECT helper.
- A new http.Client is created per call while Go's default Transport is shared,
  retaining connection pooling. Client/Transport injection is not exposed.
- Default redirects remain enabled. Middleware/auth run once per SDK operation,
  not per redirect; signatures are not regenerated. Go may filter Authorization
  on cross-host redirects, but custom API Key headers can still be forwarded.
  Use trusted endpoints and redirect targets for credential-bearing requests.
- Use HTTPS for real credentials. Query API keys can appear in URLs/logs/errors.
- `StandardHttpDebugMiddleware` prints URLs, headers and bodies without redaction to
  stdout; keep it out of production runs where credentials or user data appear.
- User middleware is trusted code; it owns its synchronization and cleanup.

## Development and Versioning

```sh
go build ./...
go test -count=1 ./...
go vet ./...
go test -race -count=1 ./...
```

Tests cover context unwinding, bounds/caches/errors, shared auth, OTel export,
verified local TLS with HTTP/2, 307/308 replay and custom propagation/Baggage.
CI runs on Linux and Windows; local results do not guarantee every proxy/vendor.
See [CONTRIBUTING.md](CONTRIBUTING.md) for formatting and test-file conventions.

Changes are maintained in [CHANGELOG.md](CHANGELOG.md) using Keep a Changelog
categories. Version tags follow Semantic Versioning: breaking public API changes
after 1.0 require a new major version. No release/tag is created by documentation.

## License and Identity

Code, documentation and the original [SVG logo](assets/logo.svg) are distributed
under the [MIT License](LICENSE). The teal C and dark core represent a reusable
client foundation; opposing coral paths represent request and response flow.
The SVG is self-contained, with no external fonts, scripts or embedded trackers.
