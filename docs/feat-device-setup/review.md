# Review of device setup

Base f0532ccc1a58ae7bb4987c951ee0e832b8115d1e. Local HEAD 84aa9daf863516e95bf657beb739bd05c7524e44 plus the staged integration changes, including new device_help.go. Full product snapshot 7374be3cad1788779b1df99c608dcc79275785074f684b3c4b6ea9d3a15c2b2d (SHA-256 of git diff --cached --binary against base, excluding docs/feat-device-setup). Intent, spec and plan at accepted revision 1. Tickets T01–T04. See execution.md for receipts. The coordinator performed both local passes sequentially. Independence is limited. GitHub review and platform gates remain separate.

## Intent and spec

Local pass. O1/R1–R2 checked against terminal.go, wizard.go, dashboard.go, provision.go and connect.go. Observed real terminal setup, rerun and redirected help. TestSSHOwnerConnect checks a plan invalidated by an edit, actual transferred bytes, role and cleanup. TestUpgradeDeviceBook covers older state. O2/R3 checked against routing.go, invitations.go, forwarding.go and membership.go. TestSSHThreeDeviceFlow verifies owner decisions after offline edits. TestPrivateRelay checks the received file and absence of the private group and content object on the intermediary. O3/R4 checked against profiles.go, review_files.go, attention.go, maintenance.go and folder_tools_test.go including independent retention, exclusions, stale repair plans and actual conflict variants. O4/R5 checked bilingual setup, runbook, help, pins and a disposable installation. The probe checks a temporary round trip. Regular file replication is verified separately.

One integration defect found and fixed before this snapshot (R1, high). A previously initialized user could see an empty device manager after upgrading. The one-time migration in state.go imports active signed memberships. A second load preserves explicit route choices.

## Standards and correctness

Local pass. Reviewed against AGENTS.md, CONTRIBUTING.md and SECURITY.md, focusing on path, membership, SSH and recovery boundaries. Management commands are fixed with JSON input. Device routes stay local. Optional frames use existing TLS identities, with nested TLS for a relay. Tests cover key mismatch, changed inputs, existing roots, denied access, revocation retaining bytes, deletion cancellation and owner recovery.

Two issues fixed during integration (R2, high). An empty plan value could fall through to a legacy direct command. main.go now rejects it and TestManagedProbeAndPlans checks refusal. An existing package could acquire a second binary during setup. provision.go now detects the existing method and refuses mismatches in TestSSHOwnerConnect. No remaining local blockers identified in this snapshot. Native login screens, real service managers, desktop notification delivery and live tailnet behavior are outside loopback evidence. Review of the exact PR head and all platform checks is still required.

## Integration recheck

Same base and local HEAD, product snapshot a512e55ab9682c0374fda2239983a905fc6d32456d91500fb4d63d51ea64d249 using the same diff method. O1/R2 rechecked. Approval concurrent with polling could cause a transient busy response and interrupt setup (medium). The bounded retry in membership.go preserves the pinned identity and request ID and exits on rejection or cancellation. The disposable SSH fixture in connect_test.go and ssh_test.go now drains input and lets the client receive the exit status. Rechecked standards and correctness for this delta, including diagnostic output restricted to interactive and isolated SSH runs. Both local passes stand for this revised snapshot.

## Review round 1 delta

From 75253be93539aaf884de7cbc111938c67a8383e1. Product snapshot f8566e9807e96e4317d93d79d9bddd0d9c0a4714f9555d2d057c65a240116a85 against the same merge base, excluding task records. R2 and R3 pass locally after reproducing both P2 findings. A Tailscale-only listener in connect.go previously allowed an unusable grant. The remote now checks listener state and the caller proves SSH and pinned TLS before handing over a signed membership. A replaced trust directory could pass the former devices.go plan. Local and SSH setup now persist the exact directory identity reviewed. Rechecked path checks, key validation, stale-plan rejection, terminal and agent guidance against project standards. No further local blockers for the delta. Fresh remote review required.

## Review round 2 delta

From 14dfecf7068a49162e35cd902719de7f806e5a4d. Product snapshot 487e0c034274a2d70503c9d3427e2294d0739128f30b568e26947a8bd63ce422 against the same merge base, excluding task records. R3 and the standards pass on the new loopback test. The suspected authorization error did not reproduce. network.go link.recv returns a non-nil ordinary error for the offline frame before the ready-kind check. routing.go openRoute then advances. The test verifies both the selected second relay and an explicit denial from the first using real TLS connections. No production changes in this round.

## Review round 3 delta

From e386cf473826d08b157852c6d830189aa4ea6f08. Product snapshot bc616b290bf1fd503b36a123df50e539c4524e807c3fee55ea052cba9bf7e4e2 against the same merge base, excluding task records. R2 checked for failure, success and repeat provisioning in provision.go. Previously a failed SSH request could interrupt an existing connection by leaving a new active identity. The private key now stays in a private staging directory until the remote command succeeds. Local activation uses exclusive links, private key last. Reviewed staged cleanup, cancellation, permissions and isolated fixtures against project standards. Local passes complete, remote gates outstanding.

## Review round 4 delta

From 79bd6767ea8eaaa06e7267873ce54765ddc38dee. Product snapshot 7fc946108e562b4e86fdcc876871ca49c0f2b79b5d311aee07719cbdc4251460 against the same merge base, excluding task records. R3 and the standards pass for the migration correction. The P2 in manage.go concerned a bootstrap address overriding signed changes on upgrade. The automatic address is now a separate local field and keeps the current signed group route and explicit user overrides ahead of inferred routes. Reviewed disabled routes, relay discovery, explicit preferences and the migrated loopback transfer. No signed or wire format changes.

## Review round 5 delta

From 5021495ee368ab309454079f92184da5a91e94ad. Product snapshot afed51d76606df6a7f7eb4223e43477834bc2c43a94ddde4f212b13c9b9db5ad against the same merge base, excluding task records. R3 rechecked for non-owner relays. routing.go now searches active signed memberships for an automatic Tailscale endpoint and includes the resolved address when tracking waiting connections. Verified both halves of the relay use this lookup, with an explicit override and opt-out retaining priority. The standards pass confirmed that no signed address is passed to OpenSSH. No persisted state changes in this round.
