# Changelog

All notable changes are recorded here. This file follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) categories and
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

所有重要变化统一维护于本文件；后续变化先记录在 Unreleased，发布时归入对应版本。

## Unreleased

No changes recorded yet.

## 1.1.0 - 2026-12-30

Minor release prepared on 2026-12-30. This entry records the release contents; the
`v1.1.0` tag and GitHub release are published separately from the release commit.
All public API changes in this release are backward compatible with `v1.0.0`.

本次次版本发布内容汇总，准备日期为 2026-12-30，`v1.1.0` tag 与 GitHub Release 在发布提交后单独创建。本版本对 `v1.0.0` 保持源码向后兼容，不含破坏性变更。

### Added

- `middleware.StandardHttpDebugMiddleware` for local debugging: initialized with
  `NewStandardHttpDebugMiddleware(options ...StandardHttpDebugOption)` and writes
  formatted request and response blocks to `os.Stdout` by default (resolved at
  write time). `BeforeRequest` prints method, URL, protocol, non-empty request
  Host, sorted headers and a bounded request body string; `AfterDecode` prints
  status, elapsed time, sorted headers, a bounded copy from `GetHttpRspBody` and
  the error line when `err != nil`, always returning the incoming error unchanged.
  新增可选 `middleware.StandardHttpDebugMiddleware`：默认向 stdout 分块打印请求/响应关键信息、Header 与限长 Body 字符串，响应侧打印状态码、耗时与非空错误，`AfterDecode` 始终原样返回错误。
- Debug middleware options `WithDebugBodyPreviewSize(size int64)` (zero selects
  `DefaultHttpDebugBodyPreviewSize` of 4 KiB; negative sizes rejected) and
  `WithDebugWriter(writer io.Writer)` (nil/typed nil writers rejected), plus the
  prebuilt concurrency-safe shared instance `middleware.HttpDebugStdoutMiddleware`
  (default stdout and 4 KiB preview, unredacted). Output is never redacted; enable
  it only for controlled local debugging. Request bodies are read through
  `GetHttpReqBody` without consuming the outgoing stream; internal locking keeps
  concurrent log blocks from interleaving.
  同步新增调试选项 `WithDebugBodyPreviewSize`（0 使用默认 4 KiB，负数拒绝）、`WithDebugWriter`（拒绝 nil/typed nil）以及可直接共享的预构造实例 `HttpDebugStdoutMiddleware`；输出不做自动脱敏，内部互斥锁保证并发下整块日志不交叉。
- `clientcore.GetHttpReqBody(req, limit) ([]byte, error)` for bounded, non-destructive
  request body inspection and the new `ErrHttpRequestBodyTooLarge` sentinel
  (alongside `ErrClientCoreError`, distinct from `ErrHttpResponseBodyTooLarge`).
  Overflow returns a prefix and the size error; zero reads without a limit;
  negative limits and nil requests return `ErrInvalidConfig` before touching Body.
  新增 `GetHttpReqBody` 与独立超限标识 `ErrHttpRequestBodyTooLarge`：优先读取 `GetBody` 副本，非重放流读取后原样接回，不消费或截断实际发送流。
- Correctly spelled status middleware API `StandardHttpStatusCodeMiddleware`,
  `NewStandardHttpStatusCodeMiddleware` and `StandardHttpStatusCodeOption` as the
  primary names going forward.
  状态码中间件正式采用 `Code` 完整拼写的主名 `StandardHttpStatusCodeMiddleware` 系列（构造函数与 Option 类型同步）。

### Deprecated

- `StandardHttpStatusCoeMiddleware`, `NewStandardHttpStatusCoeMiddleware` and
  `StandardHttpStatusCoeOption` are kept as aliases for the `v1.0.0` spellings so
  existing `v1.0.0` code continues to compile unchanged in `v1.1.0`. They are not
  scheduled for removal within `v1.x`. Migrate to the `Code` spellings when
  convenient (`StandardHttpStatusCodeMiddleware`, `NewStandardHttpStatusCodeMiddleware`,
  `StandardHttpStatusCodeOption`).
  旧拼写 `StandardHttpStatusCoeMiddleware`、`NewStandardHttpStatusCoeMiddleware`、`StandardHttpStatusCoeOption` 以兼容别名保留，标记 `Deprecated` 但在整个 `v1.x` 内持续可用，`v1.0.0` 用户升级到 `v1.1.0` 无需修改现有代码；新代码建议直接使用 `Code` 拼写。

### Changed

- Moved `example/` into its own Go module (`github.com/Benjamin142857/clientcore/example`
  with `replace` to the parent checkout). Examples are excluded from the root
  module's package list, `go test ./...`, root module zip and root `govulncheck`
  scan; `stdouttrace` is no longer a root `go.mod` requirement. The `otlptracehttp`,
  `otel/sdk`, `proto/otlp` and `protobuf` direct requirements remain in root
  `go.mod` only because root `middleware` package tests import them directly.
  将 `example/` 拆分为独立 Go module 并 `replace` 到本地父目录，示例不再计入根模块包列表与打包；`stdouttrace` 从根 `go.mod` 直接依赖移除（其余四个测试直引的模块仍作为测试直接依赖保留）。
- CI now verifies, builds, vets and runs examples from `example/`, Dependabot
  tracks both `/` and `/example` modules, and `govulncheck` scans both modules.
  CI、Dependabot 与 `govulncheck` 已同步覆盖根模块和独立的 `example/` 模块。
## 1.0.0 - 2026-12-29

First stable release. The `v1.0.0` tag and GitHub release were published on
2026-12-29 at commit [`ffc282b`](https://github.com/Benjamin142857/clientcore/commit/ffc282b06c8dcbf4d4c99d7e4d206fc195482513)
(feature baseline [`66f1473`](https://github.com/Benjamin142857/clientcore/commit/66f1473ced8e621effc6429f14f988e3f04c2e34),
plus changelog preparation and the `x/net` v0.64.0 security upgrade). Symbol
spellings below reflect the released tag; later renames are listed in Unreleased.

首个稳定版本，`v1.0.0` tag 与 GitHub Release 已于 2026-12-29 发布并指向 `ffc282b`（功能基线 `66f1473`，另含变更日志准备与 `x/net` v0.64.0 安全升级）。以下符号拼写以已发布标签为准，后续更名见 Unreleased。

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
