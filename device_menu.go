package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

func (w *wizard) reviewAction(question string, args ...string) error {
	var plan struct {
		Plan, Path string
		Files      int
	}
	if e := w.call(&plan, append(args, "--dry-run")...); e != nil {
		return e
	}
	if len(args) > 0 && args[0] == "trust" {
		w.info("Setup permission · " + plan.Path)
	} else if plan.Path != "" {
		w.info(fmt.Sprintf("%s · %d local files", plan.Path, plan.Files))
	}
	ok, e := w.confirm(question)
	if e != nil || !ok {
		return e
	}
	if e = w.call(nil, append(args, "--apply-plan", plan.Plan)...); e != nil {
		return e
	}
	w.ok("Saved")
	return nil
}
func (w *wizard) connections() error {
	var v struct {
		Devices          map[string]knownDevice
		Relay, Alternate bool
	}
	if e := w.call(&v, "device"); e != nil {
		return e
	}
	keys := slices.Sorted(maps.Keys(v.Devices))
	items := []string{}
	for _, k := range keys {
		items = append(items, v.Devices[k].Name+" · "+k[:min(12, len(k))])
	}
	toggle := func(on bool) string {
		if on {
			return "off"
		}
		return "on"
	}
	i, e := w.choose("Devices", append(items, "Turn relay hosting "+toggle(v.Relay), "Turn secondary listener "+toggle(v.Alternate), "Back")...)
	if e != nil {
		return e
	}
	if i == len(keys) {
		return w.reviewAction("Change relay hosting for authorized members?", "device", "relay", toggle(v.Relay))
	}
	if i == len(keys)+1 {
		return w.reviewAction("Change availability over the second transport?", "device", "alternate", toggle(v.Alternate))
	}
	if i >= len(keys) {
		return nil
	}
	k := keys[i]
	d := v.Devices[k]
	w.info(d.Name + " · " + k)
	tail := d.Tailnet
	if d.NoTailnet {
		tail = "off"
	} else if tail == "" && d.InferredTailnet != "" {
		tail = d.InferredTailnet + " (automatic)"
	}
	w.info("SSH · " + d.SSH + "   Tailscale · " + tail)
	i, e = w.choose("Manage device", "Share another folder", "Edit access", "Stop sharing a folder", "Change remote base", "Remote setup permissions", "SSH route", "Tailscale route", "Turn relay use "+toggle(d.Relay), "Disconnect device", "Back")
	if e != nil {
		return e
	}
	switch i {
	case 0, 1, 2:
		var v struct{ Folders map[string]folderView }
		if e = w.call(&v, "status"); e != nil {
			return e
		}
		var folders []string
		for n, g := range v.Folders {
			if g.Owner == g.Self && (g.Members[k].Role == "") == (i == 0) {
				folders = append(folders, n)
			}
		}
		slices.Sort(folders)
		n, e := w.pick("Select a folder", folders)
		if e != nil || n == "" {
			return e
		}
		if i == 0 {
			return w.queueInvite(n, k, d.Name)
		}
		if i == 2 {
			return w.reviewAction("Revoke access to "+n+" and keep all copies?", "revoke", n, k)
		}
		role, e := w.pick("Choose access", []string{write, read})
		if e != nil || role == "" {
			return e
		}
		return w.reviewAction("Change access to "+n+"?", "device", k, "role", "--group", n, "--"+role)
	case 3:
		p, e := w.ask("Remote base for future folders", "~", false)
		if e != nil {
			return e
		}
		return w.reviewAction("Use "+p+" for future folders?", "device", k, "base", "--path", p)
	case 4:
		p, e := w.ask("Allow new folders in an existing dedicated directory, or ask each time", "ask", true)
		if e != nil {
			return e
		}
		return w.reviewAction("Apply this permission for "+d.Name+"?", "trust", k, "--path", p)
	case 5, 6:
		p, e := w.ask("Trusted host or off", "", false)
		if e != nil {
			return e
		}
		return w.reviewAction("Save route for this key?", "device", k, []string{"ssh", "tailscale"}[i-5], "--target", p)
	case 7:
		return w.reviewAction("Change relay access via "+d.Name+"?", "device", k, "relay", toggle(d.Relay))
	case 8:
		ok, e := w.confirm("Revoke access to all owned folders and keep all copies?")
		if e != nil || !ok {
			return e
		}
		if e = w.call(nil, "disconnect", k); e != nil {
			return e
		}
		if d.SSH != "" {
			if _, e = os.Stat(identityFile(w.home, d.SSH)); e == nil {
				_, e = w.provision(d.SSH, "remove-key", "Remove the dedicated Ferry key from this SSH account?")
				return e
			}
		}
		w.ok("Disconnected · files kept")
	}
	return nil
}
func (w *wizard) queueInvite(n, k, label string) error {
	w.info(label + " · " + k)
	role, e := w.pick("Choose access", []string{write, read})
	if e != nil || role == "" {
		return e
	}
	return w.reviewAction("Share "+n+" with "+label+" when reachable?", "invite", n, k, "--"+role)
}
func (w *wizard) reviewInbox() error {
	var box struct {
		Incoming map[string]invitation
		Outgoing map[string]map[string]string
	}
	if e := w.call(&box, "invitations"); e != nil {
		return e
	}
	var items []string
	var tasks []func() error
	add := func(label string, fn func() error) { items = append(items, label); tasks = append(tasks, fn) }
	for id, v := range box.Incoming {
		add("Review folder · "+v.Name, func() error {
			w.info("Owner · " + v.Sender)
			w.info("Invitation · " + id)
			p, e := w.ask("Local folder", "~/"+v.Name, true)
			if e != nil {
				return e
			}
			return w.reviewAction("Verified the owner key and backups? Accept and merge?", "accept", id, "--path", p)
		})
	}
	for n, targets := range box.Outgoing {
		for k, id := range targets {
			add("Cancel pending share · "+n+" · "+k, func() error { return w.reviewAction("Cancel this share?", "invite", n, k, "--cancel", id) })
		}
	}
	var req struct{ Requests map[string]map[string]request }
	if e := w.call(&req, "requests"); e != nil {
		return e
	}
	for n, rs := range req.Requests {
		for _, r := range rs {
			add("Review access · "+n+" · "+r.Name, func() error { return w.reviewRequest(n, r) })
		}
	}
	var v struct{ Folders map[string]folderView }
	if e := w.call(&v, "status"); e != nil {
		return e
	}
	for n, g := range v.Folders {
		if g.Initial && g.Paused {
			add("Resume "+n, func() error { return w.resume(n) })
		}
	}
	add("Wait for a device or resume setup", w.run)
	i, e := w.choose("Requests and setup", append(items, "Back")...)
	if e != nil || i == len(items) {
		return e
	}
	return tasks[i]()
}
func (w *wizard) routeMenu(n string) error {
	choice, e := w.pick("Connection preference", []string{"Automatic", "Direct only", "Always via a relay"})
	if e != nil || choice == "" {
		return e
	}
	mode := strings.ToLower(strings.Fields(choice)[0])
	args := []string{"route", n, "--mode"}
	if choice == "Always via a relay" {
		var d struct{ Devices map[string]knownDevice }
		if e = w.call(&d, "device"); e != nil {
			return e
		}
		var relays []string
		for _, v := range d.Devices {
			if v.Relay {
				relays = append(relays, v.Name)
			}
		}
		if len(relays) == 0 {
			return errors.New("enable a relay in Manage devices first")
		}
		via, e := w.pick("Choose relay", relays)
		if e != nil || via == "" {
			return e
		}
		args = append(args, "relay", "--via", via)
	} else {
		if mode == "automatic" {
			mode = "auto"
		}
		args = append(args, mode)
	}
	return w.reviewAction("Apply connection preference?", args...)
}
