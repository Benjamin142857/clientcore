# Authentication Examples

Examples are a standalone Go module in `example/`. Run from this `example/` directory
(from the repository root use `go -C example run ./auth` instead):

```sh
go run ./auth
```

Each example starts a temporary HTTP server on loopback, sends requests through
`ClientCore`, verifies credentials at the server, and shuts the server down.
No external service, account, environment variable, or real credential is needed.
Authentication failures produce a nonzero exit code. Output contains only the
example name, request number, and authentication result.

Select one example with `-mode`:

| Mode | Demonstrates |
| --- | --- |
| `all` | Run every example (default) |
| `basic` | Username and password with `BasicAuthenticator` |
| `bearer` | Static token with `BearerAuthenticator` |
| `header` | API key in a named header |
| `query` | API key replacing an existing query parameter while preserving others |
| `dynamic` | Request context passed to a token provider, with a different demo token on each of two requests |
| `func` | Inline custom logic using `AuthenticatorFunc` |
| `custom` | A struct implementing `Authorize(*http.Request) error` |
| `composite` | Bearer and header API key applied to the same request |

```sh
go run ./auth -mode basic
go run ./auth -mode dynamic
go run ./auth -mode composite
```

The handler setup is in `run`; `runExample` demonstrates constructing
`StandardHttpAuthMiddleware`, registering it with `WithHttpMiddlewares`,
installing the optional status middleware, and checking a decoded response.
The status middleware also uses constructor options and returns an error:

```go
status, err := middleware.NewStandardHttpStatusCodeMiddleware(
    middleware.WithStatusSuccessCodes(200, 201, 204),
    middleware.WithStatusBodyPreviewSize(8 << 10),
)
```

Handle the constructor error before registering `status`. With no options, all
2xx statuses are accepted and response previews are bounded to 4 KiB.

Struct authenticators are passed as pointers; `AuthenticatorFunc` is a function
value. Replace the demo credentials and local endpoint when adapting the code.

## Usage Notes

- The local demo uses HTTP only for loopback requests with dummy credentials;
  use HTTPS when sending real credentials.
- `TokenProvider` is called once per authorization. The counter in this demo
  illustrates replacement, not OAuth token acquisition or automatic refresh.
  A real provider owns caching, expiry, and refresh, must honor its context, and
  must support concurrent calls.
- Shared authenticator fields must not be modified during concurrent requests.
- Composite handlers run in the supplied order, stop on the first error, and
  allow later handlers to replace earlier fields. Changes are not rolled back.
- Middleware registered later runs `BeforeRequest` earlier. Register auth first
  when it needs to observe changes made by other request middleware.
- The middleware hooks are `BeforeRequest(req *http.Request) error` and
  `AfterDecode(req *http.Request, rsp *http.Response, err error) error`;
  read cancellation and context values from `req.Context()`. To propagate a
  derived context, assign `*req = *req.WithContext(ctx)`. `TokenProvider` still
  takes a context argument, obtained from the current request by its authenticator.
- Authentication runs once per SDK operation, including operations that redirect;
  a redirect does not invoke the authenticator again. Custom credential headers
  do not receive the same redirect filtering as standard Authorization headers.
- Query credentials can appear in URLs, access logs, and network error messages.
