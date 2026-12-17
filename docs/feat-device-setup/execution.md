# Delivery log

Full-send from the agreed walkthrough. Intent, spec and plan at revision 1 accepted by the coordinator under delegation. Base f0532cc, branch codex/device-setup. Sequential work, initial claim T01. Scoped edits, testing, draft, review requests, expected-head merge and a single release after all stages per maintainer decision B. No deployment onto personal devices. No changes to the agreed Basic gates.

## T01

macOS arm64 Go 1.26.5. Input 08035a589675f3703b06441dcd2cbe06cc702d424e648f48ca4832f1b150f10f (sorted tracked and new Go, module and installer files via git hash-object --stdin-paths and shasum -a256). Passed go mod verify, go mod tidy -diff, gofmt -l, go vet ./..., go build -trimpath, TMPDIR=/tmp FERRY_NETWORK=loopback go test -race -count=1 -timeout 4m ./... including test SSH server, owner-first merge, stale and unsafe approval refusal, probe cleanup and wizard. Strict initial sync first exposed that a loopback peer without a listener could point to a real default port. Removed that assumption, retained key rejection, reran successfully. Claim T02. Real service managers and passwords are outside test fixtures.

## T02

T01 integrated in 8127d6b. macOS arm64 Go 1.26.5, input bd2016de1a0b736415520f8c6813f571bd10b4117b0ee155815e922e043c88c5, same Basic commands and digest as T01 passed including race. The original relay assertion also matched the OS temporary path. Replaced with exact group-key and object-store checks. TestPrivateRelay, TestGatewayQueue and TestTrustAndRevoke passed on isolated loopback. Keep Tailscale and credential-bearing systems out of live tests. Claim T03.

## T03

T02 integrated in a5dee39. macOS arm64 Go 1.26.5, input 70430c78aecb177cfb18272cb0f985a7a6e343fdb466ecb98f11de6e988d2417. Same Basic gates and race suite passed. Tests cover profiles and preservation of excluded copies, independent retention, previews and keep-both across sync, notification thresholds and stale repair plans. Native OS notifications suppressed under loopback. Claim T04.

## T04

T03 integrated in 84aa9da. Combined product snapshot and local review are recorded in review.md. Mac arm64 Go 1.26.5 passed all T01 Basic gates for 6ab79af7b8d12db9ba75a0124d161f7d90a333b035ffa043588ea3a4b16339c0 and for final 2c1d481cb079075f5721492a5efcc0c5d1012ff13dd07046280f6643791909b6. An additional network-isolated Linux arm64 Go 1.26.12 container with vendored modules revealed a client exit-status race in the fixture and contention during approval. After fixes, four repetitions of TestSSHOwnerConnect and TestWizardFirstSync, go vet and the full race suite passed on Linux.

Observed bare executable in a pseudo-terminal with a new private state, empty root, folder checks, group creation, restart, dashboard and exit. Verified redirected help, JSON status and identity. Validated relative documentation links and installer digest. Test-key packaging preflight before Linux fixes built five targets and source. Checked all ZIPs, manifest, notices and isolated arm64 installation. Exclude test artifacts from publication. T04 local integration done. Next action is the draft PR, current-head CI and Codex review, expected-head merge and separately requested single signed release.

## PR 5, review round 1

[PR](https://github.com/kulichevskiy/ferry/pull/5) to main, head 75253be93539aaf884de7cbc111938c67a8383e1. All three CI jobs passed. Codex found two P2 defects, reproduced with failing tests. Returned the PR to draft. Fixed remote listener and data-path preflight before authorizing a peer, plus directory identity binding for planned trust. TestSSHListenerPreflight, TestSSHOwnerConnect and TestTrustPlansBindDirectory cover disabled listeners, wrong ports and directory replacement. Repeated all macOS Basic checks, input 912f6ac2d7a41cce3eecb8a583599314ab3f7904347920d3d3c210d12350a923, and Linux arm64 vet and race suite. Passed. Next action is fresh CI and review on the fix commit.

## PR 5, review round 2

Head 14dfecf7068a49162e35cd902719de7f806e5a4d. Previous findings resolved and all CI jobs passed. Codex raised a new P2 on fallback after an offline relay. Returned the PR to draft. TestTwoRelaysOfflineAndDenied exercises two live loopback relays. The original implementation already tries the next route on an offline response and stops for an actual denial. Retained the implementation and added the regression test. Five Linux race repetitions passed, then full Linux vet and race and all macOS Basic checks passed, input 9e58e4c699904a27e344df79207e20b0e010f6f8271499ceba0d5a792c05a70f. Request fresh CI and review for the test commit.

## PR 5, review round 3

Head e386cf473826d08b157852c6d830189aa4ea6f08. Relay discussion resolved. Linux and Windows passed, macOS was still queued at the time of the next fix. Codex found failed authorization could leave an active forwarding identity. Returned to draft and reproduced the P2 with TestSSHForwardKeyActivation against a disposable SSH server and an isolated home. The fixed test verifies refusal, cleanup, successful activation and cancellation without replacing an active identity. All Basic checks on macOS and Linux vet and race passed on input 5fc9869dbfe0d4c4735c809d232d7a691ae2aca0906adde276bd82009180e122. Require new CI and review on the fix commit.

## PR 5, review round 4

Head 79bd6767ea8eaaa06e7267873ce54765ddc38dee. Key activation discussion resolved. Ubuntu and Windows passed, macOS still queued at rework. Codex found a stale bootstrap address overriding a current signed address during upgrade. Returned to draft. TestMigratedOwnerRouteUsesSignedAddress failed against the former route and passed after the fix, including actual transferred bytes and preservation of an explicit override. Local macOS Basic and Linux arm64 vet and race passed, input 89e48f25a4ea68dfa45440e827cb27497a2459e708fdfdf050cc6d9993751396. Require fresh CI and review.

## PR 5, review round 5

Head 5021495ee368ab309454079f92184da5a91e94ad. Prior discussion resolved and three CI jobs passed. Codex identified another R3 case where a non-owner Tailscale relay had an address in a shared group but no local override. Returned to draft. TestNonOwnerRelayAddress reproduced the missing route and now verifies the signed relay address on both routing paths, a pinned TLS connection, a manual override and disabling the route. macOS Basic and Linux arm64 vet and race passed on input 14af56f1901bf8f7c2211402c4d6594795c4e5c15189e7b8b5bf2ca31a0f296c. Await fresh remote gates.
