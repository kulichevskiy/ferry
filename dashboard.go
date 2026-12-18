package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type folderView struct {
	Actual                             map[string]string
	Routing                            routePreference
	Path, Owner, Self, Role, LastError string
	Members                            map[string]member
	Files                              int
	Initial, Paused                    bool
	Conflicts                          []json.RawMessage
	Pending                            *deletion
	Offline                            map[string]string
}

func (w *wizard) pick(title string, items []string) (string, error) {
	if len(items) == 0 {
		return "", errors.New("no matching items")
	}
	i, e := w.choose(title, append(items, "Back")...)
	if e != nil {
		return "", e
	}
	if i == len(items) {
		return "", nil
	}
	return items[i], nil
}
func (w *wizard) show(args ...string) error {
	var v result
	if e := w.call(&v, args...); e != nil {
		return e
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	for _, line := range strings.Split(string(b), "\n") {
		w.info(line)
	}
	return nil
}
func (w *wizard) dashboard() error {
	if _, e := os.Stat(filepath.Join(w.home, "config.yaml")); errors.Is(e, os.ErrNotExist) {
		return w.run()
	}
	if e := w.resumeConnect(); e != nil {
		w.warn(e.Error())
	}
	for {
		var state struct{ Folders map[string]folderView }
		if e := w.call(&state, "status"); e != nil {
			return e
		}
		if len(state.Folders) == 0 {
			return w.run()
		}
		names := slices.Sorted(maps.Keys(state.Folders))
		fmt.Fprintln(w.out, w.paint("1;36", "⚓ Ferry"))
		var act struct{ Events []alert }
		if w.call(&act, "events") == nil {
			for _, event := range act.Events {
				w.warn(fmt.Sprintf("%s · %d %s", event.Group, event.Count, event.Kind))
			}
		}
		var owners []string
		for _, n := range names {
			g := state.Folders[n]
			status := "Ready"
			switch {
			case g.Paused:
				status = "Paused"
			case g.Initial:
				status = "Waiting for approval"
			case len(g.Conflicts) > 0:
				status = counted(len(g.Conflicts), "conflict")
			case g.Pending != nil:
				status = "Review deletions"
			case g.LastError != "":
				status = "Needs attention"
			case len(g.Offline) > 0:
				status = "Peer offline"
			}
			if g.Owner == g.Self {
				owners = append(owners, n)
			}
			w.info(fmt.Sprintf("  %-18s %s · %s · %s", n, counted(g.Files, "file"), counted(len(g.Members), "device"), status))
		}
		items := []string{"Open a folder", "Sync everything", "Connect a device", "Add a folder", "Review access or resume setup", "Manage devices", "Check Ferry", "Exit"}
		i, e := w.choose("What would you like to do?", items...)
		if e != nil {
			return e
		}
		switch i {
		case 0, 2:
			choices := names
			if i == 2 {
				choices = owners
			}
			var n string
			if len(choices) == 1 {
				n = choices[0]
			} else {
				n, e = w.pick("Which folder?", choices)
			}
			if e == nil && n != "" {
				if i == 0 {
					e = w.folderMenu(n, state.Folders[n])
				} else {
					e = w.pickDevice(n)
				}
			}
		case 1:
			e = w.show("sync")
		case 3:
			var roots []string
			groups := map[string]setupFolder{}
			for n, g := range state.Folders {
				roots = append(roots, g.Path)
				groups[n] = setupFolder{g.Path, g.Paused, g.Initial}
			}
			var id struct{ Name string }
			var info struct{ Transport string }
			e = w.call(&id, "identity")
			if e == nil {
				e = w.call(&info, "status", names[0])
			}
			if e == nil {
				e = w.configure(config{Name: id.Name, Transport: info.Transport}, groups, setupDraft{}, roots)
			}
		case 4:
			e = w.reviewInbox()
		case 5:
			e = w.connections()
		case 6:
			e = w.doctorMenu()
		default:
			return nil
		}
		if errors.Is(e, io.EOF) {
			return e
		}
		if e != nil {
			w.warn(e.Error())
		}
	}
}

func (w *wizard) folderMenu(n string, g folderView) error {
	w.info(n + " · " + g.Path)
	for _, k := range slices.Sorted(maps.Keys(g.Members)) {
		m := g.Members[k]
		label := m.Role
		if k == g.Owner {
			label = "Owner"
		}
		if k == g.Self {
			label += " · This device"
		}
		if route := g.Actual[k]; route != "" {
			label += " · " + route
		}
		w.info("  " + m.Name + " · " + label)
	}
	pause := "pause"
	if g.Paused {
		pause = "resume"
	}
	i, e := w.choose("Folder actions", "Sync now", "Connect a device", "Test synchronization", "Conflicts", "Restore files", "Review deletions", strings.ToUpper(pause[:1])+pause[1:], "Connection preference", "Folder settings", "Back")
	if e != nil {
		return e
	}
	switch i {
	case 0:
		return w.show("sync", n)
	case 1:
		return w.pickDevice(n)
	case 2:
		var names []string
		for k, m := range g.Members {
			if k != g.Self {
				names = append(names, m.Name)
			}
		}
		slices.Sort(names)
		peer, e := w.pick("Test a temporary file with", names)
		if e != nil || peer == "" {
			return e
		}
		return w.testDevice(n, peer)
	case 3:
		return w.conflictMenu(n)
	case 4:
		return w.restoreMenu(n)
	case 5:
		return w.deletionMenu(n)
	case 8:
		return w.folderSettings(n, g.Path)
	case 6:
		if g.Initial {
			return errors.New("review unfinished setup before resuming")
		}
		return w.show(pause, n)
	case 7:
		return w.routeMenu(n)
	}
	return nil
}
func (w *wizard) testDevice(n, peer string) error {
	var res struct {
		Elapsed int64 `json:"elapsed_ms"`
	}
	if e := w.wait("Checking a temporary file in both directions…", func() error { return w.call(&res, "test", n, "--peer", peer) }); e != nil {
		return e
	}
	w.ok(fmt.Sprintf("Round trip with %s · %d ms · test files removed", peer, res.Elapsed))
	return nil
}
func (w *wizard) pickDevice(n string) error {
	for {
		var d struct{ Devices []destination }
		if e := w.call(&d, "discover"); e != nil {
			return e
		}
		items := []string{}
		for _, v := range d.Devices {
			items = append(items, v.Host+" · "+v.Kind)
		}
		items = append(items, "Enter an SSH address", "Refresh", "Wait for a request", "Set up later")
		i, e := w.choose("Connect a device to "+n, items...)
		if e != nil {
			return e
		}
		var addr string
		switch i - len(d.Devices) {
		case 0:
			addr, e = w.ask("SSH alias or user@host", "", false)
		case 1:
			continue
		case 2:
			return w.owner(n)
		case 3:
			return nil
		default:
			target := d.Devices[i]
			addr = target.Host
			if target.Key != "" {
				j, err := w.choose("Known device · "+target.Host, "Invite now or when online", "Configure via SSH", "Back")
				if err != nil {
					return err
				}
				if j == 0 {
					return w.queueInvite(n, target.Key, target.Host)
				}
				if j == 2 {
					continue
				}
			}
			if target.Kind == "Paired" {
				addr, e = w.ask("Verified SSH alias or user@host", "", false)
			}
			if target.Kind == "Tailscale" {
				j, err := w.choose("How should "+addr+" connect?", "Set up via SSH on this host", "Wait for a request", "Back")
				if err != nil {
					return err
				}
				if j == 1 {
					var state struct{ Transport string }
					if e = w.call(&state, "status", n); e != nil {
						return e
					}
					if state.Transport == transportSSH {
						if err = w.call(nil, "device", "alternate", "on"); err != nil {
							return err
						}
					}
					return w.owner(n)
				}
				if j == 2 {
					continue
				}
				addr, e = w.ask("Verified SSH alias or user@host", "", false)
			}
		}
		if e != nil {
			return e
		}
		if e = w.connectWithResume(n, addr); e != nil {
			return e
		}
		again, e := w.confirm("Connect another device to " + n + "?")
		if !again || e != nil {
			return e
		}
	}
}

func (w *wizard) provision(host, method, question string, extra ...string) (result, error) {
	args := append([]string{"provision", host, "--method", method, "--local"}, extra...)
	if w.session {
		args = append(args, "--session")
	}
	var r result
	if e := w.call(&r, append(args, "--dry-run")...); e != nil {
		return nil, e
	}
	if method == "inspect" {
		return r, nil
	}
	if question != "" {
		ok, e := w.confirm(question)
		if e != nil {
			return nil, e
		}
		if !ok {
			return nil, errors.New("setup paused. Reopen Connect a device to continue")
		}
	}
	plan, ok := r["plan"].(string)
	if !ok {
		return nil, errors.New("missing setup plan")
	}
	e := w.call(&r, append(args, "--apply-plan", plan)...)
	return r, e
}

const stopBeforeUpgrade = "the remote Ferry service is active. Run ferry service stop on that device before updating. This pauses all its groups. Reopen Ferry here and choose Continue setup"

func (w *wizard) connectHost(n, host string) error {
	closeLogin, e := w.login(host)
	if e != nil {
		return e
	}
	defer closeLogin()
	r, e := w.provision(host, "inspect", "")
	if e != nil {
		return e
	}
	w.ok("SSH connection established")
	if r["installed"] != version {
		method, _ := r["recommended"].(string)
		opts := []string{method}
		if r["installed"] != "" {
			if r["service_active"] == true {
				return fmt.Errorf("%s · Ferry %v · %s", host, r["installed"], stopBeforeUpgrade)
			}
			if method == "custom" {
				return errors.New("update the existing custom installation and restart its service first")
			}
			w.warn("Found Ferry " + fmt.Sprint(r["installed"]) + ". Stop its service before updating.")
		} else {
			for _, m := range []string{"brew", "apt", "binary"} {
				if m != method {
					opts = append(opts, m)
				}
			}
		}
		chosen, e := w.pick("Install or update Ferry on "+host+"? APT adds the repository system-wide.", opts)
		if e != nil || chosen == "" {
			return e
		}
		if _, e = w.provision(host, chosen, "Install "+version+" via "+chosen+" on "+host+"?"); e != nil {
			return e
		}
	}
	name, _, _ := strings.Cut(host, ":")
	if _, value, ok := strings.Cut(name, "@"); ok {
		name = value
	}
	r, e = w.provision(host, "prepare", "Initialize or reuse the Ferry device on "+host+"?", "--name", name)
	if e != nil {
		return e
	}
	info, ok := r["remote"].(map[string]any)
	if !ok || info["version"] != version {
		return errors.New("remote service version differs. Restart the matching service")
	}
	w.ok(fmt.Sprintf("%v · %s", info["name"], version))
	if info["running"] != true || !w.running() {
		i, e := w.choose("Enable automatic sync on both devices?", "Yes, use matching user services", "Manual · start ferry run on the server", "Cancel")
		if e != nil || i == 2 {
			return e
		}
		if i == 0 {
			if info["running"] != true {
				if _, e = w.provision(host, "service", ""); e != nil {
					return e
				}
			}
			if !w.running() {
				if e = ensureService(w.home); e != nil {
					return e
				}
			}
			w.ok("User services running")
			if info["linger"] == false {
				yes, e := w.confirm("Keep the server user service running after logout and reboot via loginctl?")
				if e != nil {
					return e
				}
				if yes {
					if _, e = w.provision(host, "linger", ""); e != nil {
						return e
					}
				}
			}
		}
	}
	if w.session {
		if _, e = w.provision(host, "key", "Install a dedicated SSH key restricted to the Ferry listener?"); e != nil {
			return e
		}
	}
	relay, e := w.confirm("Allow this server to relay encrypted traffic between authorized devices?")
	if e != nil {
		return e
	}
	args := []string{"connect", host, "--group", n, "--key", fmt.Sprint(info["key"])}
	for {
		if relay && !slices.Contains(args, "--relay") {
			args = append(args, "--relay")
		}
		if w.session && !slices.Contains(args, "--session") {
			args = append(args, "--session")
		}
		var p struct {
			Plan, Key, Device, Owner, Path, Role       string
			Files, Send, Receive, Conflicts, Unchanged int
			Running                                    bool
		}
		if e = w.wait("Checking both folders…", func() error { return w.call(&p, append(args, "--dry-run")...) }); e != nil {
			return e
		}
		w.info(fmt.Sprintf("⚓ %s · %s · %s · %s", p.Device, n, p.Path, p.Role))
		w.info("Owner key  " + p.Owner)
		w.info("Peer key   " + p.Key)
		w.info(fmt.Sprintf("↑ %d send · ↓ %d receive · %d unchanged · %d conflicts", p.Send, p.Receive, p.Unchanged, p.Conflicts))
		if !p.Running {
			w.warn("Start ferry run on the server before connecting.")
		}
		i, e := w.choose("Check both keys and backups before sharing", "Connect and start syncing", "Customize settings", "Cancel")
		if e != nil || i == 2 {
			return e
		}
		if i == 1 {
			path, e := w.ask("Remote folder", p.Path, false)
			if e != nil {
				return e
			}
			j, e := w.choose("Access", "Read & write", "Read only")
			if e != nil {
				return e
			}
			base, e := w.ask("Default base for future folders", "~", false)
			if e != nil {
				return e
			}
			trust, e := w.ask("Remote setup · ask or an existing dedicated directory", "ask", false)
			if e != nil {
				return e
			}
			args = append([]string{"connect", host, "--group", n, "--key", p.Key, "--path", path, "--base", base, "--trust", trust}, []string{"--read-write", "--read-only"}[j])
			continue
		}
		if !p.Running {
			continue
		}
		if p.Files > 0 {
			ok, e := w.confirm("Merge this existing folder after checking independent backups?")
			if e != nil || !ok {
				return e
			}
		}
		var connected result
		if e = w.wait("Connecting and synchronizing…", func() error { return w.call(&connected, append(args, "--apply-plan", p.Plan)...) }); e != nil {
			return e
		}
		w.ok("Welcome aboard, " + p.Device + "!")
		if p.Role == write {
			ok, e := w.confirm("Test synchronization with a temporary file?")
			if e != nil {
				return e
			}
			if ok {
				return w.testDevice(n, p.Device)
			}
		}
		return nil
	}
}
