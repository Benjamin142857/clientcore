# Security Policy / 安全策略

## Reporting Privately

Use GitHub's private advisory form when private vulnerability reporting is enabled:

https://github.com/Benjamin142857/clientcore/security/advisories/new

If that form is unavailable, use a contact method listed on the maintainer's
[public profile](https://github.com/Benjamin142857). If no private contact is
available, open an issue requesting a private reporting channel **without**
exploit details, credentials, sensitive URLs or customer data. Do not post a
working exploit in a public issue or pull request.

优先使用 GitHub 私密安全报告；若入口尚未启用，通过维护者公开资料中的渠道联系，
或仅公开请求私密联系方式，不披露利用细节、凭证或业务数据。

Include affected commit/version, Go version, environment, expected/actual behavior,
impact and a minimal reproduction using synthetic data. Coordinate disclosure
with maintainers. This project does not currently promise a response-time SLA or
operate a paid bounty program.

## Supported Revisions

No stable release support window has been established yet. Security reports for
the current development revision are welcome. Supported stable release lines and
end-of-support dates will be documented here when such a policy exists.
Use current security-patched Go and dependencies; the minimum in `go.mod` is not
a guarantee that every allowed toolchain patch is free of vulnerabilities.

## Operational Boundaries

- Use HTTPS for credentials; Basic authentication is encoding, not encryption.
- Default Go redirects are enabled. Known sensitive headers receive Go's domain
  filtering, but custom API keys may be forwarded. Authenticate only against
  endpoints and redirect destinations you trust.
- Authentication runs once per SDK operation. Redirected requests are not signed
  again; no retry, token refresh or automatic login protocol is provided.
- Query credentials can appear in access logs, URLs and network/provider errors.
- Status errors retain response previews. Trace body capture defaults off and has
  no universal redactor. Enabling it can export secrets or personal data.
- Preview limits bound content sizes, not arbitrary user-provided Reader/callback
  execution time. Middleware, token providers and synchronous exporter calls are
  outside the HTTP client timeout.
- Custom middleware and callback implementations are trusted code and own their
  synchronization, cancellation and cleanup.

## Dependency Checks

Run a current Go vulnerability scan before releases:

```sh
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
go -C example run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

The CI configuration includes both scans (root library module and the separate
`example/` module). The root scan intentionally excludes example-only dependencies. A finding can depend on toolchain,
platform and call reachability; investigate it rather than suppressing it by
default. Dependency updates and scans do not constitute a security audit.
