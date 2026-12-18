package main

func init() {
	for topic, page := range map[string]string{
		"connect": `ferry connect SSH_HOST [--group GROUP] [--path REMOTE_PATH] [--key PEER_KEY]
              [--read-write | --read-only] [--base REMOTE_BASE] [--trust ask|DIR]
              [--relay] (--dry-run | --apply-plan ID) [--json]

On the owner, add a running SSH peer without accepting incoming SSH.
A remote Tailscale profile needs an active loopback listener. Review
ferry device alternate on there before connecting.
Use a trusted management login. The default destination is ~/GROUP
under the remote account. Quote a literal tilde in the shell.
Use a fresh folder for read-only access. Other folders merge both ways.
Keep independent backups and verify both full public keys and the SSH host.

  ferry provision storage --method inspect
  ferry connect storage --group notes --dry-run --json
  ferry connect storage --group notes --apply-plan ID --json
  ferry test notes --peer storage

Repeat identical options including --key when applying. Inspect plan,
key, owner, path, role, files, unchanged, conflicts, send and receive.
Stop if the peer or plan changed. The sync field reports actual delivery.
--relay permits live encrypted relay for authorized members. --trust
allows this owner to create new subfolders in a dedicated directory.
Use ferry invite for an existing paired device without shell access.`,
		"provision": `ferry provision SSH_HOST --method METHOD [--name NAME] [--dry-run | --apply-plan ID]

Inspect a trusted remote Unix login. Each change needs its own plan.
  ferry provision storage --method inspect --json
  ferry provision storage --method prepare --name storage --dry-run --json
  ferry provision storage --method prepare --name storage --apply-plan ID --json

Methods
  inspect      Check installed version and package options
  brew         Update Homebrew and install or upgrade the Ferry formula
  apt          Add the pinned repository and install via sudo on the server
  binary       Install the signed build under ~/.local/bin
  prepare      Initialize or reuse the peer's default profile
  service      Start a matching user service, installing it if absent
  linger       Ask loginctl to keep the Linux user manager after logout
  key          Authorize a separate restricted key for background sync
  remove-key   Remove that Ferry key when no routes use it

Use SSH keys with known_hosts for scripts. Only the interactive wizard
can offer an SSH login prompt. Never send passwords through JSON.
Check service_active before upgrades. On the remote device stop the
service with ferry service stop or quit a foreground ferry run. Use
the original install method, then restart the matching service.`,
		"discover": `ferry discover [--json]
List paired devices, explicit Host aliases and visible Tailscale nodes.
Confirm identities independently before sharing. No enrollment occurs.`,
		"test": `ferry test [GROUP] [--peer NAME] [--json]
Run a temporary two-way file probe with a writable peer. Choose a group
and peer if there is more than one. Uses the pinned transport and
reserved files outside sync history. Check edited_reply and cleaned.
For full end-to-end testing also follow the manual note and image guide.`,
		"device": `ferry device [KEY|NAME] [--json]
List local pairings or inspect one. Use full keys for ambiguous names.
  ferry device storage base --path '~/sync'
  ferry device storage ssh --target user@server
  ferry device storage tailscale --target server
  ferry device storage role --group notes --read-only
  ferry device alternate on
  ferry device relay on
  ferry device storage relay on

Run alternate on at a destination to listen on both loopback and
Tailscale. Run relay on on the chosen host and enable it by name on
each client. Use off to disable. Relay needs an active membership
with each endpoint. File traffic remains under inner device TLS.
To stop sharing one group run ferry revoke GROUP KEY on its owner.`,
		"route": `ferry route GROUP [--mode auto|direct|relay] [--via DEVICE]
Choose automatic fallback, direct only or a specific enabled relay.
  ferry route personal --mode relay --via storage
  ferry route personal --mode auto
Inspect actual routes with ferry status GROUP --json.`,
		"trust": `ferry trust DEVICE --path ask|ABSOLUTE_DIRECTORY
Set local remote-setup permission for a known owner. Default is ask.
Only new direct subfolders within a dedicated directory can be created
automatically. Existing directories need separate acceptance.
Review the resolved path and directory_id with --dry-run --json.
Use --apply-plan ID for the same directory.`,
		"invite": `ferry invite GROUP DEVICE (--read-write | --read-only) [--json]
Grant this paired device access now and queue a folder invitation.
Run ferry sync GROUP or leave the service running for delivery.
Use ferry invite GROUP DEVICE --cancel ID to cancel and revoke.`,
		"invitations": `ferry invitations [--json]
Inspect incoming and outgoing invitations. Review sender key,
group membership, role, shared rules and destination before accepting.`,
		"accept": `ferry accept ID --path PATH (--dry-run | --apply-plan PLAN_ID) [--json]
Inspect the invitation first with ferry invitations. Merge a writable
folder only after checking backups. Use an empty folder for read-only.`,
		"disconnect": `ferry disconnect DEVICE [--dry-run | --apply-plan ID]
Revoke access to owned groups and forget the pairing. Files stay on
disk. Check all groups before removing a dedicated key via provision.`,
		"settings": `ferry settings GROUP [--days DAYS|forever] [--profile PROFILE] [--rules PATTERNS]
Inspect or set local history and newline-separated local exclusions.
Use --rules '' to remove extra exclusions. Only the owner can publish
a group profile. Existing excluded files stay on disk.
  ferry settings notes --days 90
  ferry settings notes --rules 'local/**' --dry-run --json
  ferry settings notes --rules 'local/**' --apply-plan ID
Profiles: general, code, photos, obsidian-agent (omit .obsidian),
obsidian (appearance and preferences) or obsidian: followed by a comma
list of appearance,preferences,plugins,workspace. Plugins may execute
code. Enable only on trusted devices with informed consent.`,
		"preview": `ferry preview GROUP CONFLICT_ID [--use-file PATH]
ferry preview GROUP PATH --version ID
Show a text diff or a stored text version up to 2 MiB. Export binary
content outside shared folders using restore --output.`,
		"events": `ferry events [on|off] [--json]
List attention events or toggle desktop notifications. Requests,
conflicts, blocked deletions and prolonged sync errors appear here.
The desktop service needs a graphical user session and OS permissions.`,
	} {
		helpPages[topic] = page
	}
}
