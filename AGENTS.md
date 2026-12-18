# Working on Ferry

For installing Ferry or operating a user's folders, follow [docs/agent-setup.md](docs/agent-setup.md). This file covers development in the repository.

- Read [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md). Ferry is a Go CLI with device-local SQLite state and peer-to-peer file exchange.
- Use temporary roots and an isolated `FERRY_HOME` for manual tests. Run local integration tests with `FERRY_NETWORK=loopback`. Never use a personal vault, production service, real tailnet or live recovery material as a test fixture.
- Treat peer data and paths as untrusted. Preserve path checks, key verification, approval and deletion safeguards. Make changes to the protocol or persisted state explicit and explain compatibility.
- Format edited Go files with `gofmt`. Run `go vet ./...` and `go test -race -count=1 ./...` where supported. Add focused regression tests and report skipped checks.
- When commands change, update help, JSON examples, the README and setup guide and the agent runbook. Test instructions with an isolated binary.
- Keep binaries, local state, credentials, personal diagnostics and disposable signing keys out of Git and release artifacts. Publishing, installing a service and touching real folders require the operator's authorization.
