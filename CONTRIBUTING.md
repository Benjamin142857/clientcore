# Contributing / 参与贡献

English and Chinese issues and pull requests are welcome. Read the
[README](README.md), [中文说明](README.zh-CN.md) and [Code of Conduct](CODE_OF_CONDUCT.md)
before making changes. Report security problems through [SECURITY.md](SECURITY.md).

欢迎中英文交流；修改前请阅读使用说明及行为准则，安全问题不要公开提交复现细节。

## Development

Use the Go version required by `go.mod` or a newer security-patched toolchain.
Clone the repository and work from its root:

```sh
go mod download
go build ./...
go test -count=1 ./...
go vet ./...
go test -race -count=1 ./...
go -C example run ./auth
go -C example run ./trace -body
```

Examples live in the nested `example/` Go module (`replace` points to the parent
checkout) so exporter dependencies such as `stdouttrace` stay out of the root
module graph and `go get github.com/Benjamin142857/clientcore`. Root `go test ./...`
does not traverse `example/`; build, vet and test examples from `example/` (or via
`go -C example ...`) when you change example code.

The race detector requires a supported platform and C toolchain. State any checks
you could not run. Tests use local endpoints; real OTLP export is optional and
requires your Collector. Do not add real tokens, accounts, certificates or payloads.

## Change Scope

- Discuss significant API/protocol changes in an issue before a large implementation.
- Preserve the existing JSON-focused scope, constructor validation and error chains.
- Keep defaults in `const.go`; use `errors.Is`/`errors.As` rather than parsing text.
- Middleware context comes only from `req.Context()`; preserve it when deriving one.
- Options are construction-only. Shared handlers/callbacks must be concurrency-safe.
- Format changed Go files with `gofmt`; keep new dependencies justified and narrow.
- Do not bundle unrelated refactors, generated output or local IDE configuration.

## Tests and Documentation

Permanent tests belong next to their source with exactly the same basename:
`http.go` -> `http_test.go`, `middleware/Authenticator.go` ->
`middleware/Authenticator_test.go`. Add cases to those files instead of creating
scenario-suffixed files such as `http_header_test.go`.

Temporary local verification belongs in `agent_test.go` in the tested package;
it is ignored by Git. Never force-add it. Move useful regression cases into the
corresponding permanent test file before submitting a fix. Tests touching global
HTTP state must restore it and must not run in parallel with conflicting tests.

长期测试必须与源码同目录、同主名；临时验证放在 Git 忽略的 `agent_test.go`，不得强制提交。
测试应覆盖外部行为、错误链和资源生命周期，不能依赖真实服务或固定端口。

Update both README languages when public behavior changes. Update `doc.go` for
package contracts, runnable examples for usage changes, and `CHANGELOG.md` under
Unreleased using Added/Changed/Fixed/Deprecated/Removed/Security as appropriate.
Never claim an unpublished release exists. Document API migration steps.

## Pull Requests

Explain the concrete problem, resulting behavior, compatibility impact and checks
performed. Include a focused regression test for a bug. Mark remaining limitations
honestly. Reviewers may request smaller scope or more evidence. Contributors keep
their copyright and submit contributions under the repository's [MIT license](LICENSE);
no separate CLA or sign-off process is currently required.

## Maintainer Release Review

1. Freeze and review the intended public API and migration notes.
2. Run build, tests, vet, race tests, examples and a current `govulncheck` scan.
3. Resolve or assess security findings against actual usage; never relabel a failed
   scan as clean. Verify on the supported CI operating systems and Go versions.
4. Check that both READMEs, examples, license and changelog match the release commit.
5. Move Unreleased entries into the real version/date and review the clean commit.
6. Create/push the intended tag and publish release notes only when authorized.

Adding release files does not itself authorize a tag, push or publication.
