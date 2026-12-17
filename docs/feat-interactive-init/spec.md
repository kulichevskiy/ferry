---
revision: 1
status: accepted
accepted_revision: 1
---
# Terminal setup

Accepted by the coordinator under full-send against [intent](intent.md) revision 1.

- R1 (O1, O3). A bare init in a terminal opens an English wizard. Keep flags, JSON and redirected execution noninteractive. Enter accepts defaults, arrows select, Tab completes folders and Ctrl+C cancels. Avoid rendering terminal control characters from paths or peers.
- R2 (O1). Offer the hostname, then the path. Confirm creation, inspect the root and contents without following links and report counts, size, unreadable items, skips and local write access. Provide details and retry. Respect existing root checks.
- R3 (O2). Create or join with SSH or Tailscale. Support deferring network selection. Reuse an existing identity and its transport. Check peer identity, bind approval to reviewed request and key, and offer read-only, read-write or refusal. Show real progress and errors. Keep pending wizard joins paused on disk until a reviewed first plan is applied, even on an empty root. Use existing manifests and signed policies. Keep user service installation opt-in.
- R4 (O3). Preserve scripted paths and older state. Update help, both READMEs and runbooks, then verify the signed release, Homebrew and APT.

Use the current Go CLI and synchronization engine instead of a separate client. Exercise real loopback peers, temporary keys, known file contents, terminal input and negative cases. Test service decisions without installing a real service. The user must verify keys and backups independently.
