# Prebuilt release delivery

On 2026-12-17 the maintainer requested full-send on the existing documentation changes and explicitly requested a new public release. The coordinator owns T01 sequentially on `codex/prebuilt-install` from `245aad30bd8f07fe9b4267048ba33e6e7cfc1288`. [Intent](intent.md), [spec](spec.md) and [plan](plan.md) revision 1 capture the requirements and delegated decisions. Use v0.1.1 and the existing release signer. Scope includes a draft PR, CI, Codex review per head, scoped fixes, guarded merge and publication after verification. Real user folders and services are outside scope.

## Local verification

The checked snapshot is `203dc8f83d4ffa9aadf1963c6ed73faabfd4f2e33af69263cb6ebfb6d579efdc`, computed by `git hash-object CONTRIBUTING.md README.md README.ru.md docs/agent-setup.md docs/guide.md docs/guide.ru.md docs/ssh-lab.ru.md scripts/install.sh scripts/package.py | shasum -a 256`. The following checks passed on macOS with Go 1.26.5 and OpenSSH 10.2p1.

- [Basic profile](../sdlc/project.md) with `go mod verify`, `go mod tidy -diff`, `gofmt -l *.go`, `go vet ./...`, `go build -trimpath` to a temporary path and `go test -race -count=1 ./...`. Tests used isolated state and `FERRY_NETWORK=loopback`.
- `sh -n scripts/install.sh`, guide links and installer digest. Bash and Zsh rejected a substituted download. A temporary copy of `python3 scripts/package.py v0.1.1 --test-key` produced the five targets and source. Checked the ZIP inventories, matching guides, version and protocol. A disposable signer exercised the release installer offline on ARM and Intel via Rosetta, including bad signature, changed manifest, corrupted ZIP, explicit upgrade and preservation of the old executable on failure.
- A temporary `TestDocSSH` harness used the repository's `testSSH` server and three CLI processes. Following the [walkthrough](https://github.com/kulichevskiy/ferry/blob/v0.3.0/docs/ssh-lab.ru.md) produced byte-identical Markdown and PNG copies, a reply, zero transfers on repeat and automatic delivery of two more notes. A separate CLI run exercised help, the initial populated plan, read-only access, revocation and a second group. Native Windows and Linux installation and physical customer hosts were outside the local run.

The [local review](review.md) covers the integrated snapshot. The PR linked to this branch supplies the live check and review receipts. Next, require all three CI jobs and clean Codex review on the final head. Verify the merge and main CI before publishing and testing the signed downloads.
