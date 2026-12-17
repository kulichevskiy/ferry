# Ferry

Ferry syncs folders between your computers over Tailscale or SSH. Each computer keeps a local copy. You can edit offline and sync when the devices reconnect.

Save a whiteboard photo in Obsidian on your laptop. An agent on your Mac mini can turn the photo into a Markdown checklist. Ferry syncs the checklist back to your laptop without a plugin or a cloud drive.

## Ask your agent to set it up

The folders can have different names and locations. Send this prompt to an agent with access to both computers.

```text
First ask me which two computers to connect, which folder to sync
on each, and which computer should own the group.

Set up Ferry on both computers using this guide.
https://github.com/kulichevskiy/ferry/blob/main/docs/agent-setup.md

Allow edits on both computers.
Use Tailscale if both computers have it. Otherwise use SSH if available.

Verify both device keys before granting access. If either folder
contains files, check the backups and show me the sync plan.
Wait for my approval before merging.

Sync a test note and image from one computer to the other.
Send a note back and check that it arrives. Enable autostart on both.
Repeat the test and give me the command to check sync.
```

## From the terminal

After [installation](docs/guide.md#install), run `ferry help start` to connect two computers. Use `ferry help` for the full list or `ferry sync --help` for examples.

Ferry is experimental. Deleting a file also deletes it on other devices. Start with empty folders and keep a separate backup of your notes.

[Manual setup](docs/guide.md) · [Agent instructions](docs/agent-setup.md) · [Security](SECURITY.md) · [MIT license](LICENSE) · [Русский](README.ru.md)
