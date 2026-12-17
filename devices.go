package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Local only. In particular an advertised address is never an SSH argument.
type knownDevice struct {
	InferredTailnet                           string // Signed first-peer route or bootstrap, never a user override.
	NoSSH, NoTailnet                          bool
	TrustID                                   string
	Relay                                     bool
	Name, SSH, Tailnet, Base, Trust, Identity string
}
type deviceBook struct {
	Incoming         map[string]invitation
	Relay, Alternate bool

	Devices map[string]knownDevice
	Quiet   bool
}

func (a *app) loadBook() error {
	if _, e := a.db.Exec("CREATE TABLE IF NOT EXISTS local_settings(id INTEGER PRIMARY KEY, data BLOB NOT NULL)"); e != nil {
		return e
	}
	var b []byte
	a.book.Devices = map[string]knownDevice{}
	e := a.db.QueryRow("SELECT data FROM local_settings WHERE id=1").Scan(&b)
	if errors.Is(e, sql.ErrNoRows) {
		return sql.ErrNoRows
	}
	if e != nil {
		return e
	}
	return json.Unmarshal(b, &a.book)
}
func (a *app) saveBook() error {
	_, e := a.db.Exec("INSERT OR REPLACE INTO local_settings(id,data) VALUES(1,?)", encode(a.book))
	return e
}
func (a *app) groupName(args []string, opt options) (string, error) {
	n := opt["--group"]
	if len(args) == 1 {
		n = args[0]
	}
	if n == "" && len(a.groups) == 1 {
		for k := range a.groups {
			n = k
		}
	}
	if len(args) > 1 || a.groups[n] == nil {
		return "", errors.New("select one existing group")
	}
	return n, nil
}
func (a *app) syncAll(opt options) (result, int, error) {
	if opt["--apply-plan"] != "" || opt["--dry-run"] != "" {
		return nil, 2, errors.New("select a group for planning")
	}
	out := result{}
	code := 0
	for _, n := range slices.Sorted(maps.Keys(a.groups)) {
		if a.groups[n].Paused {
			out[n] = "paused"
			continue
		}
		v, c, e := a.syncGroup(n, opt)
		if e != nil {
			out[n] = result{"error": e.Error(), "result": v}
		} else {
			out[n] = v
		}
		code = max(code, c)
	}
	return result{"groups": out}, code, nil
}

type destination struct{ Host, Kind, Key string }

