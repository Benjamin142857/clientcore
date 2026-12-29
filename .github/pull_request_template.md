## Problem and Result / 问题与结果

Describe the trigger and resulting behavior. Link the relevant issue if one exists.

## Compatibility / 兼容性

Describe public API, error-chain, middleware-order, configuration or dependency changes.
Write "None" if there is no compatibility impact.

## Validation / 验证

- [ ] Changed Go files are formatted with gofmt.
- [ ] Relevant tests, go test -count=1 ./... and go vet ./... pass.
- [ ] Race tests pass for shared-state changes, or limitations are explained below.
- [ ] Permanent tests use the corresponding source basename; no local agent_test.go is added.
- [ ] Both README languages, examples and CHANGELOG.md are updated when applicable.
- [ ] No real credentials, sensitive payloads or unrelated generated files are included.

Commands run and remaining limitations:
