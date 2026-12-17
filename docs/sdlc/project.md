# Ferry project SDLC profile

Status: ready
Policy acceptance: The maintainer accepted Basic on 2026-12-17.
Verification profile: Basic
Artifact root: docs/
Change-directory pattern: feat-{slug}
Task source of truth: Git files
Delivery: One branch and pull request per change against `kulichevskiy/ferry:main`.
Delegation: Sequential unless separately authorized.

## Standards

Follow [AGENTS.md](../../AGENTS.md), [CONTRIBUTING.md](../../CONTRIBUTING.md) and [SECURITY.md](../../SECURITY.md). The [CI workflow](../../.github/workflows/ci.yml) defines platform commands. The [user guide](../guide.md) describes the supported behavior.

## Verification

Run the checks at the repository root with Go 1.25.1 or later. CI uses Go 1.26.x. Install OpenSSH and a compiler for the race detector. Use temporary folders, an isolated `FERRY_HOME` and `FERRY_NETWORK=loopback`. Never test against real accounts or shared folders.

| Check | Requirement | Scope and passing result |
| --- | --- | --- |
| Dependencies | Required | `go mod verify` succeeds and `go mod tidy -diff` reports no changes. |
| Formatting and lint | Required | `gofmt -l *.go` prints no paths and `go vet ./...` succeeds. |
| Type checking and build | Required | `go build -trimpath .` compiles the CLI on each platform. Use `-o` with a temporary path locally. |
| Unit and integration tests | Required | `go test -race -count=1 ./...` passes on Linux and macOS. Windows runs `go test -count=1 ./...`. |
| End-to-end behavior | Required | The same suite exercises two-way sync, an unchanged second pass, enrollment, read-only access, conflict handling and owner recovery. SSH tests use the real client and a disposable loopback server. A missing client leaves this check unverified. |
| CRAP and mutation testing | Not required | Basic has no thresholds for either check. |
| Load tests | Not required | The benchmarks with `FERRY_BENCH=1` are opt-in. |

For fast feedback run `go test -v -count=1 -run '^TestSSH' .` on transport changes. Before merge run all required checks. Keep each change's evidence in `docs/feat-{slug}/execution.md`. On 2026-12-17 the local suite and verification commands passed on macOS with Go 1.26.5 at `d6e1472`. The [initial Windows failure](https://github.com/kulichevskiy/ferry/actions/runs/49991976249) is tracked in [the SSH task](../feat-ssh-sync/execution.md).

## Pull requests

Open a draft, check the change locally, then mark it ready. Require successful `test (ubuntu-latest)`, `test (macos-latest)` and `test (windows-latest)` jobs on the current head or its GitHub merge candidate. The maintainer enforces these checks during handoff. On 2026-12-17 GitHub reported no branch protection or rules for `main`.

Request `@codex review` once per head when authorized. Require a completed Codex response with no major issues or an explicit equivalent for that head. A reaction alone does not count. Resolve all review threads and blocking findings with evidence. Recheck mergeability, approvals and the current head before handoff.

Record trigger and merge authorization for each task. Leave the PR open unless the maintainer requests a merge. Use a GitHub merge method allowed by the repository with an expected-head guard if authorized.

## Setup gaps

None.
