package main

import (
	"fmt"
	"strings"
)

// Resolve help before opening state, forwarding to a daemon or running a service.
func showHelp(pos []string) ([]byte, int) {
	if len(pos) > 0 && pos[0] == "help" {
		pos = pos[1:]
	} else if len(pos) > 1 {
		// In "sync GROUP --help" GROUP is data. In "ignore explain --help"
		// the second word is part of the command.
		switch pos[0] {
		case "ignore", "recovery", "service":
			pos = pos[:2]
		default:
			pos = pos[:1]
		}
	}
	topic := strings.Join(pos, " ")
	page, ok := helpPages[topic]
	if !ok {
		return response(nil, 2, fmt.Errorf("unknown help topic %q. Run 'ferry help' to list topics", topic))
	}
	return response(result{"help": page}, 0, nil)
}

const connectDevice = `On the new device
  Choose a unique Ferry name. Skip init if already set up. Keep this
  device's service off until you review the first sync.

  ferry init --name worker
  ferry identity --json
  ferry join notes "$FOLDER" --owner HOST --json

  HOST is the owner's Tailscale host or trusted SSH alias. Check owner_key
  against the owner's identity over a trusted channel. If queued, see
  ferry help join before continuing.

On the owner, in another terminal
  ferry requests --json

  Match the request ID, Name and full Key to the new device's results.
  Stop on any mismatch. Replace REQUEST_ID with the verified ID.
  Use --read-only instead for a reader.

  ferry approve notes REQUEST_ID --read-write

Back on the new device
  ferry sync notes --dry-run --json

  Check the group ID on both devices with ferry status notes --json.
  Review the preview and backups. If the destination already has files,
  add --apply-plan PLAN_ID to the next command using the returned plan.

  ferry sync notes --require writer
  ferry status notes

  Check that writer appears in synced. Run ferry run for automatic sync,
  or see ferry help service for autostart.`

