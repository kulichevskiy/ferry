# Contributing to Ferry

Use [the installation guide](docs/guide.md) to try Ferry and [the agent runbook](docs/agent-setup.md) for deployment tasks. Please report security issues through [the private process](SECURITY.md).

## Report a bug

Open a [GitHub issue](https://github.com/kulichevskiy/ferry/issues/new) with your OS and architecture, Ferry revision, number of devices, their roles and whether you used a service or foreground process. Include the smallest sequence of commands that reproduces the problem, expected result, actual result and exit codes. Use disposable files and aliases like `writer` and `worker`.

Remove personal directories, IPs, peer identifiers, folder names, key material and document contents. Never attach a real state directory or raw diagnostic dump.

## Local development

Use Go 1.25.1+ and a C compiler for the race detector. The default tests use temporary directories and loopback TLS. They require permission to bind to local ports and create local control sockets. They do not require a live tailnet. The SSH integration tests use the OpenSSH client with disposable keys, a test-only config and a local Go SSH server. If `ssh` is missing those tests are skipped. Run `go test -v -count=1 -run '^TestSSH' .` to check them explicitly.

```sh
git clone https://github.com/kulichevskiy/ferry.git
cd ferry
go mod download
go mod verify
go mod tidy -diff
gofmt -l *.go
go vet ./...
go test -race -count=1 ./...
go build -trimpath -o ./bin/ferry .
./bin/ferry version --json
```

Run `go test -count=1 ./...` where the race detector is unavailable. Use a short temporary directory such as `TMPDIR=/tmp` on macOS if a control socket path becomes too long. Keep `FERRY_NETWORK=loopback` confined to tests. It selects a random port on 127.0.0.1. Use `doctor --json` to find the test listener. For manual tests give each process a different temporary `FERRY_HOME` and a separate temporary root.

On macOS, the opt-in remount test creates two disposable APFS images using `hdiutil`. It checks that an unrelated volume at the same path is rejected, starts a loopback daemon with the original folder missing, then mounts the same volume under a different device number. It verifies automatic delivery both ways and a final no-change pass. The test requires permission to mount disk images.

```sh
TMPDIR=/private/tmp FERRY_NETWORK=loopback FERRY_APFS_TEST=1 go test -race -count=1 -v -run '^TestMacSyncAfterRemount$' .
```

### Code map

| Area | Files |
| --- | --- |
| Commands, JSON, exit codes | `main.go`, `cli_test.go` |
| Device configuration and persisted group state | `state.go` |
| File scanning, ignore rules and platform file IDs | `files.go`, `identity_*.go` |
| Revision history, changes, conflicts and deletion decisions | `sync.go`, `merge.go`, `maintenance.go` |
| Tailnet, SSH forwarding, TLS, group policy and peer exchange | `network.go`, `ssh.go`, `membership.go`, `exchange.go` |
| Foreground daemon, file watcher and background services | `daemon.go`, `service_*.go` |
| Multi-device behavior and opt-in load tests | `exchange_test.go`, `ssh_test.go` |

To run a focused test use `go test -count=1 -run '^TestFirstPlan$' .`. For optional local load tests reserve about 5 GB of free disk space. These measure loopback behavior.

```sh
FERRY_BENCH=1 go test -count=1 -timeout 8m -v -run 'TestScale|TestDeliveryDistribution'
```

## Pull requests

Keep changes focused. Add a regression test for behavior changes. For sync changes, verify both copies and test a second pass with no changes. Document any protocol, state, trust or compatibility impact. Keep CLI help, the [README](README.md), [setup guide](docs/guide.md) and agent examples consistent. Describe what you tested and which platforms remain unverified.

## Packaging

### Package repositories

Publish a stable `vX.Y.Z` release using GitHub or the authenticated GitHub CLI. Include all platform ZIPs, `SHA256SUMS` and `SHA256SUMS.sig` signed for principal `ferry` and namespace `ferry-release`. Both publishers check the manifest against their pinned public key before using the checksums. Rotate these pins deliberately before changing signers. Keep the release private key outside Actions.

- [Homebrew](https://github.com/kulichevskiy/homebrew-tap/actions/workflows/update.yml) checks the latest stable release every 15 minutes using a scheduled workflow in the tap. GitHub may delay scheduled jobs. Use **Run workflow** on `main` to refresh immediately. Check the version and hashes in `Formula/ferry.rb`.
- [APT](https://github.com/kulichevskiy/ferry/actions/workflows/apt.yml) runs on publication. Use **Run workflow** on `main` to retry or bootstrap. When a release is created by another workflow with `GITHUB_TOKEN`, explicitly dispatch the publisher because GitHub suppresses chained release events. It reads the current stable release even on retries. Check [the deployed version](https://kulichevskiy.github.io/ferry/version.txt) and test `apt update` and `apt-cache policy ferry` on a disposable machine.

The GitHub Pages source is Actions. The `ferry-packages` environment allows only `main` and version tags. Its `APT_SIGNING_KEY` is a dedicated ASCII-armored OpenPGP signing key. Changing this key requires migrating existing APT trust. The Linux CI step runs `bash scripts/apt/test.sh` with disposable keys, an isolated APT cache and a local repository. It requires `apt-utils`, GnuPG, OpenSSH, Python 3 and gzip.

### Release archives

The public installer in `scripts/install.sh` pins the official release version and signing key. Keep it in sync with the README and [setup guide](docs/guide.md). For an official release, include its exact bytes as `install.sh` in the signed checksums. Put the Windows ZIP digest in the release notes because the ZIP itself contains the guides.

Use a clean checkout containing only reviewed source files. The helper requires Python 3.8+, Go, and OpenSSH with `ssh-keygen -Y`. It creates local ZIPs for five targets, third-party notices, a source ZIP, `SHA256SUMS` and an OpenSSH signature. It never uploads artifacts. Use a fresh version name on each run.

```sh
python3 scripts/package.py local-check --test-key
```

That command generates an ephemeral key for local checks only. Never distribute these archives as a trusted release. On Apple Silicon, test the installer in a temporary directory as follows. Adjust the archive name for other platforms.

```sh
out=dist/local-check
dest=$(mktemp -d)
python3 scripts/install.py "$out/ferry-local-check-darwin-arm64.zip" \
  --signers "$out/allowed_signers" --bin "$dest"
"$dest/ferry" version --json
```

For an official release use `--agent` with the matching private key loaded in a temporary signing agent. The helper uses the public key in `scripts/apt/allowed_signers`. Upload only the six ZIPs, `install.sh`, `SHA256SUMS` and `SHA256SUMS.sig`.

For an independently signed distribution, replace `--test-key` with `--key /absolute/path/to/signing-key` and `local-check` with the reviewed version. Keep the key outside the checkout. Verify the archive contents, notices and digests before sharing them. Distribute the trusted public key separately. The installer uses the OpenSSH namespace `ferry-release` and principal `ferry`. See the [offline install instructions](docs/guide.md#update).
