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

[PR #7](https://github.com/kulichevskiy/ferry/pull/7) opened as a draft and was marked ready after the local checks. The [first CI run](https://github.com/kulichevskiy/ferry/actions/runs/50845393768) passed on Ubuntu, macOS and Windows. [Codex reviewed `f92e7ca4cb0e8c9196742809865a73eeb154fe94`](https://github.com/kulichevskiy/ferry/pull/7#issuecomment-7918992233) and reported no major issues. There were no findings or threads to resolve.

The follow-up commit only records these results. The Go and module input digest is unchanged. For the final head, use the [current checks](https://github.com/kulichevskiy/ferry/pull/7/checks) and the [Codex review summary with the reviewed commit](https://github.com/kulichevskiy/ferry/pull/7#issuecomment-7918951880). Require all three jobs to pass and a completed review without findings on that same head. Leave the PR open.

## Stable release v0.4.0

The maintainer approved merging [PR #7](https://github.com/kulichevskiy/ferry/pull/7) and requested publication. All three CI jobs passed on the merge commit `c319249d60fa349bf51bbf4ad3a50c62671d0123`. The release branch `codex/release-v0.4.0` updates the installer and public guides only. Use the same review loop and merge the release pins after all three platform checks and Codex review pass. Publish the exact merged tree with the pinned signer and verify the downloads, Homebrew and APT.

On 2026-12-21, macOS arm64 with Go 1.26.5 passed module verification, tidy diff, formatting, vet, a trimmed build and the race suite with loopback networking. Checked the shell syntax, help and installer digest against the guide. Built five platform archives and one source archive in isolation with a disposable test key. All ZIP integrity and manifest checks passed. The isolated Apple Silicon install reported `v0.4.0` and `ferry/1` and displayed help for both new commands. These trial archives are excluded from publication.
