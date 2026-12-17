---
revision: 1
status: accepted
accepted_revision: 1
---
# Signed release and setup

Derived from [intent revision 1](intent.md). The coordinator accepted this revision under full-send to reuse the existing release key, platforms and CLI.

- R1 (O1). Both READMEs lead to the bilingual manual and agent runbook. Pin v0.1.1. On macOS and Linux check the installer digest before execution, verify the signed manifest and check the archive. Stop on failure. Windows x64 checks the ZIP against the release notes before extraction. A ZIP cannot contain a guide with its own final digest.
- R2 (O2). Show identity verification, approval and preview before first sync. Use separate roots and state, one trusted owner with a readable copy and two outbound SSH clients. Compare note and image bytes across all three, send a reply back, check an idle pass and observe automatic delivery. A direct route between clients is optional.
- R3 (O3). Include the guides and walkthrough in each ZIP. Publish five binaries, source, installers, checksums, signature and signer at the verified merge. Provide numbered human steps and a copyable agent prompt. Check the latest tag, anonymous downloads, signature and installed version.

Use temporary state and a loopback SSH server in place of real devices. Test altered inputs against a known good installation. No CLI, state or migration changes. The release host must be available for online setup. Offline users can transfer the verified files.
