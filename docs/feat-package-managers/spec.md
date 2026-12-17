---
revision: 1
status: accepted
accepted_revision: 1
---
# Stable package channels

Derived from [intent revision 1](intent.md). The coordinator accepted this design under delegated authority.

- R1 (O1, O2). A separate Homebrew tap publishes four platform URLs and verified SHA-256 values. A scheduled pull with a temporary token avoids a persistent cross-repository credential. The tap checks every 15 minutes, subject to GitHub scheduling. A manual run can reconcile immediately.
- R2 (O1, O2). A release publication triggers a signed APT repository for amd64 and arm64 on Pages. Manual retries also target the latest stable version. Verify the SSH signature and archive hashes before packaging. Isolate the APT key and scope trust to one Deb822 source. Modified indexes and binaries must fail verification.
- R3 (O3). Both READMEs and the runbook cover package installation, links to fallback binaries and first sync. Guides explain upgrades and service paths. Verify the signed package bytes against releases. Keep version lag visible and require matching versions before setup.

The CLI, state schema and transport remain compatible. Older APT versions can use the manual installer. Delayed jobs may temporarily leave the two managers at different versions.
