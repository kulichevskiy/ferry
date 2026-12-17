# Ferry

Ferry syncs folders between your computers over Tailscale or SSH. Each computer keeps a local copy. You can edit offline and sync when the devices reconnect.

Save a whiteboard photo in Obsidian on your laptop. An agent on your Mac mini can turn the photo into a Markdown checklist. Ferry syncs the checklist back to your laptop without a plugin or a cloud drive.

## Ask your agent to set it up

The folders can have different names and locations. Send this prompt to an agent with access to your computers.

```text
First ask me which computers to connect, which folder to sync
on each, and which computer should own the group.

Use Homebrew on macOS, APT on Debian or Ubuntu, or a verified release
archive elsewhere. Check versions and set up sync using this guide.
https://github.com/kulichevskiy/ferry/blob/main/docs/agent-setup.md

Allow edits on all devices. Use Tailscale if every device has it.
Otherwise use SSH.

Verify each device key before granting access. If any folder
contains files, check the backups and show me the sync plan.
Wait for my approval before merging.

Check that a test note and image reach every computer and that
edits sync back. Enable autostart, repeat the test and give me
the command to check sync.
```

## Install without Go

**Homebrew** on macOS

```sh
brew install kulichevskiy/tap/ferry
```

**Debian 12+ and Ubuntu 22.04+** with `curl`. The first command adds the [signed APT repository](docs/guide.md#apt).

```sh
sudo curl -fsSL https://kulichevskiy.github.io/ferry/ferry.sources -o /etc/apt/sources.list.d/ferry.sources && sudo apt update && sudo apt install ferry
```

Repeat on each computer. Start with `ferry help start` or `ferry help ssh`. See [Windows and other install options](docs/guide.md#install).

Ferry is experimental. Deleting a file also deletes it on other devices. Start with empty folders and keep a separate backup of your notes.

[Manual setup](docs/guide.md) · [Agent instructions](docs/agent-setup.md) · [Security](SECURITY.md) · [MIT license](LICENSE) · [Русский](README.ru.md)
