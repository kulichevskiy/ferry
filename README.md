# ⚓ Ferry

Ferry is a peer-to-peer file sync tool that connects your computers over SSH or Tailscale. Each computer keeps a local copy of your folders. You can edit files offline and sync when you reconnect.

## Install

**macOS** — run this in Terminal with [Homebrew](https://brew.sh/).

```sh
brew install kulichevskiy/tap/ferry
```

**Windows x64** — [download the ZIP](https://github.com/kulichevskiy/ferry/releases/download/v0.3.1/ferry-v0.3.1-windows-amd64.zip), [verify its checksum](docs/guide.md#windows), then choose **Extract All**. Open PowerShell in the extracted folder.

## First launch

Run `ferry` on macOS or `.\ferry.exe` in Windows PowerShell.

1. Name this computer and choose a folder.
2. Select **No, start a new sync** → **Connect a device**. Enter the SSH address of a Mac or Linux machine, or [connect over Tailscale](docs/guide.md#connect).
3. Check both device keys, folder paths and the first sync plan. Choose **Connect and start syncing**, then run the two-way test.

Run Ferry again to open the dashboard. Use `ferry status` to check sync and `ferry --help` for all commands. On Windows, replace `ferry` with `.\ferry.exe`.

For a **Sync error** notification, check `ferry doctor` and `ferry status`. In a build with [activity logs](docs/guide.md#activity-logs), use `ferry logs --follow` to watch sync attempts. The v0.3.1 release writes numeric codes to `~/.ferry/activity.log`.

On macOS, development builds use a stable volume UUID when available. If a folder registered with an older release stops after a restart, see [verifying the original folder](docs/guide.md#mac-root) before using `ferry repair-root`.

## Ask your agent

```text
Set up Ferry using https://github.com/kulichevskiy/ferry/blob/main/docs/agent-setup.md.
Ask which computers and folders to connect and who should control access.
Check backups and device keys. Show me the first sync plan and wait for approval.
Test both directions and show me how to check sync.
```

[Setup guide](docs/guide.md) · [Linux](docs/guide.md#apt) · [Uninstall](docs/guide.md#uninstall) · [Security](SECURITY.md) · [MIT license](LICENSE)

Ferry is experimental. Deletions sync across devices. Keep a separate backup.
