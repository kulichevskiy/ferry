# SSH sync verification

## Scope and permissions

Use the [Basic profile](../sdlc/project.md) for the SSH change in [d6e1472](https://github.com/kulichevskiy/ferry/commit/d6e1472b0b7fc851e18e4404a4fb5fb798e03a03) and its Windows regression. The original change is already on `main`. The follow-up branch is `fix/windows-ssh-sync`. The maintainer authorized a PR into `main`, Codex review requests and scoped fixes. Leave the PR open.

## Baseline

[CI run 49991976249](https://github.com/kulichevskiy/ferry/actions/runs/49991976249) passed on Ubuntu and macOS. [Windows](https://github.com/kulichevskiy/ferry/actions/runs/49991976249/job/154097555827) failed SSH exchange, owner recovery and existing-group migration. The handshake reached EOF before enrollment. The client did not report a specific cause.

Local macOS with Go 1.26.5 and OpenSSH 10.2p1 passed `go mod verify`, `go mod tidy -diff`, `gofmt -l *.go`, `go vet ./...`, the CLI build and `go test -race -v -count=1 -timeout 120s ./...`. All five SSH tests ran. Only the two opt-in load tests skipped.

## Windows test credentials

[Go's permission bits on Windows](https://pkg.go.dev/os#Chmod) leave inherited permissions in place. [Windows OpenSSH](https://github.com/PowerShell/Win32-OpenSSH/wiki/Security-protection-of-various-files-in-win32-openssh) checks access to private keys. Restrict the fresh test directory to the current account before creating the credentials. Forward client diagnostics to standard error in isolated loopback tests. Preserve strict host key checks and the test assertions.

Local review covered the command arguments, the temporary directory boundary and the production SSH path. The Windows runner must confirm the result.

On 2026-12-17 the same local gates passed with `ssh.go` at blob `37dbdf4` and `ssh_test.go` at `9421b40`. The Windows test executable cross-compiled with `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c .`. Both load tests stayed opt-in. Next, check all three PR jobs and request review of the patch and the original SSH changes.

## PR #1, first review

[Codex](https://github.com/kulichevskiy/ferry/pull/1#issuecomment-7797734096) reported no major issues on `2779ea9`. [CI](https://github.com/kulichevskiy/ferry/actions/runs/49994443369) passed on Ubuntu and macOS. Windows got past enrollment, but `TestSSHRecovery` failed with EOF during the first sync after import. The unknown-host error in the log is expected in a separate negative test.

The test server closed the SSH transport as soon as it copied the final reply to the channel. A slow reader reproduced truncation locally in 8 of 10 runs with a 384 KiB reply. Signal EOF on the channel and wait for the client to finish before closing the transport. This changes only the test fixture. `TestSSHTunnelFinalReply` passed 50 consecutive runs after the fix.

On 2026-12-17 the full local gates above passed with `ssh_test.go` at blob `54ae666`, including all six SSH tests, the Windows cross-build and 12 repetitions of exchange, recovery and migration. Only the two opt-in load tests skipped. Recheck all three remote jobs and request a new Codex review after pushing.

## PR #1, second review and handoff

On 2026-12-17 [CI](https://github.com/kulichevskiy/ferry/actions/runs/49995341622) passed Windows, macOS and Ubuntu on `e7db1bb6aec41394d37bfda52f4367a575e344a0`. [Codex](https://github.com/kulichevskiy/ferry/pull/1#issuecomment-7797827237) completed review of this head with no major issues. The [request](https://github.com/kulichevskiy/ferry/pull/1#issuecomment-7797803218) also linked the earlier SSH change. There were no open threads or required approvals. GitHub reported [PR #1](https://github.com/kulichevskiy/ferry/pull/1) mergeable into `main` at `d6e1472`. Left open for the maintainer. The PR description links the results so the reviewed head stays unchanged.

## PR #1, CLI help and README update

The maintainer requested this change in the same PR, with a fresh Codex review and no merge. The update adds offline help for individual commands and guides for setup, membership, additional folders and SSH. Both README prompts ask for the operator's paths.

On 2026-12-17 the full local checks passed with `help.go` at `ecd0da2`, `main.go` at `9f57366` and `help_test.go` at `b78fd24`. The race suite passed 24 tests and skipped the two opt-in load tests. The Windows test executable cross-compiled. A three-device loopback run checked the documented enrollment, preview, two-way exchange, unchanged second pass, revocation, second group and pause/resume steps with an isolated binary.

For the reviewed commit and any findings, see the [Codex review summary](https://github.com/kulichevskiy/ferry/pull/1#issuecomment-7797707153), [platform checks](https://github.com/kulichevskiy/ferry/pull/1/checks) and the verification section of [PR #1](https://github.com/kulichevskiy/ferry/pull/1).
