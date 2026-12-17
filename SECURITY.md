# Security and privacy

## Report a security issue

Use [Report a vulnerability](https://github.com/kulichevskiy/ferry/security/advisories/new) to contact the maintainer privately through GitHub. Include the affected commit or build, OS, expected behavior, observed impact and a minimal reproduction with synthetic files. If the private form is unavailable, open a public issue asking for a private contact channel and omit all details of the vulnerability.

Keep exploit details, real notes, file listings, device identities, addresses and raw diagnostics out of public issues. Never send a device key file, recovery export, state database or object store. See [GitHub's private reporting guide](https://docs.github.com/en/code-security/how-tos/report-and-fix-vulnerabilities/report-privately).

## Trust model

Ferry is experimental. The current development branch is the target for security fixes. There is no independent security audit or commitment to backport patches to older revisions.

- In Tailscale mode, limit network access to trusted Tailscale nodes. Ferry obtains peer addresses through the local Tailscale client and binds its TCP listener to a tailnet address. A reachable node may attempt enrollment. Avoid exposing the service publicly.
- In SSH mode Ferry listens on IPv4 loopback only. Local processes and users allowed to forward ports through SSH can reach that socket and request access. Use [restricted forwarding](https://man.openbsd.org/sshd_config#PermitOpen) and trusted SSH settings outside shared roots. Protect the SSH login separately. An unrestricted remote shell under the owner's account can access the owner's files and state regardless of Ferry roles.
- SSH destinations come from the local join, recovery or `ssh_peers` configuration. The client uses [OpenSSH forwarding](https://man.openbsd.org/ssh#W), requires a trusted host key and keeps Ferry's own identity checks inside the tunnel. Verify the SSH host key before the first connection. The loopback source provides no proof of the caller's identity.
- Ferry uses TLS 1.3 with Ed25519 device keys. Initial enrollment relies on selecting the intended Tailscale or SSH host. Compare **both public keys** over a separate trusted channel before sharing data. A display name alone cannot authenticate a device.
- The owner signs group policy. Members exchange signed revisions. A writer can change or delete shared content. A reader can copy or relay content it receives. Deletion thresholds and ignore patterns help with mistakes. They cannot isolate secrets from a malicious member.
- Revocation takes effect as devices learn the new policy. Existing copies, backups and offline peers require separate handling. If a device is lost, also restrict its Tailscale or SSH access and protect affected credentials.
- Local files, content objects, logs and keys are stored on disk without application-level encryption. Protect the OS account, disk, state directory, control socket and backups. Access to the owner's state can grant control over groups. A recovery export conveys owner authority.
- Treat files from peers as untrusted input. Review executable content, Obsidian plugins and agent instructions before use. Keep tools with different privileges in separate accounts and groups. Never give an editing agent access to the owner's state.
- Keep independent, tested backups. A synchronized deletion, corrupted edit or compromised endpoint can affect multiple copies. Verify signed archives against an independently trusted key before installation.

For ordinary setup and recovery steps see the [user guide](docs/guide.md).
