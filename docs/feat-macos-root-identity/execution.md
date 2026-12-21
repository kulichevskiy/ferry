# macOS sync after restart and local activity logs

The maintainer requested a fix for sync after restart, live log inspection, a commit, a PR and the Codex review loop. Merge and release are outside this handoff. Use the [Basic profile](../sdlc/project.md) on branch `codex/macos-root-identity-and-sync-logs` against `main`, starting from `15c026f793ade7360c9779a25703e224738b9e33`.

## Local verification and review

The input digest is `ca65c3fdce9aeaa2777e205a7d646f2ad8c0f4b204f2cac53bc771c4e19bf8d7` from `git hash-object -- *.go go.mod go.sum | shasum -a 256`. Checks ran on macOS arm64 with Go 1.26.5, disposable roots and profiles, OpenSSH and loopback networking.

- Passed `go mod verify`, `go mod tidy -diff`, `gofmt -l *.go`, `go vet ./...`, `go build -trimpath -o "$TMPDIR/ferry" .` with a private temporary output directory, and `FERRY_APFS_TEST=1 go test -race -count=1 ./...`. All 11 focused tests in `go test -count=1 -v -run '^TestSSH' .` passed. Load benchmarks are opt-in.
- `TestMacSyncAfterRemount` rejected a different APFS volume at the same path. The daemon started before the original volume returned with a new device number, resumed both directions automatically, then passed a no-change sync. Legacy repair tests covered stale plans, changed files, file replacement, pause preservation and directory replacement.
- Isolated CLI checks covered old and new logs, filters, text and JSON streaming, rotation and Ctrl+C. A disposable legacy profile migrated after review. The persisted UUID matched the OS volume UUID. The older binary rejected the updated root. Policy and history were unchanged.
- Sequential local review covered root checks on the open directory, profile locking, exact inventory comparison, log privacy, rotation and documentation. Independent Codex review remains required.

The new macOS root identifier is local to the device. Keep the updated CLI and service together. The peer protocol stays at `ferry/1`. See [compatibility and repair](../guide.md#mac-root).

## Remote handoff

Open a draft, mark it ready after local checks, then verify all three platform jobs and a clean Codex review on the final head. Record any follow-up fixes here. Leave the PR open.
