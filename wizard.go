package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// A deferred owner has no device key, listener or shared files yet.
type setupDraft struct{ Device, Folder, Group string }
type setupFolder struct {
	Path            string
	Paused, Initial bool
}

func (w *wizard) call(dst any, args ...string) error {
	b, code := runCLI(w.home, args)
	if code != 0 {
		var r struct{ Error string }
		if json.Unmarshal(b, &r) == nil && r.Error != "" {
			return errors.New(r.Error)
		}
		return fmt.Errorf("ferry %s exited with code %d", args[0], code)
	}
	if dst != nil {
		return json.Unmarshal(b, dst)
	}
	return nil
}

func (w *wizard) run() error {
	fmt.Fprintln(w.out, w.paint("1;36", "⚓ Ahoy! Welcome to Ferry."))
	var cfg config
	var draft setupDraft
	draftPath := filepath.Join(w.home, "setup.json")
	var state struct{ Folders map[string]setupFolder }
	var roots []string
	configData, e := os.ReadFile(filepath.Join(w.home, "config.yaml"))
	existing := e == nil
	if existing {
		if err := yaml.Unmarshal(configData, &cfg); err != nil {
			return err
		}
		if err := cfg.validateTransport(); err != nil {
			return err
		}
		if err := w.call(&state, "status"); err != nil {
			return err
		}
		w.ok(fmt.Sprintf("Using %s · %s · %d groups", cfg.Name, cfg.Transport, len(state.Folders)))
		var owned, paused []string
		var r struct{ Requests map[string]map[string]request }
		if err := w.call(&r, "requests"); err != nil {
			return err
		}
		for _, n := range slices.Sorted(maps.Keys(state.Folders)) {
			g := state.Folders[n]
			roots = append(roots, g.Path)
			if _, ok := r.Requests[n]; ok && !g.Paused {
				owned = append(owned, n)
			}
			if g.Paused && g.Initial {
				paused = append(paused, n)
			}
		}
		if len(roots) > 0 {
			items := []string{"Set up another folder"}
			for _, n := range owned {
				items = append(items, "Connect a device to "+n)
			}
			for _, n := range paused {
				items = append(items, "Review unfinished setup for "+n)
			}
			items = append(items, "Exit")
			idx, err := w.choose("What would you like to do?", items...)
			if err != nil {
				return err
			}
			switch {
			case idx == len(items)-1:
				return nil
			case idx == 0:
			case idx <= len(owned):
				return w.owner(owned[idx-1])
			default:
				return w.resume(paused[idx-1-len(owned)])
			}
		}
	} else {
		if !errors.Is(e, fs.ErrNotExist) {
			return e
		}
		if st, err := os.Lstat(w.home); err == nil && !st.IsDir() {
			return errors.New("invalid Ferry state directory")
		}
		for _, name := range []string{"device.key", "state.db", "config.yaml"} {
			if _, err := os.Lstat(filepath.Join(w.home, name)); !errors.Is(err, fs.ErrNotExist) {
				return errors.New("incomplete Ferry state. Check your configuration before continuing")
			}
		}
		if data, err := os.ReadFile(draftPath); err == nil {
			if e = json.Unmarshal(data, &draft); e != nil {
				return e
			}
			w.info("Continuing a saved setup. Review the folder and settings.")
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if draft.Device == "" {
			draft.Device, _ = os.Hostname()
		}
		for {
			cfg.Name, e = w.ask("What should we call this device?", draft.Device, false)
			if e != nil {
				return e
			}
			if len(cfg.Name) <= 128 {
				break
			}
			w.warn("Device names must fit in 128 bytes.")
		}
		w.ok("Device · " + cfg.Name)
	}
	return w.configure(cfg, state.Folders, draft, roots)
}
func (w *wizard) configure(cfg config, groups map[string]setupFolder, draft setupDraft, roots []string) error {
	existing := cfg.Transport != ""
	draftPath := filepath.Join(w.home, "setup.json")
	report, err := w.folder(draft.Folder, roots)
	if err != nil {
		return err
	}
	choice, err := w.choose("Is this folder already shared through Ferry?", "No, start a new sync", "Yes, join an existing sync", "Join through an existing member")
	if err != nil {
		return err
	}
	joining := choice != 0
	if joining && w.running() {
		return errors.New("stop ferry run or the local Ferry service before joining, then run ferry init again to review the first sync")
	}
	connectNow, waitNow := false, false
	if !joining {
		i, e := w.choose("How would you like to continue?", "Connect a device", "Wait for an access request", "Set up later")
		if e != nil {
			return e
		}
		connectNow = i == 0
		waitNow = i == 1
		if !existing {
			cfg.Transport = transportSSH
			if i == 2 {
				cfg.Transport = ""
			}
		}
		if waitNow && !existing {
			transport, e := w.choose("Receive requests over", "Tailscale", "SSH to this computer")
			if e != nil {
				return e
			}
			cfg.Transport = []string{transportTailscale, transportSSH}[transport]
		}
	} else if !existing {
		i, e := w.choose("Reach the other device via", "SSH", "Tailscale")
		if e != nil {
			return e
		}
		cfg.Transport = []string{transportSSH, transportTailscale}[i]
	}
	var target string
	if joining {
		label := "Owner's Tailscale host"
		if cfg.Transport == transportSSH {
			w.info("Use a trusted SSH alias or user@host with key-based login and TCP forwarding.")
			label = "SSH host"
		}
		target, err = w.ask(label, "", false)
		if err != nil {
			return err
		}
	}
	def := filepath.Base(report.path)
	if draft.Group != "" && report.path == draft.Folder {
		def = draft.Group
	}
	if !validGroup(def) {
		def = ""
	}
	prompt := "Group name"
	if joining {
		prompt = "Group name on the owner"
	}
	var name string
	for {
		name, err = w.ask(prompt, def, false)
		if err != nil {
			return err
		}
		if _, ok := groups[name]; validGroup(name) && !ok {
			break
		}
		w.warn("Choose a portable, unused name without path separators.")
		def = ""
	}
	if !existing && cfg.Transport == "" {
		if err = os.MkdirAll(w.home, 0700); err != nil {
			return err
		}
		if err = exclusive(draftPath, encode(setupDraft{cfg.Name, report.path, name})); err != nil {
			if errors.Is(err, fs.ErrExist) {
				w.info("Keeping your previous draft. Run ferry init when ready.")
				return nil
			}
			return err
		}
		w.ok("Setup saved. Run ferry init when ready. Nothing is shared yet.")
		return nil
	}
	if report.files > 0 || report.ignored > 0 || report.skipped > 0 {
		yes, e := w.confirm("This folder contains files. Do you have a separate backup and want to continue?")
		if e != nil {
			return e
		}
		if !yes {
			w.info("Stopped before sharing files.")
			return nil
		}
	}
	if rootIdentity(report.path) != report.rootID || report.rootID == "" {
		return errors.New("folder changed during setup. Scan it again")
	}
	if !existing {
		if err = initHome(w.home, cfg.Name, 7417, cfg.Transport); err != nil {
			return err
		}
		if draft.Folder != "" {
			if err = os.Remove(draftPath); err != nil {
				return err
			}
		}
		w.ok("Created a private device key for " + cfg.Name)
	}
	if joining {
		if choice == 2 {
			owner, e := w.ask("Verified public key of the group owner", "", false)
			if e != nil {
				return e
			}
			if !validHash(owner) {
				return errors.New("invalid owner key")
			}
			return w.joinThrough(name, report.path, target, owner)
		}
		return w.join(name, report.path, target)
	}
	profile, e := w.profile(report.path)
	if e != nil {
		return e
	}
	var added struct {
		Files    int
		Warnings []string
	}
	if err = w.wait("Indexing files…", func() error { return w.call(&added, "add", name, report.path, "--profile", profile) }); err != nil {
		return err
	}
	w.ok(fmt.Sprintf("Group %s ready · %s indexed", name, counted(added.Files, "file")))
	if len(added.Warnings) > 0 {
		w.warn(fmt.Sprintf("Skipped %d items. Inspect ferry status before granting access.", len(added.Warnings)))
	}
	if connectNow {
		return w.pickDevice(name)
	}
	if waitNow {
		return w.owner(name)
	}
	return nil
}

func validGroup(n string) bool {
	return portable(n) && !strings.Contains(n, "/") && !strings.HasPrefix(n, "--") && n != "-h"
}

func (w *wizard) running() bool {
	if _, e := os.Lstat(controlPath(w.home)); e != nil {
		return false
	}
	_, code := forward(w.home, []string{"identity"}, nil)
	return code == 0
}

func (w *wizard) selectAccess(group string, r request) (string, error) {
	w.info("New device · " + r.Name + " · " + group)
	w.info("Request    " + r.ID)
	w.info("Public key " + r.Key)
	w.info("Compare the full key, name and request ID on the other device before granting access.")
	i, err := w.choose("Do the details match?", "Leave pending", "Match · Grant read & write", "Match · Grant read only", "Reject this request")
	if err != nil {
		return "", err
	}
	return []string{"", write, read, "reject"}[i], nil
}

func (w *wizard) reviewRequest(name string, r request) error {
	role, err := w.selectAccess(name, r)
	if err != nil {
		return err
	}
	if role == "" {
		w.info("Request left pending. Run ferry init to review it later.")
		return nil
	}
	// Revalidate the exact request under the daemon's lock. An older daemon
	// will reject this internal command instead of approving by ID alone.
	var b []byte
	var code int
	if w.running() {
		b, code = forward(w.home, []string{"setup-decision", name, r.ID}, options{"key": r.Key, "device": r.Name, "role": role})
	} else {
		app, e := openApp(w.home)
		if e != nil {
			return e
		}
		defer app.close()
		b, code = app.command([]string{"setup-decision", name, r.ID}, options{"key": r.Key, "device": r.Name, "role": role})
	}
	if code != 0 {
		var msg struct{ Error string }
		_ = json.Unmarshal(b, &msg)
		return fmt.Errorf("could not update access (%s). Check the running Ferry version and review the request again", msg.Error)
	}
	if role == "reject" {
		w.ok("Request rejected")
		return nil
	}
	w.ok("Access granted to " + r.Name + " · " + role)
	w.info("Review and confirm the first sync on the other device.")
	return nil
}

func (a *app) setupDecision(name, id string, opt options) (result, int, error) {
	g := a.groups[name]
	r, ok := g.Requests[id]
	if !ok || g.Policy.Owner != a.key || r.Key != opt["key"] || r.Name != opt["device"] || g.Paused {
		return nil, 6, denied
	}
	switch opt["role"] {
	case "reject":
		if g.Rejected == nil {
			g.Rejected = map[string]string{}
		}
		if len(g.Rejected) >= 128 {
			for k := range g.Rejected {
				delete(g.Rejected, k)
				break
			}
		}
		g.Rejected[r.Key] = id
		delete(g.Requests, id)
		return result{"rejected": id}, 0, a.save(name)
	case read, write:
		return a.permissions(name, "approve", id, options{"--" + opt["role"]: "true"})
	}
	return nil, 2, errors.New("invalid access decision")
}

func (w *wizard) pending(name string) (request, error) {
	var next request
	err := w.wait("Waiting for a device to connect…", func() error {
		for {
			data, code := forward(w.home, []string{"requests"}, nil)
			if code != 0 {
				return errors.New("Ferry stopped. Check ferry doctor and restart setup")
			}
			var r struct{ Requests map[string]map[string]request }
			if err := json.Unmarshal(data, &r); err != nil {
				return err
			}
			for _, req := range r.Requests[name] {
				next = req
				return nil
			}
			time.Sleep(time.Second)
		}
	})
	return next, err
}