var helpPages = map[string]string{
	"": `Ferry · Sync folders between computers over Tailscale or SSH

Start here
  ferry                 Open the dashboard or first-run wizard
  ferry init            Set up a folder interactively in a terminal
  ferry help start      Connect two computers step by step
  ferry help devices    Add a computer or remove its access
  ferry help folders    Share another folder
  ferry help ssh        Set up --transport ssh without Tailscale

Everyday use
  ferry status          List your groups, local paths and last contacts
  ferry sync GROUP      Send and receive changes now
  ferry doctor          Check the listener, watcher and folders
  ferry logs --follow   Watch local sync attempts and error categories

Commands
  Setup        discover, provision, connect, test, invitations, invite, accept
  Management   device, route, disconnect, trust, settings, events, preview
  Device       init, identity, peers, doctor, version
  Access       join, requests, approve, revoke
  Folders      add, status, sync, pause, resume, ignore
  Files        history, restore, trash, deletions, conflicts, resolve
  Operations   run, service, logs, repair-root, recovery, uninstall, help

Use ferry help COMMAND or ferry COMMAND --help, e.g. ferry sync --help.
Use --json for scripts. Use --dry-run then --apply-plan ID for grants.
--yes never authorizes provisioning or access changes. FERRY_HOME selects the local state directory.`,

	"help": `ferry help [TOPIC]
ferry COMMAND [SUBCOMMAND] --help

  ferry help start
  ferry help sync
  ferry recovery import --help

With no topic, list guides and commands. -h also works. Help runs offline
before init. Add --json to read the same text from the help field.`,

	"start": `Connect two computers

Run ferry on the owner. Select a folder and Connect a device. Choose
an SSH host, check the server identity and review installation and access.
See ferry help connect to do the same from a script. Check ferry status
and run ferry test GROUP --peer NAME for an optional temporary probe.

Manual setup
Use Tailscale on both devices and allow TCP 7417 between them. For SSH,
read ferry help ssh first and add --transport ssh to both init commands.
Run init only once per device. For an existing group, see ferry help devices.

The group is called notes here. Replace "$FOLDER" on each computer with
its own quoted folder path. Start with empty folders or back up both sides.

On the owner
  ferry init --name writer
  ferry identity --json
  ferry add notes "$FOLDER"
  ferry run

  Leave this terminal open. In a second terminal, check that ferry doctor
  shows a listening address before joining.

` + connectDevice,

	"devices": `Manage computers in a group

On the owner, run ferry status --json and ferry identity --json.
Replace notes with your group, writer with the owner's Ferry name,
and "$FOLDER" with the new computer's folder path. Back up both sides.
Keep the owner running. For SSH, add --transport ssh to init.

Add a computer
` + connectDevice + `

Remove a computer
  On the owner, use ferry status notes --json to verify the device's key.
  Replace DEVICE with the member's name or public key.

  ferry revoke notes DEVICE

  Sync remaining members to spread the change. Existing copies stay
  on disk. Repeat for each group. See ferry help revoke.`,

	"folders": `Share another folder

A group links one local folder per device. The owner manages its members.
Run ferry status on each device to see existing groups and paths. Choose
an unused group name (projects below). Replace "$FOLDER" with a separate,
non-overlapping path on each device. Back up any files first. Keep
the joining device's daemon off until you review the first sync.

  Owner       ferry add projects "$FOLDER"
  New member  ferry join projects "$FOLDER" --owner HOST

Use add only once. HOST is the owner's Tailscale host or trusted SSH alias.
Keep the owner online. Follow the key checks, approval and first sync in
ferry help devices with projects as the group. Skip init and do not repeat
join for a pending request.

Use ferry pause projects to suspend local sync and ferry resume projects
to restart it. Ferry has no command to forget or move a group. Deleting
files inside the folder can delete them on other computers.`,

	"ssh": `Connect over SSH without Tailscale

On the owner, allow the SSH account to forward TCP to 127.0.0.1:7417.
Keep Ferry's listener on loopback. On the other device, verify the SSH
host key independently, put it in known_hosts and configure OpenSSH for
noninteractive login as the user running Ferry.

Follow ferry help start with these substitutions for a fresh pair.
  Owner       ferry init --name writer --transport ssh
  New member  ferry init --name worker --transport ssh
  New member  ferry join notes "$FOLDER" --owner ALIAS

Use [user@]ALIAS[:FERRY_PORT]. Set the SSH login port in OpenSSH config.
Verify both Ferry keys too. One SSH route carries changes both ways.
If the owner shows inbound_only, run the following on the other device.
  ferry sync notes --require writer

For existing groups, complete pending joins and stop both daemons first.
Preserve keys and group state. Set transport to ssh in config.yaml on both
devices and map the owner's Ferry name to its SSH alias under ssh_peers
on the initiating device. This affects all groups in one FERRY_HOME.`,

	"init": `ferry init [--name NAME] [--port PORT] [--transport tailscale|ssh]

With no options in a terminal, choose a device name and a local folder.
Use Tab to complete paths, arrows to select and Enter to accept a default.
Review the file count and permissions. Start a new group or join one
over SSH or Tailscale. Set up later saves a private draft on a new owner.

Keep the owner online. Compare both public keys and the request ID before
granting access. Back up existing files and review the first sync plan.
Run ferry init again to add a folder, review access or finish an interrupted
join. Stop the joining device's service during the first sync review.
Existing devices keep their identity and transport. See ferry help service
for background sync.

With flags, --json or redirected input or output, init creates only the
device identity and config once, without prompts. The name defaults to the
hostname and must be unique within each group. The default transport is
Tailscale on TCP 7417. Use ferry help ssh for SSH prerequisites.

  ferry init --name writer
  ferry identity

Keep the private state directory (~/.ferry by default) outside all shared
folders. To change it, set FERRY_HOME to the same absolute path for every
command and service on this device. See ferry help add or ferry help join.`,

	"identity": `ferry identity

Print this device's Ferry name and public key. Compare the full key with
the other computer over a trusted channel before granting access.

  ferry identity --json

Match key to owner_key from join or Key from requests. Never share
device.key or a recovery file.`,

	"version": `ferry version
ferry --version

Show the build version and protocol. Compare both devices before pairing.
Source builds can report dev. Use the same build on both machines.`,

	"add": `ferry add GROUP PATH [--profile PROFILE]
See ferry help settings for available profiles.

Create a new group on its owner and scan the folder. Replace "$FOLDER"
with your chosen local path. Ferry creates missing directories. Check the
mount and spelling first and keep groups separate from each other and
from FERRY_HOME.

  ferry add notes "$FOLDER" --profile obsidian-agent
  ferry status notes

The optional profile excludes .obsidian/ for everyone. Put shared rules
in .ferryignore before the first scan. Keep the owner running and use
join on the other devices. Running add twice creates independent groups.
See ferry help devices for the next steps.`,

	"join": `ferry join GROUP PATH --owner HOST[:PORT]
ferry join GROUP PATH --via HOST --peer SERVER_KEY --key OWNER_KEY

Use the second form through an enrolled storage peer. Independently
check both keys. The server queues a signed request for the owner.
Repeat sync --dry-run after approval before the first merge.

Request access from a new member. Use the owner's exact group name.
Replace "$FOLDER" with a local path. Ferry creates missing directories.
Keep the owner running and the joining device's daemon stopped while
reviewing the first sync. Back up existing files on both sides.

  ferry join notes "$FOLDER" --owner HOST --json

HOST is the owner's Tailscale name or IP, or a verified SSH alias. PORT
selects the remote Ferry listener. Compare owner_key with the owner's
identity and share the request ID and your public key over a trusted channel.

If queued, fix connectivity and retry the saved request with
  ferry sync notes --dry-run --json

Exit 5 can mean awaiting approval. Check the owner key with ferry peers
and the owner independently. See ferry help approve and ferry help sync.`,

	"requests": `ferry requests

List pending join requests for the groups you own. Each request includes
its ID, device Name, public Key and Address (empty for SSH).

  ferry requests --json

Confirm the request ID and both device keys independently before using
ferry approve. For deletion requests use ferry deletions GROUP.`,

	"approve": `ferry approve GROUP REQUEST_ID --read-only|--read-write

On the owner, run ferry requests --json. Compare the ID with the join
result, Key and Name with the joining device's identity, and owner_key
with your own public key. Use a trusted channel. Choose exactly one role.

  ferry approve notes REQUEST_ID --read-only
  ferry approve notes REQUEST_ID --read-write

A reader receives changes. Local edits may be backed up and replaced.
A writer can publish changes including deletions. On the joining device,
run ferry sync notes --dry-run before the first exchange. See ferry help sync.`,

	"revoke": `ferry revoke GROUP DEVICE

On the owner, identify the member in status. Use its Ferry name or full
public key. You cannot revoke the owner.

  ferry status notes --json
  ferry revoke notes worker
  ferry status notes --json

Sync the remaining members with the owner so they learn the new policy.
Offline devices can still have the old policy. Revocation affects one
group and leaves existing files on disk. If a device is lost, also
restrict its Tailscale or SSH access.`,

	"sync": `ferry sync [GROUP] [--dry-run | --apply-plan ID]
                 [--require NAME | --all] [--timeout DURATION] [--json]

With no group, sync every active group.
Exchange changes in both directions now. Use ferry status to find GROUP.
The other device must be running Ferry. For one-way SSH access, start
the sync on the device that can open the SSH connection.

  ferry sync notes                           Sync with reachable members
  ferry sync notes --require writer          Require the device named writer
  ferry sync notes --all --timeout 1m        Require every other group member

A normal sync can succeed with offline members. --require uses the Ferry
device name and still tries other peers. --all applies to one group.
Timeout defaults to 5m for the first sync and 30s later.

First sync on a joining device
  ferry sync notes --dry-run --json

  Check send, receive, backup and conflicts for the first responding peer.
  A preview can update membership. It does not publish your edits.
  For an empty destination, run a normal sync. For existing files, check
  both backups and replace PLAN_ID with the returned plan after review.

  ferry sync notes --apply-plan PLAN_ID --require writer

  If the plan changes, preview again. This check only guards the initial
  merge into a populated folder. Later syncs apply changes directly.

Check the result
  ferry sync notes --require writer --timeout 30s --json

  Look for writer in synced and inspect offline, conflicts and pending.
  Zero sent and received is normal when up to date. A failed check can
  still leave some changes applied.

Exit codes
  0  Exchange or preview succeeded     1  Storage or transfer error
  2  Invalid arguments or peer         3  No peer exchange succeeded
  4  Partial sync, required peer missing
  5  Needs attention (approval, pause, plan, conflict, deletion, quarantine)
  6  Access denied`,

	"status": `ferry status [GROUP]

List local groups or inspect a single folder. Use the group name from
the first column for sync, pause and other commands.

  ferry status
  ferry status notes --json

Check the path, role, last_contact, conflicts, pending and warnings.
In JSON, members and last_contact use public keys. Times are Unix seconds.
The requests count here refers to deletion proposals.

Status shows past contacts. To verify a connection now, use
ferry sync notes --require NAME. See ferry help sync for exit codes.`,

	"logs": `ferry logs [GROUP] [--lines N] [--follow] [--json]

Show the last 30 local sync attempts, oldest first. Filter by group name.
Use --lines 0 --follow to wait for new attempts only. Stop with Ctrl+C.
This reads activity.log and its previous file without starting a sync.

  ferry logs notes --lines 10
  ferry logs --follow --json

Group labels are short hashes. Terminal times are local. JSON uses UTC
and returns {"logs":[...]} or one object per line with --follow.
Older daemons log only exit codes. See ferry help sync for the codes.
Check ferry status GROUP and ferry doctor for current details.`,

	"repair-root": `ferry repair-root GROUP (--dry-run | --apply-plan ID) [--json]

On macOS only, bind a legacy folder to its volume UUID after a device
number change. Verify the original mount and backups first. Stop the
matching service. All indexed files must still match, including inodes.

  ferry repair-root notes --dry-run --json
  ferry repair-root notes --apply-plan ID --json

Review the group, path, file count and pause state. Replace ID with the
returned plan. This changes only local state and preserves the pause
setting. Check ferry doctor before restarting the updated service.`,

	"doctor": `ferry doctor [--fix [--dry-run | --apply-plan ID]]

Review service startup or retry actions with --fix. Apply only the
reviewed plan. Missing roots and unknown identities require inspection.

Check the configured transport, listener, watcher, storage and folders.

  ferry doctor --json

An empty listening address is normal before ferry run. If a service
is running, check listener_error, watcher_error and folders. Verify disk
mounts and permissions before retrying. Use ferry peers to test reachability.`,

	"peers": `ferry peers

Probe visible Tailscale peers or locally configured SSH destinations.
A reachable peer need not be a member of your group.

  ferry peers --json

The available map lists addresses with Ferry names and public keys.
Check keys independently. Use ferry status GROUP --json for group members
and ferry requests to see pending joins.`,

	"pause": `ferry pause GROUP

Disconnect this group's transfers and suspend sync on this computer.
Files and membership stay in place. Other devices can still sync together.

  ferry pause notes
  ferry status notes

Use ferry resume notes to continue or ferry help revoke to remove access.`,

	"resume": `ferry resume GROUP

Allow syncing this group again. A running daemon can exchange changes
immediately. To request a pass yourself, use sync.

  ferry resume notes
  ferry sync notes`,

	"run": `ferry run

Listen for peers and watch local folders in the foreground. Leave this
terminal open. Run these checks in a second terminal on the same device.

  ferry doctor --json
  ferry status

Use Ctrl+C to stop. Only one process can manage a state directory.
Use ferry help service to run in the background. Without a running
listener you can still initiate a one-time exchange with ferry sync GROUP.`,

	"service": `ferry service install|start|stop|uninstall

After testing ferry run, stop it with Ctrl+C. Use the permanent binary
and the same FERRY_HOME on each device. Install once, then start.

  ferry service install
  ferry service start
  ferry doctor --json

To remove autostart, run ferry service stop then ferry service uninstall.
This affects all local groups. For one group use ferry pause GROUP.
See ferry help service install for platform requirements.`,

	"service install": `ferry service install

Register autostart after init. Use a permanent binary and stop ferry run
first. Use ferry service start to start it now.

  macOS    User LaunchAgent in a logged-in GUI session
  Linux    systemd user unit with an active user manager
  Windows  Administrator rights required. Grant NT SERVICE\Ferry access
           to the program, private state, synced folders and transport.

For SSH, ensure noninteractive login works under the service account.`,

	"service start": `ferry service start

Start the installed service for all local groups. Check ferry doctor --json
for a listening address and verify with ferry sync GROUP --require NAME.`,

	"service stop": `ferry service stop

Stop the installed background service for all groups. Autostart stays
configured. Use ferry service start to resume, or ferry service uninstall
to remove autostart. For a foreground process use Ctrl+C.`,

	"service uninstall": `ferry service uninstall

Run ferry service stop first. Remove the service registration on this
computer. The binary, local folders, keys, membership and history remain.
Use ferry help revoke to withdraw another device's access.
Use ferry uninstall to remove the program as well.`,

	"uninstall": `ferry uninstall [--purge] [--dry-run | --apply-plan ID] [--json]

On macOS or Linux, remove the matching user service and Ferry itself.
Run as the service user. Stop a foreground ferry run first. Homebrew
and Debian installs use their package manager. Shared installs affect
other users too. Standalone installs remove only the invoked executable.

  ferry uninstall                      Choose whether to keep the profile
  ferry uninstall --purge --dry-run    Review a clean uninstall
  ferry uninstall --purge              Type DELETE to erase the profile

The profile defaults to FERRY_HOME or the service's profile, then ~/.ferry.
Purging erases local history, objects, logs, identity, recovery and SSH
forwarding keys. Export owner recovery keys first (ferry help recovery).
Synced folders, remote grants and other devices stay unchanged.

In scripts use --dry-run --json and review the plan. Replace --dry-run
with --apply-plan ID and keep the same flags. Without --purge the profile
stays on disk. A changed plan requires another review. No --yes override.

Windows: as administrator run ferry service stop and ferry service
uninstall if installed, then delete the extracted executable after exit.`,

	"history": `ferry history GROUP FILE

List available local versions, newest first. FILE is a path relative to
the group root. Use forward slashes and quote paths with spaces.

  ferry history notes "meeting notes.md" --json

Use versions[].id with ferry restore. Retention defaults to 30 days.
Only versions whose content is still stored locally can be restored.`,

	"restore": `ferry restore GROUP FILE [--version ID] [--output PATH]

Use a path relative to the group root. First inspect available copies.
  ferry history notes "meeting notes.md" --json
  ferry restore notes "meeting notes.md" --version ID --output "$OUT"

Use a versions[].id and a new output file in an existing directory
outside every synced folder. For a reader's local backup use its Path
and Hash from ferry trash as FILE and ID. Always supply ID with --output.

To publish a restored revision, resolve conflicts first. On a writable
device, omit --output to update the working file as a new edit.
  ferry restore notes "meeting notes.md" --version ID
  ferry sync notes

In place, omitting --version selects the newest available copy.`,

	"trash": `ferry trash GROUP

List recorded deletions with local history and any local backups made
on read-only devices.

  ferry trash notes --json

Check deleted for a file's revision ID or local_backups for Path and Hash.
Use ferry help restore to export a copy. To review a pending deletion
before it spreads, use ferry deletions GROUP.`,

	"deletions": `ferry deletions GROUP [--confirm ID | --cancel ID]

Inspect local pending changes and deletion requests from other devices.
  ferry deletions notes --json

Check ID, Paths and Blocked. If a folder or mount is missing, reconnect
it first. Ordinary deletions can propagate on a scan after 60 seconds.
Large batches and removal of all indexed files need owner approval.

On the owner, choose one action for the reviewed batch.
  ferry deletions notes --cancel ID     Reject the batch
  ferry deletions notes --confirm ID    Propagate these deletions

Sync and verify both copies. Use ferry help restore for past deletions.`,

	"conflicts": `ferry conflicts GROUP

List unresolved edits. Ferry keeps competing versions when it cannot
merge them automatically.

  ferry conflicts notes --json

Compare the files in each entry's paths. Keep a backup before choosing
a version. Use the entry's id and see ferry help resolve.`,

	"resolve": `ferry resolve GROUP ID (--use-file PATH | --keep-both)

On a writable device, use ferry conflicts GROUP --json. Compare all
variants and back them up. Select one listed relative path, or merge
your edits into that file first. It becomes the shared version.

  ferry resolve notes ID --use-file "meeting notes.md"
  ferry sync notes
  ferry conflicts notes

Use the current conflict id and an exact path from paths. If another
variant changed, list conflicts again and review the new contents.`,

	"ignore": `ferry ignore explain GROUP PATH
ferry ignore publish GROUP

Check a file against active exclusions or publish the owner's shared
.ferryignore rules. For local exclusions edit ignore in config.yaml
with Ferry stopped. Filters cannot remove copies already shared.

  ferry help ignore explain
  ferry help ignore publish`,

	"ignore explain": `ferry ignore explain GROUP PATH

Check a path relative to the group root against active rules.
  ferry ignore explain notes draft.md --json

An empty rule means no exclusion matched. Check built-in exclusions,
the group's shared rules and local settings on each device. If the owner
edited .ferryignore, publish the changes before testing again.`,

	"ignore publish": `ferry ignore publish GROUP

On the owner, put one pattern per line in .ferryignore at the group root.
For example, *.bak excludes backup files and private/ excludes directories
named private. Review the rules before publishing them to group members.

  ferry ignore publish notes
  ferry sync notes
  ferry ignore explain notes draft.bak

Existing copies can remain. Use separate groups to restrict access.`,

	"recovery": `ferry recovery export GROUP --output FILE
ferry recovery import GROUP PATH --input FILE --peer HOST

Prepare for loss of the owner while it is still available. The export
grants owner authority and contains no file backup. Keep it private.
You also need a trusted surviving member with current files.

  ferry help recovery export
  ferry help recovery import

For a single deleted or changed file use ferry help restore instead.`,

	"recovery export": `ferry recovery export GROUP --output FILE

On the owner, choose a new file in an existing private directory outside
all synced folders. Replace "$OUT" with that file's path.

  ferry recovery export notes --output "$OUT"

Store the file securely offline. Anyone with it can claim ownership.
Never give it to a peer or paste it into chat. Back up files separately.`,

	"recovery import": `ferry recovery import GROUP PATH --input FILE --peer HOST

Only after losing the owner, initialize a replacement with a fresh identity
and the right transport. Choose an empty destination and a trusted online
surviving member with current files. HOST is its Tailscale host or SSH alias.

  ferry recovery import notes "$FOLDER" --input "$EXPORT" --peer HOST
  ferry sync notes --timeout 5m
  ferry status notes --json

Use your private recovery export for --input. The new membership starts
with only the replacement and the selected survivor. Verify content and
keys before enrolling other devices again.`,
}
