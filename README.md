# Ferry

Ferry syncs folders between your computers over Tailscale or SSH. Each computer keeps a local copy. You can edit offline and sync when the devices reconnect.

Save a whiteboard photo in Obsidian on your laptop. An agent on your Mac mini can turn the photo into a Markdown checklist. Ferry syncs the checklist back to your laptop without a plugin or a cloud drive.

## Ask your agent to set it up

Replace the device names and paths below. Give the prompt to an agent with access to both computers.

```text
Install and configure Ferry on both computers. Follow this guide.
https://github.com/kulichevskiy/ferry/blob/main/docs/agent-setup.md

Sync ~/Notes on my laptop with ~/NotesCopy on my Mac mini.
Make the laptop the group owner. Allow edits on both computers.
Use Tailscale if both computers have it. Otherwise use SSH if available.

Verify both device keys before granting access. If either folder
contains files, check the backups and show me the sync plan.
Wait for my approval before merging.

Sync a test note and image to the Mac mini. Create a reply there
and check that it reaches the laptop. Enable autostart on both devices.
Repeat the test and give me the command to check sync.
```

Ferry is experimental. Deleting a file also deletes it on other devices. Start with empty folders and keep a separate backup of your notes.

[Manual setup](docs/guide.md) · [Agent instructions](docs/agent-setup.md) · [Security](SECURITY.md) · [MIT license](LICENSE) · [Русский](README.ru.md)
