// Package clientcore provides a JSON HTTP foundation for SDK clients.
//
// Initialize clients with NewClientCore; the zero value is not ready for use.
// Options are construction-only. An initialized client may be shared by
// concurrent requests if its middleware is also concurrency-safe.
//
// The default HTTP timeout is ten seconds. WithTimeout and config.WithTimeout
// configure the client and per-call timeout respectively. Zero disables the
// HTTP client timeout; negative values are rejected. This timeout covers HTTP
// execution and response body reads, not encoding, decoding or middleware.
// Context deadlines still apply to network operations.
//
// Responses default to a 10 MiB limit on the bytes read after automatic
// decompression. WithMaxResponseBodySize changes the client limit, and
// config.WithMaxResponseBodySize overrides it for one call. Zero means unlimited.
// Limit failures match ErrHttpResponseBodyTooLarge through errors.Is and include
// the byte limit in their message. Network timeouts additionally
// match ErrHttpTimeout while preserving their original error chains.
//
// Requests with a JSON payload default to Content-Type application/json before
// middleware runs. WithHeader sets default headers; config.WithHeader replaces
// that header set for one call (nil clears it). Header maps are copied when
// options are applied. Configured headers override the JSON Content-Type default,
// and middleware may override them again.
// Header names must be unique ignoring case, even when their values are equal;
// conflicting names are rejected as ErrInvalidConfig before middleware runs.
//
// Header options populate http.Request.Header, except Host (case-insensitive),
// which sets http.Request.Host for the HTTP Host or HTTP/2 authority before
// middleware runs. Middleware may override it again or clear it to use URL.Host.
// An empty configured Host also uses URL.Host. This does not change the
// connection address or TLS server name. Content-Length,
// Transfer-Encoding and Trailer follow net/http's dedicated request fields and
// transport rules; setting their Header entries does not configure those fields.
// Changing Content-Type or Content-Encoding does not change JSON encoding or
// compress the request body. Accept does not change the JSON response decoder.
//
// The default Transport automatically decompresses gzip only when it requested
// gzip itself. Explicitly setting Accept-Encoding: gzip disables that automatic
// decompression, and this package adds no decompression of its own. Use
// Accept-Encoding: identity to request an uncompressed response.
//
// Passing a nil response destination skips JSON decoding but
// still reads, limits and closes the response body. HEAD, 204 and 205 responses
// also skip decoding. Other empty responses fail when JSON decoding is requested.
//
// Middleware registered later executes BeforeRequest earlier. Successful before
// hooks unwind through AfterDecode in reverse execution order, including when a
// later stage fails. A hook whose BeforeRequest fails must clean up its own
// partial work. AfterDecode may replace or clear the error; it must return the
// incoming error unchanged when not handling it. Response body caches are local
// to each response and must be accessed sequentially.
// Both middleware hooks receive a non-nil *http.Request and use req.Context()
// as the only context source; they have no separate context argument. To pass a
// derived context to later hooks and HTTP, assign *req = *req.WithContext(ctx)
// after deriving ctx from req.Context(). After hooks still run when the request
// context is canceled, and rsp may be nil. Client entry points continue accepting
// context.Context. Custom middleware must use these request-only hook signatures.
//
// The optional middleware.StandardHttpAuthMiddleware calls an Authenticator in
// BeforeRequest. NewStandardHttpAuthMiddleware rejects nil and typed nil handlers.
// BasicAuthenticator, BearerAuthenticator and APIKeyAuthenticator provide static
// credentials; API keys support APIKeyInHeader and APIKeyInQuery locations.
// Struct authenticators implement Authorize with pointer receivers; pass pointers
// such as &middleware.BearerAuthenticator{Token: token} to middleware constructors.
// Their fields must not be modified during shared use. Invalid credentials or
// settings are reported by Authorize as ErrInvalidConfig; the middleware
// constructor only validates the handler itself. Credentials are not included
// in built-in validation errors. Prefer HTTPS for credential-bearing requests.
// Query API keys may be exposed in URLs, logs and network error messages.
//
// AuthenticatorFunc adapts custom functions with a value receiver, analogous to
// http.HandlerFunc. DynamicBearerAuthenticator calls
// TokenProvider with req.Context() once per authorization, then validates and
// applies the returned token using BearerAuthenticator. The provider must honor
// cancellation and support concurrent calls; it owns token acquisition, caching,
// expiry and refresh. OAuth libraries can be adapted in the provider; this package
// implements neither OAuth flows nor token caching. Provider errors are preserved.
// NewCompositeAuthenticator copies a nonempty list of non-nil handlers and runs
// them in order, stopping on the first error. Later handlers overwrite matching
// fields, and changes completed before a failure are not rolled back.
//
// Custom authenticators may use req.Context() for cancellation; this work is
// outside the HTTP client timeout. Body inspection should use req.GetBody() and
// close the copy without consuming req.Body. For authentication to run after
// other request-mutating middleware, register authentication first (later
// registrations run earlier). Authentication runs once per SDK operation, not
// on each redirect; redirected requests are not reauthorized or re-signed.
//
// StandardHttpOtelTraceMiddleware creates a client child span from req.Context(),
// injects W3C TraceContext and ends the span after decoding. With an SDK provider,
// missing parent context starts a new trace. Register trace middleware last to
// include other middleware. Hooks access the current context through req.Context(),
// including changes made by earlier hooks. Preserve it when modifying requests.
// Trace cleanup restores the previous current span while retaining context values,
// cancellation and deadlines derived by later middleware.
// Configure sampling, exporters and provider shutdown in the host application;
// without an SDK the global OTel API does not record or export spans.
// WithOtelTracerName sets the instrumentation scope name; an omitted or empty
// name defaults to github.com/Benjamin142857/clientcore/middleware. It does not
// change service.name or individual span names.
//
// Tracing excludes pre-hook configuration and encoding and records no raw URL,
// query, headers or error text. Optional WithOtelBodyCapture enables independent
// debug request/response body attributes; both default off, with a 32 KiB limit
// when MaxBytes is zero. Redaction is opt-in and receives a bounded, possibly
// incomplete prefix. Redaction failure omits content; capture errors do not
// change operation results. Body read failures mark captured content truncated
// and set capture_error; size overflow alone only marks truncation.
// Request capture uses GetBody copies, response capture
// uses the core cache and retains its original size limit. Capture can expose
// sensitive data and should only be enabled deliberately in controlled debugging.
// See example/trace for stdout and OTLP/HTTP exporting and example-specific JSON
// redaction. One span covers the SDK operation, including any redirects.
// The optional middleware.StandardHttpDebugMiddleware prints request/response method or
// status, URL, elapsed time, headers, bounded body strings and non-nil errors to
// os.Stdout (or WithDebugWriter). AfterDecode always returns the incoming error
// unchanged; preview overflow only marks truncation in the printed output.
// NewStandardHttpDebugMiddleware rejects nil options, nil/typed nil writers and negative
// body preview sizes; WithDebugBodyPreviewSize zero uses 4 KiB. Request inspection
// uses GetBody copies and preserves non-replayable streams. Output is unredacted
// (including credentials and query values), so enable it only for local debugging.
//
// WithStatusBodyPreviewSize configures status previews at construction; zero
// selects 4 KiB. The constructor rejects negative sizes and nil options.
// GetHttpReqBody is the non-destructive request counterpart for inspection. It
// returns (bytes, error) like GetHttpRspBody and matches ErrHttpRequestBodyTooLarge
// on overflow, but never truncates the outgoing stream: it reads a GetBody copy
// (closing it) or splices consumed bytes back into a non-replayable req.Body. It
// does not cache on req.Body; negative limits and nil requests fail with
// ErrInvalidConfig before touching Body. Zero limit reads without a limit.
// GetHttpRspBody applies a positive limit to each returned copy, including cached
// reads. A smaller cached view returns a prefix and ErrHttpResponseBodyTooLarge,
// preserving the original read error without changing cached data or errors.
// A later zero or larger limit can retrieve the retained cache, but cannot recover
// bytes discarded during the first stream read. Returned bytes remain independent.
// Both middleware use positive limits. Preview overflow marks truncation without adding an operation
// failure; errors already reported by the core are preserved. Replacing Body
// discards its cache, so the first subsequent reader establishes a new limit.
//
// HTTP status codes do not produce errors by themselves. The optional
// middleware.StandardHttpStatusCodeMiddleware accepts all 2xx responses by default.
// Initialize it with middleware.NewStandardHttpStatusCodeMiddleware and handle its
// configuration error. WithStatusSuccessCodes replaces the default success set;
// an empty list restores all 2xx. Options apply in order and later ones override
// earlier ones. Settings are private and options are construction-only.
// Other statuses produce HttpStatusError. Since v1.1.0 the primary names use the
// Code spelling; the v1.0.0 StandardHttpStatusCoeMiddleware,
// NewStandardHttpStatusCoeMiddleware and StandardHttpStatusCoeOption spellings
// remain as deprecated aliases so v1.0.0 source compiles unchanged.
// Default net/http redirect behavior is retained: redirects occur
// inside Do, so middleware runs once for the SDK call, not once per redirect.
// net/http filters known sensitive headers on redirects according to its domain
// rules; custom credentials such as X-API-Key do not receive the same filtering.
// Client/transport injection and custom redirect configuration are deferred.
package clientcore
