# Interactive init delivery

The maintainer requested implementation, documentation and production delivery after agreeing on the terminal walkthrough. Full-send, [intent](intent.md), [spec](spec.md) and [plan](plan.md) revision 1. Coordinator working sequentially on codex/interactive-init from 92c0f91. Scope includes a draft PR, review requests, gated merge and signed publication. T01 starts with local setup and isolated verification. No service changes on user devices.

## Verification

T01 integrated in ecc77d5. T02 covers the release installer, both READMEs, help, operator guides and JSON instructions. The combined input digest on 2026-12-17 was ebcabdf100e5a9af2371b12c65f932509e8c06302571c2991bd6e14ada2c0945 from `git diff --name-only 92c0f91 | grep -v '^docs/feat-' | LC_ALL=C sort | git hash-object --stdin-paths | shasum -a256`.

- macOS arm64, Go 1.26.5. Passed `go mod verify`, `go mod tidy -diff`, `gofmt -l *.go`, `go vet ./...`, `go build -trimpath` and focused race tests for local setup, existing state, mocked LocalAPI and help. A pseudo-terminal exercised Tab, spaces, arrows, deferred setup, SSH selection and cancellation.
- Localhost port exhaustion prevented host SSH tests. Reproduced the polling problem in the client lifecycle and fixed connection reuse. Verified 20 status polls over one in-memory HTTP connection. Kept the working service untouched. A failing draft test selected the wrong menu entry, fixed before the passing run.
- Linux arm64, Go 1.26.12. Isolated Docker with the same dependencies from `go mod vendor` passed `go vet ./...` and `go test -race -count=1 -timeout 4m ./...` including the OpenSSH fixture. Two real terminal sessions verified enrollment, public keys and request ID, preview, no early exchange and a two-way note/image transfer. All fixtures used isolated homes and loopback. No login service was installed.
- Verified links, installer hash and shell syntax. The package helper built five targets and a source archive with a disposable signature. Checked all ZIPs, signature, installation and CLI help. The final installer hint and digest were then updated and verified separately.

[Local review](review.md) precedes publication. Next gates are a draft PR, remote review, three-platform CI and an expected-head merge. Use the PR and release records for final remote receipts.

[PR 4](https://github.com/kulichevskiy/ferry/pull/4) reviewed 9d1ac21. Codex found a second installation attempt after joining on a previously configured device. Corrected the service prompt and matching logic. Verified snapshot b0e1ab23869578bb88a9fd4ade547900a795f1567866ee4ad33ccfb69822ccd5 (git hash-object of service_unix.go, service_unix_test.go, service_windows.go and setup_service.go piped through shasum -a256). Reran the Basic checks above including the new test with substitute service managers on macOS and Linux, the race suite in Linux and both terminal exercises. Request fresh review and CI before merge.
