# Ferry v0.3.1 delivery

The maintainer requested a commit, pull request, Codex review loop and stable release of the working changes. Deliver through the reviewed merge to main, then sign the archives and check the package channels. Base `50787fadf6e5e5ec6ab2a23075b523608deebb86`. Branch `codex/uninstall-and-upgrades`. Use the [Basic profile](../sdlc/project.md) and isolated test devices.

## Scope and local review

- On macOS and Linux, offer an uninstall preview, remove the matching user service and installed program, and preserve the profile unless the user confirms erasure. Refuse mismatched services, unsafe profiles and stale plans. Keep synced folders, package sources and remote grants. Windows has manual steps.
- Check for an active remote user service before upgrades over SSH. Bound the prepare request to a stale daemon and explain how to restart. Keep the existing transport, access rules, protocol and storage format.
- Pin the installer and instructions to v0.3.1. Clarify the optional relay and the separate listener used for SSH into a Tailscale profile.
- Sequential local review covered the executable and profile selection, service definitions, deletion allowlist, device locks, package failures, setup guard and help. Independent remote review remains required.

## Verification before opening the PR

macOS arm64, Go 1.26.5, OpenSSH, short temporary roots and loopback. Input `b62a16ab0dfe9e51d124586f6aefb100dd21b4c4799c088cab63dcf9a98df44d` is the SHA-256 of Git object IDs for sorted Go sources, go.mod, go.sum and scripts/install.sh.

- Passed `go mod verify`, `go mod tidy -diff`, `gofmt -l *.go`, `go vet ./...`, `go build -trimpath -o bin/ferry-next .` and `go test -race -count=1 -timeout 4m ./...`.
- The focused SSH, upgrade and removal tests passed without skips. The full suite includes bidirectional transfer, repeat sync, read-only enforcement and recovery.
- An isolated executable passed the CLI preview, plan mismatch, profile deletion and terminal confirmation checks. A disposable Homebrew layout with simulated brew and launchctl commands removed a custom-profile service before the package. Both scenarios preserved the note. Verified documentation links and installer SHA-256.
- Linux arm64 passed `go vet -mod=vendor ./...` and `go test -mod=vendor -race -count=1 -timeout 4m ./...` in the offline Go 1.26 Bookworm container. Installed and removed an isolated DEB with dpkg. The program and test profile were removed and the separate note was intact.

Next steps are three platform jobs and a clean Codex review on the final head. Record subsequent review rounds here and verify the tag, signature, published archives, Homebrew formula and APT index after merge.

## PR 6, round 1

[PR #6](https://github.com/kulichevskiy/ferry/pull/6) opened as a draft and marked ready after verification. [Codex cleared 2dfc3f32f95e555263c35044f39ef08a044e6f47](https://github.com/kulichevskiy/ferry/pull/6#issuecomment-7835694468) with no findings. [Ubuntu and Windows passed](https://github.com/kulichevskiy/ferry/actions/runs/50261958498). macOS was queued when the maintainer requested English-only documentation. Returned the PR to draft for that change.

The README now introduces peer-to-peer sync, installation on Mac and Windows, first launch and the agent prompt. Moved the three-device walkthrough into the English guide. Updated the release archive file list and checked the active documentation links. Go, module, installer and CI inputs are unchanged. Rebuilt tree `2653d91c740c45f4f7fbbbffce1b12dc83017df3` before this receipt with `python3 scripts/package.py v0.3.1 --test-key` in a temporary directory. All six ZIPs passed integrity and English-only documentation checks. Verified the temporary signature and installed the arm64 archive in isolation with `scripts/install.py`. The binary reported v0.3.1 and returned the uninstall instructions. Require fresh CI and review on the updated PR.