func sshAliases(path string) []string {
	f, e := os.Open(path)
	if e != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		parts := strings.Fields(strings.Replace(line, "=", " ", 1))
		if len(parts) < 2 || !strings.EqualFold(parts[0], "Host") {
			continue
		}
		for _, h := range parts[1:] {
			if sshDestination.MatchString(h) {
				out = append(out, h)
			}
		}
	}
	return out
}
func (a *app) discover() (result, int, error) {
	var list []destination
	used := map[string]bool{}
	add := func(h, k, id string) {
		if h != "" && !used[k+" "+h] {
			list = append(list, destination{h, k, id})
			used[k+" "+h] = true
		}
	}
	for _, id := range slices.Sorted(maps.Keys(a.book.Devices)) {
		d := a.book.Devices[id]
		add(d.SSH, "SSH", id)
		if d.SSH == "" {
			if d.Tailnet != "" {
				add(d.Tailnet, "Tailscale", id)
			} else {
				add(d.Name, "Paired", id)
			}
		}
	}
	if !loopback() {
		home, _ := os.UserHomeDir()
		path := a.cfg.SSHConfig
		if path == "" {
			path = filepath.Join(home, ".ssh", "config")
		}
		for _, h := range sshAliases(path) {
			add(h, "SSH", "")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		n, _ := a.tailnet(ctx)
		for _, ip := range n.Online {
			label := ip
			for _, h := range slices.Sorted(maps.Keys(n.Peers)) {
				if n.Peers[h] == ip && h != ip && !strings.Contains(h, ".") {
					label = h
					break
				}
			}
			add(label, "Tailscale", "")
		}
	}
	return result{"devices": list}, 0, nil
}

// Bind automation approvals to the complete local operation and relevant state.
// Explicit interactive and v0.2 commands continue to work without plan flags.
func (a *app) plannedCommand(pos []string, opt options) (result, int, error) {
	action := pos[0]
	if action == "connect" {
		return a.localCommand(pos, opt)
	}
	if opt["--yes"] != "" && action != "test" && action != "sync" && action != "status" && action != "discover" {
		return nil, 2, errors.New("--yes cannot approve this action")
	}
	if action == "sync" && opt["--apply-plan"] != "" && len(pos) == 2 && a.groups[pos[1]] != nil && !a.groups[pos[1]].Initial {
		return nil, 5, errors.New("initial plan already applied or stale")
	}
	if action == "sync" || opt["--dry-run"] == "" && opt["--apply-plan"] == "" {
		return a.localCommand(pos, opt)
	}
	switch action {
	case "approve", "revoke", "deletions", "resolve", "restore", "pause", "resume", "ignore", "doctor", "device", "settings", "route", "invite", "accept", "disconnect", "trust":
	default:
		return nil, 2, errors.New("this action does not support a plan")
	}
	flags := maps.Clone(opt)
	for _, k := range []string{"--json", "--apply-plan", "--dry-run"} {
		delete(flags, k)
	}
	state := map[string]any{}
	for name, g := range a.groups {
		state[name] = []any{g.Policy, g.Requests, g.Disk, g.Pending, g.Proposals, g.Paused, g.Profile, g.Path, g.RootID, g.Routing, g.Offers, g.Retention, g.LocalRules}
	}
	if (action == "restore" || action == "resolve" || action == "ignore" || action == "settings" || action == "deletions") && len(pos) >= 2 {
		name := pos[1]
		if name == "publish" && len(pos) > 2 {
			name = pos[2]
		}
		if g := a.groups[name]; g != nil {
			files, e := a.inventory(name, g)
			if e != nil {
				return nil, 1, e
			}
			rules, e := readRules(g)
			if e != nil {
				return nil, 1, e
			}
			state[name] = []any{state[name], files, rules}
		}
	}
	var loc location
	var settings result
	if action == "settings" && len(pos) == 2 {
		preview := maps.Clone(flags)
		preview["--dry-run"] = "true"
		v, c, e := a.settings(pos[1], preview)
		if e != nil {
			return nil, c, e
		}
		settings = v
	}

	if action == "accept" {
		if len(pos) != 2 {
			return nil, 2, errors.New("accept ID --path PATH")
		}
		v, ok := a.book.Incoming[pos[1]]
		if !ok {
			return nil, 5, errors.New("unknown invitation")
		}
		path := opt["--path"]
		if path == "" {
			path = "~/" + v.Name
		}
		var e error
		loc, e = a.setupLocation(setupRequest{Group: v.Name, Owner: v.Sender, Path: path, Rules: v.Policy.Rules})
		if e != nil {
			return nil, 1, e
		}
	}
	var trust trustDirectory
	var recipient string
	if action == "trust" {
		if len(pos) != 2 {
			return nil, 2, errors.New("trust DEVICE --path ask|DIRECTORY")
		}
		var e error
		recipient, e = a.deviceKey(pos[1])
		if e != nil {
			return nil, 2, e
		}
		trust, e = a.resolveTrust(flags["--path"])
		if e != nil {
			return nil, 5, e
		}
	}
	plan := hash(encode([]any{version, a.key, pos, flags, a.book, state, loc.Stamp, settings, trust}))
	out := result{"plan": plan, "command": pos, "options": flags, "device": a.cfg.Name}
	if action == "trust" {
		out["path"], out["directory_id"] = trust.Path, trust.ID
	}
	if settings != nil {
		out["preview"] = settings
	}
	if action == "accept" {
		out["path"] = loc.Path
		out["files"] = len(loc.Files)
	}
	if opt["--dry-run"] != "" {
		return out, 0, nil
	}
	if opt["--apply-plan"] != plan {
		return nil, 5, errors.New("plan changed. Review again")
	}
	if action == "trust" {
		// Save exactly the identity that was checked, without following the path again.
		return a.grantTrust(recipient, trust)
	}
	return a.localCommand(pos, opt)
}
func onePeer(g *group, self, name string) (string, error) {
	id := ""
	for k, m := range g.Policy.Members {
		if k != self && (name == "" || name == m.Name || name == k) {
			if id != "" {
				return "", errors.New("choose one peer by key or name")
			}
			id = k
		}
	}
	if id == "" {
		return "", fmt.Errorf("unknown peer %q", name)
	}
	return id, nil
}
