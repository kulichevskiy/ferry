# Delivery log

Full-send from the agreed walkthrough. Intent, spec and plan at revision 1 accepted by the coordinator under delegation. Base f0532cc, branch codex/device-setup. Sequential work, initial claim T01. Scoped edits, testing, draft, review requests, expected-head merge and a single release after all stages per maintainer decision B. No deployment onto personal devices. No changes to the agreed Basic gates.

## T01

macOS arm64 Go 1.26.5. Input 08035a589675f3703b06441dcd2cbe06cc702d424e648f48ca4832f1b150f10f (sorted tracked and new Go, module and installer files via git hash-object --stdin-paths and shasum -a256). Passed go mod verify, go mod tidy -diff, gofmt -l, go vet ./..., go build -trimpath, TMPDIR=/tmp FERRY_NETWORK=loopback go test -race -count=1 -timeout 4m ./... including test SSH server, owner-first merge, stale and unsafe approval refusal, probe cleanup and wizard. Strict initial sync first exposed that a loopback peer without a listener could point to a real default port. Removed that assumption, retained key rejection, reran successfully. Claim T02. Real service managers and passwords are outside test fixtures.
