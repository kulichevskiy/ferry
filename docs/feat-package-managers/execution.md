# Package delivery

The maintainer authorized production delivery, package repository creation, review, merge and stable publication. The coordinator handled [T01](tickets/T01.md) and [T02](tickets/T02.md) sequentially on 2026-12-17. [Intent](intent.md), [spec](spec.md) and [plan](plan.md) revision 1 control the scope.

[Homebrew PR 1](https://github.com/kulichevskiy/homebrew-tap/pull/1) merged as `3853169` after clean review of `72185b8` and [CI](https://github.com/kulichevskiy/homebrew-tap/actions/runs/50050795745). The [manual refresh](https://github.com/kulichevskiy/homebrew-tap/actions/runs/50051965522) succeeded. A separate local Homebrew prefix installed the public tap with `brew install kulichevskiy/tap/ferry`. The formula test and JSON version check passed for v0.1.1.

Ferry branch `codex/package-managers` starts at `1cb2df4`. The tested input digest is `8607b162cc0879286338cc3631c96d03f431032b04570707f0e294944feb007f` from `git hash-object CONTRIBUTING.md README.md README.ru.md docs/agent-setup.md docs/guide.md docs/guide.ru.md docs/ssh-lab.ru.md scripts/install.sh scripts/package.py .github/workflows/apt.yml .github/workflows/ci.yml scripts/apt/{allowed_signers,build.sh,fetch.sh,sign.sh,test.sh} | shasum -a 256` using Bash.

- Basic on macOS arm64 with Go 1.26.5 passed `go mod verify`, `go mod tidy -diff`, `gofmt -l *.go`, `go vet ./...`, a temporary `go build -trimpath` and `go test -race -count=1 ./...` with isolated state and loopback.
- Ubuntu arm64 passed `bash scripts/apt/test.sh` without root. A separate signed local repository built from v0.1.1 produced both architectures. APT installed the exact released arm64 binary without creating state.
- Checked relative links, pinned script hashes, all six test ZIPs and macOS installation with disposable signatures on arm64 and Intel via Rosetta. Altered installer, signature, manifest and ZIP checks failed safely.

After [local review](review.md), require live CI and clean review on the final head. Verify the merge and deployment through the PR and workflow receipts. Bootstrap on the current release, then check v0.1.2 and package propagation.
