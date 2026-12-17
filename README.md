# Ferry

Ferry syncs folders between your computers over Tailscale or SSH. Each computer keeps a local copy. You can edit offline and sync when the devices reconnect.

Save a whiteboard photo in Obsidian on your laptop. An agent on your Mac mini can turn the photo into a Markdown checklist. Ferry syncs the checklist back to your laptop without a plugin or a cloud drive.

Run `ferry init` on each computer. The wizard checks your folder and permissions, helps you connect the devices and previews the first sync.

## Install without Go

**Homebrew** on macOS

```sh
brew install kulichevskiy/tap/ferry
```

**Debian 12+ and Ubuntu 22.04+** with `curl`. The first command adds the [signed APT repository](docs/guide.md#apt).

```sh
sudo curl -fsSL https://kulichevskiy.github.io/ferry/ferry.sources -o /etc/apt/sources.list.d/ferry.sources && sudo apt update && sudo apt install ferry
```

## Connect two computers

```sh
ferry init
```

1. On the first computer, choose a folder and **start a new sync**. Keep Ferry running.
2. On the second, choose a local folder and **join an existing sync**. Use the same connection method and group name. The folder paths can differ.
3. Compare both public keys and the request ID. Grant access on the first computer and review the plan on the second.

Run `ferry status` to check sync or `ferry help` for commands. [Walkthrough](docs/guide.md#wizard) · [Windows and direct downloads](docs/guide.md#install)

## Ask your agent

```text
Set up Ferry using https://github.com/kulichevskiy/ferry/blob/main/docs/agent-setup.md.
Ask me which computers and folders to connect and who owns the group.
Verify both keys and backups. Show me the first sync plan and wait for approval.
Test a note and an image both ways, then show me how to check sync.
```

Ferry is experimental. Deleting a file also deletes it on other devices. Start with empty folders and keep a separate backup of your notes.

[Manual setup](docs/guide.md) · [Agent instructions](docs/agent-setup.md) · [Security](SECURITY.md) · [MIT license](LICENSE) · [Русский](README.ru.md)
