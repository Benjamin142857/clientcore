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
//
// HTTP status codes do not produce errors by themselves. The optional
// middleware.StandardHttpStatusCoeMiddleware accepts all 2xx responses by default.
// Initialize it with middleware.NewStandardHttpStatusCoeMiddleware; supplying
// codes replaces the default success set. Other statuses produce HttpStatusError.
// Default net/http redirect behavior is retained: redirects occur
// inside Do, so middleware runs once for the SDK call, not once per redirect.
// Client/transport injection and custom redirect configuration are deferred.
package clientcore
