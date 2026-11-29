# Contributing

- Base changes on the current package source and preserve the existing service and authentication contracts.
- Keep optional features disabled/lightweight by default unless the design explicitly requires otherwise.
- Prefer native OpenNDS and kernel nftables enforcement over extra daemons or polling.
- Include Go unit/regression tests for authorization, persistence, concurrency, quota and session changes.
- Run `gofmt`, `go test ./...`, `go vet ./...`, shell syntax checks and JSON validation where relevant.
- Do not claim an architecture/firmware target is supported until its own SDK package build and router installation tests pass.
- Do not commit router runtime data, credentials, generated package artifacts or signing keys.
