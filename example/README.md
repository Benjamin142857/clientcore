# ClientCore Examples

This directory is a separate Go module (`github.com/Benjamin142857/clientcore/example`)
with `replace github.com/Benjamin142857/clientcore => ../`, so it builds and runs against
your local checkout while keeping OTLP/stdout exporter dependencies out of the root
`clientcore` module and out of downstream library consumers.

- [`auth`](auth/README.md): local Basic/Bearer/API Key, dynamic token, function,
  custom and composite authentication examples (no external account needed).
- [`trace`](trace/README.md): parent/client/server OTel spans, W3C context
  propagation, optional body capture/redaction, stdout and OTLP/HTTP export.

Run from this directory (`cd example`):

```sh
go run ./auth
go run ./auth -mode composite
go run ./trace
go run ./trace -body
```

Or run from the repository root without changing directory:

```sh
go -C example run ./auth
go -C example run ./trace -body
```

示例为独立 Go module，`replace` 指向父目录源码；请在本目录执行 `go run ./auth` / `go run ./trace`，或在仓库根目录使用 `go -C example run ...`。