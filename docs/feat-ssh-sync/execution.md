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
