# Changelog

All notable changes are recorded here. This file follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) categories and
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

所有重要变化统一维护于本文件；后续变化先记录在 Unreleased，发布时归入对应版本。

## Unreleased

No changes recorded yet.

## 1.0.0 - 2026-12-29

First stable release, prepared from commit
[`66f1473`](https://github.com/Benjamin142857/clientcore/commit/66f1473ced8e621effc6429f14f988e3f04c2e34).
This entry records the release contents; the version tag and GitHub release are
published separately.

首个稳定版本，发布基线为 `66f1473`；以下汇总初始功能与修复，兼容性变化以早期未发布版本为参照。

### Added

- JSON HTTP foundation with GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS and TRACE
  methods, struct query encoding and client/per-call options.
- Header configuration with per-call set replacement and Host-to-Request.Host
  mapping before middleware execution.
- Constructor/call validation, typed nil rejection and the shared `IsNil` helper.
- Default ten-second HTTP timeout, network timeout classification, a default
  10 MiB response limit and bounded reusable response body caching.
- Optional `StandardHttpStatusCoeMiddleware` with configurable accepted statuses,
  4 KiB default previews and structured status error metadata.
- `StandardHttpAuthMiddleware`, static Basic/Bearer/API Key handlers, dynamic
  Bearer providers, function adapters and ordered composite authentication.
- `StandardHttpOtelTraceMiddleware` with parent-aware client spans, W3C context
  injection, configurable tracer/provider/propagator and application-owned exports.
- Opt-in body capture with a 32 KiB default per body, bounded redaction and
  diagnostic capture metadata.
- Runnable local authentication and stdout/OTLP tracing examples.
- HTTP/2 over verified local TLS, 307/308 replay and propagation/Baggage tests.
- English/Chinese README, MIT license, contribution/security/conduct guidance,
  GitHub contribution templates, CI/dependency-update configuration and SVG logo.

### Changed

The following API changes apply to users of early, untagged development revisions;
they are included in the initial stable API, not changes from an earlier stable release.

- **Breaking:** middleware hooks now use only the request context:
  `BeforeRequest(*http.Request) error` and
  `AfterDecode(*http.Request, *http.Response, error) error`.
- **Breaking:** replace the early `StatusCode` middleware with
  `StandardHttpStatusCoeMiddleware`, initialized by its constructor.
- **Breaking:** status construction now accepts `StandardHttpStatusCoeOption`
  values and returns `(*StandardHttpStatusCoeMiddleware, error)`; accepted codes
  and preview size are configured through `WithStatusSuccessCodes` and
  `WithStatusBodyPreviewSize`, not public fields.
- Struct authenticator methods use pointer receivers; pass pointers to constructors.
- Positive `GetHttpRspBody` limits apply to returned cached views as well as fresh
  reads. Smaller views preserve cached data and original errors.
- Successful before hooks unwind on later failures; after hooks may intentionally
  replace or clear errors and otherwise preserve the incoming error.
- HEAD/204/205 skip decoding; nil destinations still read, limit and close Body.
- Request payloads default to JSON Content-Type before middleware.

### Fixed

- Preserve original read/decode/cancellation/timeout error chains and partial
  response content, including size errors used with `errors.Is`.
- Bound diagnostic reads after middleware replaces a response Body, without
  turning preview overflow into a new operation failure.
- Copy only the requested cached prefix rather than the entire response for a
  limited preview; keep cached content independent from caller modifications.
- Restore parent Span/current trace state after nested tracing while preserving
  derived context values, cancellation and deadlines.
- Mark partially read captured bodies as truncated and preserve separate read
  failure metadata; omit raw content after redaction failure.
- Reject ambiguous header names differing only in case and isolate per-call maps.

### Security

- Upgrade `golang.org/x/net` from `v0.63.0` to `v0.64.0` to address
  [GO-2026-7051](https://pkg.go.dev/vuln/GO-2026-7051), excessive CPU consumption
  in IDNA processing reachable through HTTP requests.

Release maintenance steps are documented in [CONTRIBUTING.md](CONTRIBUTING.md#maintainer-release-review).
Early commit messages such as `v2` are not treated as semantic version releases.
