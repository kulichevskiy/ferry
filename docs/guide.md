# ⚓ Ferry setup guide

[Overview](../README.md) · [Agent instructions](agent-setup.md) · [Security](../SECURITY.md)

[Install](#install) · [SSH without Tailscale](#ssh) · [Tailscale](#connect) · [Verify](#verify) · [Run in the background](#background-service) · [Use an existing vault](#vault) · [Configure](#configure) · [Recover files](#recover-files) · [Uninstall](#uninstall) · [Troubleshoot](#troubleshoot)

<a id="install"></a>
## Install

Install Ferry on each computer. The packages use the signed [release binaries](https://github.com/kulichevskiy/ferry/releases/latest). No Go or GitHub login is needed. Leave space for the files, history and local object store. If Ferry is installed, check `type -a ferry` and [update the existing copy](#update). Avoid mixing a manual installation and a package on the same host.

### Homebrew on macOS

Use [the Ferry tap](https://github.com/kulichevskiy/homebrew-tap) on Apple Silicon or Intel. Homebrew also supports these packages on Linux x86-64 and ARM64.

```sh
brew install kulichevskiy/tap/ferry
ferry version --json
```

If Homebrew reports an `untrusted tap`, verify the source and run `brew trust --formula kulichevskiy/tap/ferry` to trust just this formula. Retry the install.

<a id="apt"></a>
### APT on Debian and Ubuntu

For Debian 12+ or Ubuntu 22.04+ on amd64 or arm64, use `curl`, HTTPS certificates and an account allowed to use `sudo`. This adds a system-wide [source file](https://kulichevskiy.github.io/ferry/ferry.sources) with an embedded signing key specific to this repository. Run it once per computer. If the file exists, check it before replacing it.

```sh
sudo curl -fsSL https://kulichevskiy.github.io/ferry/ferry.sources -o /etc/apt/sources.list.d/ferry.sources && sudo apt update && sudo apt install ferry
```

Check `apt-cache policy ferry` for `https://kulichevskiy.github.io/ferry` and run `ferry version --json`. The APT key fingerprint is `ABEB785281474B2CD0BAA40178D9E67D1F74369E`. Users who verify it separately can inspect the key block in the source file with `gpg --show-keys --fingerprint` before granting system access. Stop if APT reports a signature error.

<a id="wizard"></a>
### Set up from the laptop

1. Install Ferry on the laptop, then run `ferry` as the owner of the files. Use the same release on each device. If a service is already running, update it along with the CLI. Keep your existing state and device key. Never initialize two owners for the same folder.
2. Choose a device name and a folder. Tab completes paths. Check the file count and permissions. Back up existing files separately. Choose **No, start a new sync**, **Connect a device** and a group name. The default name comes from your folder. Review suggested exclusions for Obsidian, code or photos.
3. Choose an SSH alias or enter `user@host` for a Unix server. The laptop remains the owner. Verify the SSH host key through a trusted channel. Select Homebrew, APT or the signed user binary if installation is needed. APT adds a system source and requires administrative access. The wizard asks separately before creating a forwarding key or enabling Linux linger for operation after logout. Credentials stay with OpenSSH.
4. Review the remote profile and automatic sync settings. A matching user service can be started on both sides. If you choose manual operation, run `ferry run` on the server in a separate terminal. Leave that process running. For a server already using Tailscale, authorize the SSH loopback listener there with `ferry device alternate on` and check `ferry device`. Wait for `alternate_listener` to show a loopback address. Leave **Allow relay** off unless you want this host to forward encrypted traffic between other devices. Direct SSH sync works either way.
5. Check both device keys against `ferry identity` on their respective machines. Use **Customize settings** to change the destination, future base, setup permissions or role. Default access is read and write. Use an empty folder for read-only access. Review uploads, downloads and conflicts before connecting. For a populated remote folder verify independent backups and confirm the merge. A changed plan requires another review.
6. Select the optional round-trip check or use `ferry test GROUP --peer NAME`. This writes reserved temporary files on two writable roots and checks the edited reply. For actual replica and watcher checks follow [Verify](#verify). Run `ferry` again to manage devices, see pending requests and resume an interrupted connection.

For direct Tailscale, choose a visible node and wait for its request. Run `ferry` on the other device, select **Join an existing sync**, choose Tailscale and enter the owner and group name. Compare keys and request ID on both devices, grant access and check the first plan. On an existing SSH owner use **Manage devices** to enable the secondary listener if needed. SSH-only clients can choose **Join through an existing member** and supply the independently verified group owner key. The server queues the request until the owner approves. Reopen **Review access or resume setup** after approval. Keep the joining service stopped during that review.

Use **Manage devices** for routes, access, per-device base folders and trust. **Ask** requires local approval. A trusted base can receive new direct subfolders only. Review existing folders separately. Selecting a known offline device queues a share. A writable storage member can exchange files without the owner. For a private group, enable relay hosting on the intermediary and relay use on both clients. Both must already share an active group with the intermediary. Only grant the private group to the two endpoints. Select **Connection preference** on each. Relay requires both online. No relay payload is saved on the intermediary. A server explicitly added to a group keeps a readable copy.

**Folder settings** controls exclusions and local retention (30 days by default, or `forever`). Inspect excluded files before sharing. Only enable trusted plugins. **Check Ferry** shows attention events and repair plans. User sessions can show desktop alerts. Headless systems can use `ferry events --json`. Use `ferry --help` and `ferry help connect` for scripts. The following manual instructions include the traditional workflow where the joining computer can reach the owner.

<a id="three-devices"></a>
### Connect a third computer through a server

If both computers can reach the same SSH server, the first can keep control of the group. These steps give the server a readable copy.

1. On the first computer, [connect the server](#wizard) and verify both directions. Use `ferry status` to check its device name. These examples use `storage` for the server and `notes` for the group.
2. On the third computer, verify SSH access to the server. Run Ferry, select an empty folder and choose **Join through an existing member**. Enter the server address and group name. Verify the owner's full public key and the server identity. Keep the service stopped during review.
3. On the owner, run `ferry sync notes --require storage`. Open **Review access or resume setup**, match the request ID, key and device name, then approve the intended role. Sync with the server again.
4. On the third computer, resume setup and review the plan before the first sync. Check a note and an image [in both directions](#verify). For manual tests, sync the sending computer with the server first, then sync the receiver.

<a id="direct"></a>
### Direct download for macOS and Linux


Use the same commands on Apple Silicon, Intel Macs and Linux x86-64 or ARM64. You need `curl`, `unzip`, `ssh-keygen -Y verify` and either `shasum` or `sha256sum`. The block checks the installer against the SHA-256 below before running it. The installer verifies the OpenSSH signature on `SHA256SUMS` and checks the archive for your platform.

```sh
(
  set -eu
  work=$(mktemp -d "${TMPDIR:-/tmp}/ferry-install.XXXXXXXX")
  trap 'rm -f "$work/install.sh" && rmdir "$work"' EXIT
  cd "$work"
  curl -q --proto '=https' --proto-redir '=https' -fsSL \
    https://github.com/kulichevskiy/ferry/releases/download/v0.4.0/install.sh -o install.sh
  hash=d545d335336f5393f8dd6428529229790f63745af7b2efe5774bf0e4e912f57c
  if command -v sha256sum >/dev/null; then
    printf '%s  install.sh\n' "$hash" | sha256sum -c -
  else
    printf '%s  install.sh\n' "$hash" | shasum -a 256 -c -
  fi
  sh install.sh
)
```

Continue only after a successful install. Expect `v0.4.0` and `ferry/1`. The installer leaves services and shell profiles alone. Add the first line to your shell profile if needed in new terminals.

```sh
export PATH="$HOME/.local/bin:$PATH"
command -v ferry
ferry version --json
ferry help start
```

<a id="windows"></a>
### Windows x64 · PowerShell

Download the [Windows ZIP](https://github.com/kulichevskiy/ferry/releases/download/v0.4.0/ferry-v0.4.0-windows-amd64.zip). Copy the **Windows ZIP SHA-256** from the [release notes](https://github.com/kulichevskiy/ferry/releases/tag/v0.4.0). Open PowerShell in the download directory and paste the hash when prompted. The check runs before extraction. PATH changes apply to this session.

```powershell
& {
  $ErrorActionPreference = 'Stop'
  $zip = "ferry-v0.4.0-windows-amd64.zip"
  $hash = (Read-Host "Windows ZIP SHA-256 from the Ferry v0.4.0 release page").Trim()
  if ((Get-FileHash $zip -Algorithm SHA256).Hash -ne $hash) { throw "Checksum mismatch" }
  $bin = Join-Path $HOME "Ferry-v0.4.0"
  if (Test-Path $bin) { throw "Choose a new directory" }
  Expand-Archive -LiteralPath $zip -DestinationPath $bin
  $env:Path = "$bin;$env:Path"
  & "$bin\ferry.exe" version --json
}
```

Use a Windows version with Unix domain sockets. Add the installation directory to your user PATH for subsequent sessions. Start in the foreground. In later examples use paths like `"$HOME\FerryDemo"` and check `$LASTEXITCODE` after native commands.

### Next steps

Choose [SSH](#ssh) or [Tailscale](#connect). For [offline installation](#update) use the same release files. To build Ferry yourself, see [development setup](../CONTRIBUTING.md#local-development).

<a id="ssh"></a>
## Connect over SSH without Tailscale

Choose this setup **instead of the Tailscale walkthrough**. Install the same SSH-capable Ferry build on both machines. Only B needs to be able to SSH to A. One connection transfers files in both directions. The choice of transport applies to all groups in one `FERRY_HOME`. Old configs default to `tailscale`.

### Prepare SSH

- A runs an SSH server and `ferry run`. Its SSH account must allow [local TCP forwarding](https://man.openbsd.org/sshd_config#AllowTcpForwarding) to `127.0.0.1:7417`. Restrict the forwarding destination with `PermitOpen` where appropriate. Leave the Ferry port closed to the network. Only SSH needs to be reachable.
- B uses the [OpenSSH client](https://man.openbsd.org/ssh#W) in its PATH. Verify the SSH host key independently and provision it in `known_hosts` for the account running Ferry. Set up noninteractive login using a key or agent available to that account, including after logout or restart. Ferry uses [BatchMode](https://man.openbsd.org/ssh_config#BatchMode) and [strict host key checking](https://man.openbsd.org/ssh_config#StrictHostKeyChecking). It never asks for a password or accepts an unknown host automatically.
- Put the SSH login details on B in `~/.ssh/config`. Keep SSH keys and config outside synced folders. Substitute your actual values in this example. For a service you may set `ssh_config` in Ferry's `config.yaml` to an absolute path to a trusted OpenSSH config file (`ssh -F`).

```sshconfig
Host ferry-owner
    HostName server.example.org
    User sync
    Port 22
    IdentityFile ~/.ssh/id_ed25519
    IdentitiesOnly yes
```

Use `--owner ferry-owner` or `--owner sync@server.example.org`. An optional suffix such as `ferry-owner:7500` selects the **remote Ferry port**. Its default is the initiating device's configured Ferry port. Set the **SSH port** with `Port` in the OpenSSH config. Use an alias for an IPv6 address.

### Connect the first two devices

**1. On A**, start the owner and leave the terminal open.

```sh
ferry init --name writer --transport ssh
ferry identity --json
ferry add notes "$HOME/FerryDemo" --profile obsidian-agent
ferry run
```

**2. On B**, request access with an empty test folder. Compare `owner_key` with A's `identity.key`. If the request was queued, restore SSH and retry with `ferry sync notes --dry-run --json`. Compare the key in `ferry peers --json` with A’s key before approval.

```sh
ferry init --name worker --transport ssh
ferry identity --json
ferry join notes "$HOME/NotesCopy" --owner ferry-owner --json
```

**3. On A**, open another terminal and compare the request ID, device name and full `Key` with B's results over a trusted channel. SSH requests have an empty `Address` because the connection comes from the local SSH server. Approve only a verified request. Substitute `--read-only` for a reader.

```sh
ferry requests --json
ferry approve notes REQUEST_ID --read-write
```

**4. On B**, review the plan before syncing. For an existing folder back up both sides and use [the populated folder instructions](#connect) with `--apply-plan PLAN_ID`. For an empty test folder continue as follows.

```sh
ferry sync notes --dry-run --json
ferry status notes --json
```

Match the group `id` against `ferry status notes --json` on A. If the ID and plan look right, sync and leave the terminal open.

```sh
ferry sync notes --require writer --timeout 5m --json
ferry run
```

Run `ferry doctor --json` on both sides. Expect `"transport":"ssh"` and a local listener such as `"listening":"127.0.0.1:7417"`. `loopback` indicates the special test environment, independently of the SSH listener. `ferry peers --json` probes locally configured SSH destinations. It cannot discover other hosts.

**5. Check delivery from B** with `ferry sync notes --require writer --timeout 30s --json` after edits on either side. B's watcher sends local edits automatically and polls about every 30 seconds for changes on A. Without a return route, A shows `worker` in `inbound_only`. Running `sync` on A alone then exits 3 when no peer can be contacted. Use the same command on B for both directions in the [file check](#verify).

### Existing groups and additional routes

To switch an existing pair, finish any pending join, back up the state and folders and stop both daemons. Preserve the existing device names, keys, groups and other settings. Set `transport: ssh` on both sides in `config.yaml`. On B add a mapping for A's Ferry name. A new SSH join already remembers this destination locally. Restart both and verify a strict sync from B. Do not repeat `init`, `add` or `join`.

```yaml
transport: ssh
ssh_peers:
  writer: ferry-owner
```

To let A initiate too, give A its own verified SSH route to B and add `worker: ferry-worker` under `ssh_peers` on A. Use the same pattern for direct connections to other devices. Local mappings override the saved SSH target. A peer can relay revisions even when no direct route exists between two other members. `--all` requires a working outbound route to every other member. For recovery use the survivor's SSH alias with `--peer`.

<a id="connect"></a>
## Connect two devices using Tailscale

Install [Tailscale](https://tailscale.com/download) on each computer, sign in and confirm they can see one another. Keep the local Tailscale service running. Ferry uses its local API. The [Tailscale CLI](https://tailscale.com/docs/reference/tailscale-cli) is useful for diagnostics. Allow TCP **7417** between the intended devices in both directions in your tailnet policy and host firewalls. Keep it private. There is no need to forward a router port. If you choose a different port, use it consistently on both hosts.

Run on each machine. Replace `PEER_HOST` with the other machine's Tailscale hostname or IP. Ping tests reachability. The actual Ferry sync below tests the application port.

```sh
tailscale status
tailscale ip -4
tailscale ping PEER_HOST
```

The walkthrough uses two new directories. Substitute your own values consistently, including in later commands. Open two terminals per machine so one can keep `ferry run` active. All Ferry commands below run on the indicated machine.

| Setting | A · owner | B · peer |
| --- | --- | --- |
| Example Tailscale hostname | `laptop` | `studio` |
| Ferry name (`--name`) | `writer` | `worker` |
| Group | `notes` | `notes` |
| Local folder | `~/FerryDemo` | `~/NotesCopy` |

**Three names matter.** `--owner laptop` selects a Tailscale host, `--require writer` selects a Ferry device, and `notes` identifies a group. Use unique Ferry names. The same group has its own path on each device. The owner manages permissions and shared exclusions. Approved members can exchange changes while the owner is offline.

Run `init` **once per device**. Existing users should first check `ferry identity` and `ferry status`, then skip steps already completed. Both `add` and `join` create missing directories. Check spelling and mounted disks first. Use `add` only on the owner. Running `add` twice makes independent groups even if the labels match.

### 1. A creates the group

```sh
ferry init --name writer --port 7417
ferry identity --json
ferry add notes "$HOME/FerryDemo" --profile obsidian-agent
ferry run
```

`obsidian-agent` excludes all of `.obsidian/` for this group. Omit the profile if you want to share other Obsidian settings and plugins. Review the [default exclusions](#configure) first. Leave `run` open. In a second terminal on A run `ferry doctor --json` and check that `listening` contains a tailnet address and port.

### 2. B requests access

Replace `laptop` with A's actual name from `tailscale status`, MagicDNS name or Tailscale IP. Use `HOST:PORT` if needed. Keep B's background process stopped until the first sync is reviewed. An existing daemon can start syncing an empty folder automatically after approval.

```sh
ferry init --name worker --port 7417
ferry identity --json
ferry join notes "$HOME/NotesCopy" --owner laptop --json
```

Save the returned `request` ID. Compare `owner_key` with `key` from `ferry identity --json` on A over an independently trusted channel. If `queued: true` appears, fix connectivity and use `ferry sync notes --dry-run --json` on B to retry the existing request. Expect code 5 until approved. Once connectivity is restored, compare the key for A in `ferry peers --json` with A's `identity` before approval. Check the trusted owner's key in B's member list after preview before applying.

### 3. A verifies B and grants a role

```sh
ferry requests --json
```

Find the request under `requests.notes`. Compare its `Key` against B's `identity` output, and verify `Address` and `Name`. Stop on any mismatch. Replace `REQUEST_ID` with the matching ID. To edit from both devices, grant read-write access.

```sh
ferry approve notes REQUEST_ID --read-write
```

For a reader use `ferry approve notes REQUEST_ID --read-only` instead. A reader can receive and relay signed changes. Its own edits are backed up locally and may be replaced or removed during sync. Use OS permissions as well if a process must be prevented from writing.

### 4. B previews and applies the first exchange

```sh
ferry sync notes --dry-run --timeout 5m --json
ferry status notes --json
```

Check the group `id` on both sides, the expected roles and the preview. For example, with two files on A and an empty B, the counts might look like this.

```json
{"plan":"0123456789abcdef0123","send":0,"receive":2,"unchanged":0,"backup":0,"conflicts":0}
```

Counts are from B's perspective. `backup` counts local differences on a reader. `conflicts` flags differing content at the same path on a writer. A preview compares one peer and can store objects and update membership metadata. It does not publish B's edits. It gives totals only. Inspect the folders separately if paths matter.

**If B is empty**, run the following.

```sh
ferry sync notes --require writer --timeout 5m --json
```

**If B already has files**, check both backups first and substitute the actual `plan` from the fresh preview. Choose only one of these two sync commands.

```sh
ferry sync notes --apply-plan PLAN_ID --require writer --timeout 5m --json
```

A changed plan requires another review. The plan check protects the initial merge of a populated joining folder only. Once the first sync completes, subsequent syncs operate directly. Reconcile any conflicts before continuing. On B start the listener and watcher.

```sh
ferry run
```

<a id="verify"></a>
## Check that it works

Use a second terminal on a device with outbound routes. If SSH access is limited to the owner, run the check on B and replace `--all` with `--require writer`. **`sync` exchanges real changes.** For inspection alone start with `status` and `doctor`.

```sh
ferry status notes
ferry doctor --json
ferry sync notes --all --timeout 30s --json
```

- `status` shows local state and previous contacts. `ready` alone cannot prove current connectivity. `status` with no group lists every local folder.
- With both daemons running, look for the Tailscale address or SSH loopback address in `listening`, `loopback: false`, no `listener_error` or `watcher_error` and an empty `folders` map in `doctor`. `stored_bytes` measures local object storage.
- A healthy strict sync exits 0, with `status` equal to `synced`, all expected remote names in `synced`, empty `offline`, no `conflicts`, `pending: null` and `quarantined: 0`. Also check `warnings`, `last_error` and deletion `requests` in `ferry status notes --json`. `sent` and `received` count transferred content objects. Zero is normal when up to date.

### Prove that files arrive

Use only the disposable directories from the example. On **A** use a free terminal and a small, non-sensitive image. Replace the sample path before running the commands. These Unix commands create a fresh subdirectory and print its name.

```sh
cd "$HOME/FerryDemo" || exit 1
demo=$(mktemp -d ferry-test.XXXXXXXX) || exit 1
echo "$demo"
cp "/path/to/sample.png" "$demo/picture.png" &&
  printf '# Ferry\n\n![Example](picture.png)\n' > "$demo/hello.md"
shasum -a 256 "$demo/hello.md" "$demo/picture.png"
```

On **B**, set `demo` to the printed directory name. Check the link and compare both hashes. On Linux you can substitute `sha256sum` for `shasum -a 256`. For a read-only B, stop after checking the hashes.

```sh
cd "$HOME/NotesCopy" || exit 1
demo="PASTE_DIRECTORY_NAME"
ferry sync notes --require writer --timeout 30s --json
shasum -a 256 "$demo/hello.md" "$demo/picture.png"
```

For read-write B, create a reply on **B**, then check the result on **A** in the terminal where `demo` was set.

```sh
# B
(set -C; printf 'Reply from B\n' > "$demo/reply.md")
ferry sync notes --require writer --timeout 30s --json
```

```sh
# A
cat "$demo/reply.md"
```

`Reply from B` confirms the return path. To test automatic delivery separately, edit a test note, save and wait for the other copy to change without running `sync`. The watcher normally waits 500 ms after file events. A full scan runs every 15 minutes. Network speed, file size and sleeping devices affect delivery.

### Automation and exit codes

Use `--json` on individual commands and read the exit code before piping output through other tools. For example, on B require A before an agent reads the folder and again after it writes.

```sh
ferry sync notes --require writer --timeout 30s --json
echo "$?"
```

| Code | Meaning for `sync` |
| --- | --- |
| 0 | Exchange succeeded or the requested preview was returned. Check which. |
| 1 | Local I/O, storage or transfer failure. Inspect `error` and `errors`. |
| 2 | Invalid options, group or required peer name. |
| 3 | No successful peer exchange, including a group with no other member. |
| 4 | Some peers replied but a required peer was unavailable. |
| 5 | Pending approval, initial plan, pause, deletion, conflict or quarantine. |
| 6 | Access denied. Check identity and membership with the owner. |

A plain `sync notes` can succeed with offline members. Choose `--all` or `--require NAME` for a stricter check. Neither guarantees simultaneous snapshots or rolls back files already transferred on a failed pass. The default timeout is 5 minutes for initial sync and 30 seconds later. `members` and `last_contact` are keyed by public device key, with Unix seconds for timestamps. Empty collections may be `null`.

<a id="background-service"></a>
## Background service

After verification, stop each foreground process with Ctrl+C. On **each device** use the permanent binary under the intended account with the same `FERRY_HOME` used at setup.

```sh
ferry service install
ferry service start
ferry doctor --json
```

Install once. Wait for `listening` on both sides, then repeat the [delivery check](#verify) with the same options. CLI commands use the daemon's local control socket while it runs. Without it, one-shot commands remain available but the device cannot accept incoming connections.

| Platform | Service and checks |
| --- | --- |
| macOS | The user LaunchAgent `~/Library/LaunchAgents/org.ferry.sync.plist` starts Ferry when you sign in after a restart. Use `launchctl print "gui/$(id -u)/org.ferry.sync"` in a logged-in GUI session. Verify macOS folder permissions, especially Desktop and Documents. |
| Linux | User systemd unit `~/.config/systemd/user/ferry.service`. Use `systemctl --user status ferry.service` and `journalctl --user -u ferry.service -n 50`. Running after logout requires an active user manager. |
| Windows | Administrator privileges for service management. Verify `Get-Service Ferry`. Grant `NT SERVICE\Ferry` access to the executable, state, selected folders and local Tailscale. Check ACLs before starting. Use foreground mode if these requirements cannot be met. |

Use `ferry service stop` to stop all local groups and `ferry service start` to run again. To remove autostart, stop the service then run `ferry service uninstall`. This keeps the binary, working files, keys and history. For a single group use `ferry pause notes` and later `ferry resume notes`.

<a id="vault"></a>
## Connect an existing vault

For SSH, substitute the owner's SSH alias in the join command and use [SSH key and route checks](#ssh). The backup, profile and plan steps are the same.

1. Close editors on both machines. Make dated, independent backups outside all shared roots and verify that you can open a note and attachment from each. Stop other sync tools for this folder. Make sure cloud placeholders are fully downloaded.
2. Select the directory containing the notes and attachments. Inspect hidden files. Decide whether the peer may see everything in it. For limited access, share a dedicated folder only. Prepare `.ferryignore` on A before `add`. Keep links relative and attachments inside the root.
3. Reuse the identities from the demo. Use a new group such as `vault`. Keep A running. To ensure a manual preview, stop B's daemon first. A service stop temporarily affects all its groups. An empty destination on B is simplest.

```sh
# A
ferry add vault "$HOME/My Vault" --profile obsidian-agent
ferry ignore explain vault .obsidian/plugins/example/main.js
ferry status vault
```

```sh
# B
ferry join vault "$HOME/Work/Notes" --owner laptop --json
```

4. Repeat [key verification and approval](#connect) for `vault`. On B run `ferry sync vault --dry-run --json`. Review the counts. With two populated writable roots, files unique to each side can travel both ways, identical content is reused and different versions can produce conflict copies. Even a reader can lose its local working changes. If uncertain, keep both backups and stop before applying.
5. On B run `ferry sync vault --require writer --timeout 5m --json` for an empty root, adding `--apply-plan PLAN_ID` for an approved populated root. Start the daemon again. Check `ferry sync vault --all --timeout 5m --json`, compare representative file hashes and inspect warnings on both sides. Open the destination as a folder in Obsidian. With the profile enabled, each device keeps its own workspace, settings and plugins.

For a third device, repeat the B steps with a new name and the original owner. For another independent folder repeat `add` and `join` with a different group name. The local path is stored in SQLite. Avoid nested or overlapping groups. There is currently no CLI command to move, forget or repoint a group. Keep the original root in place. A migration to new paths needs a separate group and fresh verification.

<a id="configure"></a>
## Configuration and exclusions

Ferry keeps the device key, group recovery material, `config.yaml`, SQLite database, SHA-256 objects and `activity.log` in `~/.ferry`. Keep it private (Unix mode `0700`) and outside all groups. Objects and keys are stored in plaintext on disk. A separate state directory can be selected **before init** with `export FERRY_HOME="$HOME/.ferry-work"` or `$env:FERRY_HOME = "$HOME\.ferry-work"`. Use the same absolute path for every command and service on that machine.

Edit the generated `config.yaml` locally while Ferry is stopped. Keep the device's existing name and port. Keep `transport: ssh` when using SSH. The example uses the default retention and deletion thresholds plus two local exclusions for `notes`. Restart and inspect `doctor` and `status`.

```yaml
name: worker
transport: tailscale
port: 7417
history_days: 30
delete_count: 20
delete_percent: 20
ignore:
  notes:
    - "*.pdf"
    - "attachments/videos/**"
allow: {}
```

### What gets synced

- Ordinary files of any type, including Markdown, text and images. Empty directories, symlinks, special files and filesystem metadata are outside the file sync model. Avoid filenames that differ only by case or Unicode normalization, reserved Windows names, trailing spaces and trailing periods.
- Defaults exclude `.git/`, `.env`, `.env.*`, `.ssh/`, `.DS_Store`, `Thumbs.db`, `node_modules/`, `.trash/`, `.obsidian/workspace*.json`, `*.tmp` and `*.swp`. The root `.ferryignore` and basenames starting with `.ferry-tmp-` are reserved. The `obsidian-agent` profile adds `.obsidian/` to shared rules.
- Local `allow` can override built-in exclusions for a group. Shared rules and then local `ignore` still apply. Use separate groups for access control. Changing filters cannot erase copies already received.

On the owner, put one pattern per line in `.ferryignore` in the group root. Use forward slashes. Matching is case-insensitive with NFC normalization. `*` and `?` match within one component, `**` can cross directories, a trailing slash selects directories, a leading slash anchors at the root and a later `!` can cancel a match in the same list.

```text
# Shared exclusions
/private/
attachments/raw/**
*.bak
!example.bak
```

`add` reads the initial rules. After each edit, publish from the owner, sync and check a representative relative path on each side. An empty `rule` means no exclusion matched.

```sh
ferry ignore publish notes
ferry sync notes --all
ferry ignore explain notes private/draft.md --json
ferry ignore explain notes attachments/picture.png --json
```

<a id="recover-files"></a>
## Conflicts, deletions and file recovery

File arguments are relative to the group root. Use the actual IDs printed by Ferry. Keep a separate copy before resolving or restoring important data.

### Concurrent edits

Ferry can merge independent line edits in UTF-8 `.md` and `.txt` files with a common base, no NUL bytes and each input at most 2 MiB. Overlapping edits and competing image versions may produce extra files such as `note.conflict-0123456789ab.md`. On a writable device list the variants.

```sh
ferry conflicts notes --json
```

Compare every entry in `conflicts[].paths`. Choose one listed file, or manually merge into one of them and save. Use that relative path and the current `id`. If a variant changed, list conflicts again before deciding.

```sh
ferry resolve notes CONFLICT_ID --use-file "notes/today.md"
ferry sync notes --all
ferry conflicts notes
```

### Deletions

Ordinary deletions wait 60 seconds before propagation on a subsequent scan. By default, removing all indexed files, at least 20 files, or at least 5 files representing 20% or more requires an owner decision. An unavailable or replaced root stops sync. Reconnect the original disk first.

```sh
ferry deletions notes --json
```

Inspect `pending` and the per-peer `requests` on the owner, including `ID`, `Paths` and `Blocked`. For a blocked batch choose one action after checking every path. `ferry deletions notes --cancel BATCH_ID` rejects it. **`ferry deletions notes --confirm BATCH_ID` propagates the deletion.** Sync again and check both copies.

### Retrieve a version

```sh
ferry history notes "notes/today.md" --json
ferry trash notes --json
ferry restore notes "notes/today.md" --version VERSION_ID --output "$HOME/today-recovered.md"
```

Use `versions[].id` from history. For a read-only local backup use its `Path` and `Hash` from `local_backups` in trash with `--output`. The output must be a **new file** in an existing directory outside all synced folders. Review that copy first. To publish an available historical version as a new edit on a writable peer, resolve outstanding conflicts and run the following.

```sh
ferry restore notes "notes/today.md" --version VERSION_ID
ferry sync notes --all
```

History depends on locally available content. Old versions and reader backups age out, by default after 30 days. Keep independent backups.

## Membership and owner recovery

An owner can remove a device by name or public key with `ferry revoke notes worker`. Inspect `ferry status notes --json` and sync the remaining members. Revocation leaves existing copies on disk. Disconnected devices learn about the change when they receive the updated policy.

While A is healthy, export the recovery key yourself. Replace the path with a new file in an existing private directory outside all synced folders. **This file grants owner authority.** Keep it in secure offline storage. Never paste it into chat or give it to a peer.

```sh
ferry recovery export notes --output "$HOME/notes.recovery"
```

Only after losing the owner, select a trusted surviving member with current files and policy. Keep it online. On the replacement machine with a fresh identity and empty destination, use the survivor's Tailscale host or SSH alias instead of `studio`.

```sh
ferry init --name replacement
ferry recovery import notes "$HOME/Recovered" --input "$HOME/notes.recovery" --peer studio
ferry sync notes --timeout 5m --json
ferry status notes
```

The new policy initially includes only the replacement and the selected survivor. Verify the files and membership before restoring other devices' access. The recovery key contains no file backup.

<a id="uninstall"></a>
## Uninstall Ferry

On macOS or Linux, run `ferry uninstall` as the user who runs Ferry. Stop a foreground `ferry run` with Ctrl+C first. Check the displayed service, binary and profile. Keep the profile to reuse your device identity after reinstalling. For a fresh start, choose to erase it and type `DELETE`. Synced folders and other devices stay untouched.

- Preview full removal with `ferry uninstall --purge --dry-run`. If you want to proceed, run `ferry uninstall --purge`. This deletes the local database, history, objects, logs, device key, owner recovery keys and dedicated SSH keys. Export each owner's recovery material **first** with `ferry recovery export GROUP --output FILE` to a private location outside the profile and all synced folders.
- Ferry checks `FERRY_HOME` first, then the matching service definition, then `~/.ferry`. A conflicting profile, a custom service or unknown files during purge require manual review. Other profiles and remote SSH grants remain.
- Ferry calls Homebrew or removes the Debian package with `dpkg`. A shared installation affects other users. For a standalone install Ferry deletes the executable you launched. Package sources stay configured. To disable the APT source, remove only Ferry's `/etc/apt/sources.list.d/ferry.sources` and run `sudo apt update`.

**Older versions including v0.3.0 and Windows**. If installed, stop the service with `ferry service stop` and remove it with `ferry service uninstall` (administrator on Windows). Then use `brew uninstall kulichevskiy/tap/ferry`, `sudo apt remove ferry` or delete the extracted binary. These steps keep your profile.

<a id="update"></a>
## Updates and offline installation

On macOS, upgrade the CLI and service together. Once Ferry saves a [volume UUID for a folder](#mac-root), versions through v0.3.1 cannot open it.

Stop the running process or service before upgrading and back up the roots and private state. If a service for a Homebrew installation references a versioned `Cellar` path, run `ferry service uninstall` first and `ferry service install` after upgrading under the same `FERRY_HOME`. This preserves the files and keys.

- Homebrew uses `brew update && brew upgrade kulichevskiy/tap/ferry`.
- APT uses `sudo apt update && sudo apt install --only-upgrade ferry`.

Restart `ferry run` or `ferry service start`. Check `ferry version --json`, `ferry doctor` and a strict exchange. Coordinate upgrades across devices.

### Updating a manual installation

On macOS and Linux, add `--replace` to the `sh install.sh` line in the verified installation block for an upgrade. For a custom location also pass `--bin DIR`. On Windows extract into a fresh directory and check which executable runs.

For an **offline release install** on macOS or Linux, transfer `install.sh`, `SHA256SUMS`, `SHA256SUMS.sig` and the matching ZIP from the [release](https://github.com/kulichevskiy/ferry/releases/tag/v0.4.0) together. Change to that directory, check the script against the SHA-256 [above](#install) and only on a match run `sh install.sh --from .`. For Windows, bring the trusted Windows ZIP SHA-256 from the release notes along with the ZIP and use the same PowerShell block.

### Custom builds

For offline distribution, a trusted builder can [create signed archives](../CONTRIBUTING.md#packaging). This workflow requires Python 3.8+ and OpenSSH with `ssh-keygen -Y`. Select `darwin-arm64` (Apple Silicon), `darwin-amd64` (Intel Mac), `linux-amd64`, `linux-arm64` or `windows-amd64`. Obtain the installer from a trusted checkout. Get the signer's `allowed_signers` file for principal `ferry` through an independent trusted channel. A key shipped with an untrusted download provides no independent verification.

Keep `SHA256SUMS` and `SHA256SUMS.sig` next to the ZIP. Replace the example paths and version. The installer checks the signature and archive hash, then replaces the executable in the chosen directory.

```sh
python3 scripts/install.py /media/ferry-VERSION-darwin-amd64.zip \
  --signers /trusted/allowed_signers --bin "$HOME/.local/bin"
```

<a id="troubleshoot"></a>
## Troubleshooting

If SSH setup reports `EOF` after an upgrade, check the service executable, profile and `ferry version` on the remote device. Coordinate downtime for all groups. Run `ferry service stop`, then `ferry service start` and check `ferry doctor`. On the owner, reopen `ferry` and choose **Continue setup**. Keep the existing profile.

| Symptom | Check first |
| --- | --- |
| `ferry: command not found` | Run `"$HOME/.local/bin/ferry" version`. Correct PATH in each terminal. |
| `run ferry init first` or unexpected groups | Check the account and `FERRY_HOME` used by the service and shell. Preserve existing state. |
| SSH tunnel failed | Check `ssh -G ferry-owner` under the service account, its host key and login credentials, local TCP forwarding permission and the remote listener. A login that requires a password or a key prompt will fail. |
| `listening` empty | Normal before `run`. Otherwise check Tailscale, the service, `listener_error`, port conflicts and the current user. |
| Offline, queued or ambiguous host | Try the exact tailnet IP from `tailscale status`, check TCP permissions and the owner's listener. `ferry peers` checks visible nodes on the configured port and can miss peers. Retry an existing request with `sync`. |
| Files missing or delayed | Check `ignore explain`, `warnings`, `watcher_error`, disk space, folder permissions and whether both processes are awake. Run a strict sync and inspect both group IDs. |
| Root unavailable, case or Unicode alias | Restore the original mount. For case-only renames, sync an intermediate unique name first and then the intended name. |
| `state already in use` or `control.sock` error | Check for a second process, state permissions and socket path length. Stop the duplicate through its service manager. Keep the database and keys intact. |
| Quarantine or denied access | Stop automatic edits and verify member keys and current policy with the owner. Never clear the database as a repair. |

### Activity logs

Ferry shows a **Sync error** after five minutes of trouble with an active folder, an offline peer, the listener or the watcher. Check `ferry events` for the group, `ferry status GROUP` for the last failure and peer contact, and `ferry doctor` for current folder and service checks.

Run these commands on the affected device. Replace `notes` with the group name.

```sh
ferry logs
ferry logs notes --lines 10 --json
ferry logs notes --follow
ferry logs --lines 0 --follow --json
```

The default view shows the last 30 matching local sync attempts in order, with local times. Use Ctrl+C to stop following. JSON uses UTC. A snapshot looks like this.

```json
{"logs":[{"time":"2026-03-02T10:00:20Z","group":"ab5aa970","code":1,"backups":0,"reason":"root_device_changed"}]}
```

With `--follow --json`, each line is a single entry. `--lines 0` skips the existing history. Group labels are the first eight hex digits of the group name's SHA-256 hash. Filtering uses the same hash and works even when the daemon is stopped. An empty result means no matching entries are available. It does not confirm delivery.

- `root_device_changed` means the filesystem device number differs while the inode matches. This can happen after a restart. `root_identity_changed` means the folder identity no longer matches. Verify the original volume, directory and backups before any recovery. Ferry keeps the identity check in force. Do not edit the database or re-add the group.
- `ssh_tunnel_or_handshake_failed` means a connection attempt failed during SSH forwarding or the Ferry handshake. Check `ferry peers` and the SSH troubleshooting steps above. `listener_error` and `watcher_error` flags point to `ferry doctor`.

The reader checks `activity.log` and its previous file `activity.log.1` in the same `FERRY_HOME`. Ferry rotates the log at about 1 MiB and keeps one previous file. No sync runs when viewing logs. Dry runs are excluded. Releases through v0.3.1 only recorded exit codes and backup counts per group. The new reader can show those entries with general categories from `ferry help sync`. Detailed reasons require the updated process doing the sync. With an older CLI on macOS or Linux, use `tail -n 30 -F "${FERRY_HOME:-$HOME/.ferry}/activity.log"`.

Keep logs private. Redact personal details before opening an [issue](https://github.com/kulichevskiy/ferry/issues). Report sensitive problems [privately](../SECURITY.md).

<a id="mac-root"></a>
### Verifying the original folder on macOS

Ferry v0.4.0 pins each local sync root to the volume UUID and directory inode when macOS provides a UUID. A reboot can change the device number without changing either of these. On filesystems without a UUID, new folders retain the device and inode check. Ferry never falls back to the device number for a folder already pinned to a UUID.

After you sign in, the service retries automatically if the disk or a peer is late. Once the original volume and directory are back at the configured path, a UUID-pinned folder can sync again without manual repair. A different volume at that path stays blocked. Each Mac stores its own pins, so update each one that needs this behavior.

This changes the local `RootID` value in the existing SQLite group record. The wire protocol, membership, file format and revision history stay the same. A matching legacy root upgrades on the next save after verification. Versions through v0.3.1 cannot open a UUID-pinned root. Keep the updated CLI and service together on this Mac. Back up the entire profile and folders before upgrading. Other devices can upgrade separately.

If a **legacy** root already shows `root_device_changed`, first verify that the expected volume is mounted at the original path and check independent backups. Do not rely on an inode alone. Coordinate downtime for all groups, stop the service with `ferry service stop` or stop the foreground process, and make a private backup of the stopped profile. Use the updated binary for the following commands.

```sh
ferry repair-root notes --dry-run --json
```

Example preview for a paused group

```json
{"group":"notes","path":"/Users/writer/notes","files":12,"paused":true,"plan":"…"}
```

Verify the group, exact path, count and pause state. Use the actual plan from this preview in place of `PLAN_ID`.

```sh
ferry repair-root notes --apply-plan PLAN_ID --json
ferry doctor --json
```

Both steps require a changed device number, the original directory inode, a usable volume UUID and a nonempty index without pending filesystem operations. Every included file must match its indexed path, inode and contents. A mismatch stops the repair. Preserve both copies and investigate any discrepancy. The command cannot override a UUID mismatch or approve a replacement folder.

Success includes `"repaired":true`. The command updates only local state and preserves the pause setting. For active groups review `ferry sync GROUP --dry-run --json` with the intended peer before restarting the updated service. Keep deliberately paused groups paused. Confirm delivery with [the sync checks](#verify).

## Development

See [CONTRIBUTING.md](../CONTRIBUTING.md) for tests, packaging and pull requests. Coding agents should start with [AGENTS.md](../AGENTS.md). Ferry is distributed under the [MIT license](../LICENSE).
