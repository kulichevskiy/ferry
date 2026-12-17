package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Only the interactive SSH login or local control socket can invoke these
// operations. No incoming network frame can select a local filesystem path.
type setupRequest struct {
	Relay                                                 bool
	Action, Group, Path, Device, Owner, Stamp, Trust, Key string
	Rules                                                 []string
	Policy                                                *policy
}
type location struct {
	Key, Device, Path, Stamp string
	Files                    map[string]string
	Exists, Running, Joined  bool
	Port                     int
	Error                    string
}

func bridgeMain() int {
	home, e := stateHome(os.Getenv("FERRY_HOME"))
	var q setupRequest
	if e == nil {
		e = json.NewDecoder(io.LimitReader(os.Stdin, 8<<20)).Decode(&q)
	}
	if e == nil && q.Action == "prepare" {
		if _, err := os.Lstat(filepath.Join(home, "config.yaml")); errors.Is(err, os.ErrNotExist) {
			if _, err = os.Lstat(filepath.Join(home, "device.key")); !errors.Is(err, os.ErrNotExist) {
				e = errors.New("incomplete profile. Preserve the existing key")
			}
			if e == nil {
				e = initHome(home, q.Device, 7417, transportSSH)
			}
		}
	}
	if e != nil {
		fmt.Println(string(encode(location{Error: e.Error()})))
		return 1
	}
	b, c := runCLI(home, []string{"bridge-rpc", "--input-json", string(encode(q))})
	fmt.Println(string(b))
	return c
}

func (a *app) setupLocation(q setupRequest) (location, error) {
	loc := location{Key: a.key, Device: a.cfg.Name, Running: a.address != "", Port: a.cfg.Port}
	if !validGroup(q.Group) || !validHash(q.Owner) || q.Owner == a.key {
		return loc, denied
	}
	var roots []string
	for k, g := range a.groups {
		if k != q.Group {
			roots = append(roots, g.Path)
		}
	}
	path, e := checkFolderPath(q.Path, a.home, roots)
	if e != nil {
		return loc, e
	}
	loc.Path = path
	if g := a.groups[q.Group]; g != nil {
		if g.Policy.Owner != q.Owner || g.Path != path || g.Initial || g.Paused || g.Policy.Members[a.key].Role == "" {
			return loc, errors.New("group already exists with different settings")
		}
		loc.Joined = true
	}
	g := newGroup(path)
	g.Policy.Rules = q.Rules
	st, e := os.Lstat(path)
	if e == nil {
		if !st.IsDir() {
			return loc, errors.New("expected a directory")
		}
		loc.Exists = true
		loc.Files, e = a.inventory(q.Group, g)
		if e != nil {
			return loc, e
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return loc, e
	}
	loc.Stamp = hash(encode([]any{loc.Key, loc.Device, path, g.RootID, loc.Exists, loc.Files, loc.Joined, q.Rules, a.book.Devices[q.Owner]}))
	return loc, nil
}

func (a *app) inventory(name string, g *group) (map[string]string, error) {
	// Reuse the production scanner without caching, advancing history or
	// adding preview content to the object store.
	copyGroup := *g
	probe := &app{home: a.home, cfg: a.cfg, groups: map[string]*group{name: &copyGroup}}
	files, e := probe.readSnapshot(name, false)
	if e != nil {
		return nil, e
	}
	out := map[string]string{}
	for p, f := range files {
		out[p] = f.Hash
	}
	return out, nil
}
func (a *app) bridgeCommand(payload string) (result, int, error) {
	var q setupRequest
	if e := json.Unmarshal([]byte(payload), &q); e != nil {
		return nil, 2, e
	}
	if q.Action == "prepare" {
		info := result{"name": a.cfg.Name, "key": a.key, "running": a.address != "", "version": version, "port": a.cfg.Port}
		if runtime.GOOS == "linux" && !loopback() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			b, e := exec.CommandContext(ctx, "loginctl", "show-user", "-p", "Linger", "--value").Output()
			if e == nil {
				info["linger"] = strings.TrimSpace(string(b)) == "yes"
			}
		}
		return info, 0, nil
	}
	if q.Action != "preview" && q.Action != "attach" {
		return nil, 2, errors.New("unknown setup operation")
	}
	loc, e := a.setupLocation(q)
	if e != nil {
		return nil, 1, e
	}
	if !a.ssh() && (!a.book.Alternate || !strings.HasPrefix(a.altAddress, "127.0.0.1:")) {
		return nil, 5, errors.New("SSH needs a loopback listener. On the remote Tailscale device, review and run ferry device alternate on, then check ferry device before retrying")
	}
	if !a.ssh() {
		loc.Running = a.altAddress != ""
	} else if addr, _, _ := net.SplitHostPort(a.address); addr != "127.0.0.1" {
		loc.Running = false
	}
	if q.Action == "attach" && !loc.Running {
		return nil, 5, errors.New("remote SSH listener is unavailable. Start Ferry and review the plan again")
	}
	var trust trustDirectory
	if q.Trust != "" {
		trust, e = a.resolveTrust(q.Trust)
		if e != nil {
			return nil, 2, e
		}
		loc.Stamp = hash(encode([]any{loc.Stamp, trust}))
	}
	if q.Action == "attach" {
		p := q.Policy
		if p == nil || !p.valid() || p.Owner != q.Owner || p.Members[a.key].Name != a.cfg.Name || q.Key != a.key || loc.Stamp != q.Stamp {
			return nil, 5, errors.New("remote plan changed")
		}
		if existing := a.groups[q.Group]; existing != nil {
			if existing.Policy.ID != p.ID {
				return nil, 6, denied
			}
			if e = a.adopt(q.Group, p, q.Owner); e != nil {
				return nil, 6, e
			}
		} else {
			if p.Members[a.key].Role == read && len(loc.Files) > 0 {
				return nil, 5, errors.New("choose an empty folder for read-only access")
			}
			if !loc.Exists {
				if e = os.MkdirAll(filepath.Dir(loc.Path), 0700); e == nil {
					e = os.Mkdir(loc.Path, 0700)
				}
				if e != nil {
					return nil, 1, e
				}
			}
			path, err := a.folder(loc.Path)
			if err != nil || path != loc.Path {
				return nil, 1, errors.New("remote root changed")
			}
			g := newGroup(path)
			g.Policy = *p
			g.OwnerKey = q.Owner
			files, err := a.inventory(q.Group, g)
			if err != nil || len(files) != len(loc.Files) || loc.Exists && hash(encode(files)) != hash(encode(loc.Files)) {
				return nil, 5, errors.New("remote contents changed")
			}
			if _, err = inspectFolder(path); err != nil {
				return nil, 1, err
			}
			a.groups[q.Group] = g
			if err = a.refresh(q.Group); err != nil {
				delete(a.groups, q.Group)
				return nil, 1, err
			}
		}
		if q.Relay {
			a.book.Relay = true
		}
		d := a.book.Devices[q.Owner]
		d.Name = p.Members[q.Owner].Name
		if q.Trust != "" {
			d.Trust, d.TrustID = trust.Path, trust.ID
		}
		a.book.Devices[q.Owner] = d
		if e = a.saveBook(); e != nil {
			return nil, 1, e
		}
	}
	return result{"location": loc}, 0, nil
}

func (a *app) remoteSetup(host string, q setupRequest, session bool) (location, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := a.cfg
	if session {
		c.session = sessionPath(a.home, host)
	}
	b, err := sshRun(ctx, c, host, remotePath+"exec ferry bridge", encode(q), false)
	var r struct {
		Location location
		Error    string
	}
	if json.Unmarshal(b, &r) == nil && r.Error != "" {
		return location{}, errors.New(display(r.Error))
	}
	if err != nil {
		return location{}, fmt.Errorf("SSH setup failed. Check ferry provision and SSH login: %w", err)
	}
	if !validHash(r.Location.Key) || r.Location.Device == "" || r.Location.Key == a.key || display(r.Location.Device) != r.Location.Device || len(r.Location.Device) > 128 {
		return location{}, errors.New("invalid remote identity")
	}
	return r.Location, nil
}
func previewCounts(local, remote map[string]string) result {
	send, receive, same, conflicts := 0, 0, 0, 0
	for p, h := range local {
		switch remote[p] {
		case "":
			send++
		case h:
			same++
		default:
			conflicts++
		}
	}
	for p := range remote {
		if local[p] == "" {
			receive++
		}
	}
	return result{"send": send, "receive": receive, "unchanged": same, "conflicts": conflicts}
}
func (a *app) connect(args []string, opt options) (result, int, error) {
	if len(args) != 1 || opt["--yes"] != "" || opt["--read-only"] != "" && opt["--read-write"] != "" {
		return nil, 2, errors.New("connect HOST --group GROUP --dry-run or --apply-plan ID")
	}
	host := args[0]
	if _, _, e := parseSSHTarget(host, a.cfg.Port); e != nil {
		return nil, 2, e
	}
	name, e := a.groupName(nil, opt)
	if e != nil {
		return nil, 2, e
	}
	g := a.groups[name]
	if g.Policy.Owner != a.key || g.Paused || g.Initial {
		return nil, 6, denied
	}
	role := write
	if opt["--read-only"] != "" {
		role = read
	}
	path := opt["--path"]
	var expected string
	for k, d := range a.book.Devices {
		if d.SSH == host {
			expected = k
			if path == "" && d.Base != "" {
				path = strings.TrimSuffix(d.Base, "/") + "/" + name
			}
		}
	}
	if path == "" {
		path = "~/" + name
	}
	if !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, "/") {
		return nil, 2, errors.New("choose an absolute remote path or ~/folder")
	}
	q := setupRequest{Action: "preview", Group: name, Path: path, Owner: a.key, Rules: g.Policy.Rules, Relay: opt["--relay"] != "", Trust: opt["--trust"]}
	loc, e := a.remoteSetup(host, q, opt["--session"] != "")
	if e != nil {
		return nil, 3, e
	}
	if expected != "" && loc.Key != expected || opt["--key"] != "" && loc.Key != opt["--key"] {
		return nil, 6, errors.New("device identity changed")
	}
	if role == read && len(loc.Files) > 0 && !loc.Joined {
		return nil, 5, errors.New("read-only needs an empty destination")
	}
	for k, m := range g.Policy.Members {
		if m.Name == loc.Device && k != loc.Key {
			return nil, 2, errors.New("duplicate device name")
		}
	}
	if m, ok := g.Policy.Members[loc.Key]; ok && (m.Name != loc.Device || m.Role != role) {
		return nil, 5, errors.New("existing device or permissions differ")
	}
	local, e := a.inventory(name, g)
	if e != nil {
		return nil, 1, e
	}
	id := hash(encode([]any{version, q, loc, host, role, g.Policy, local, g.RootID, opt["--base"]}))
	out := previewCounts(local, loc.Files)
	out["plan"] = id
	out["device"] = loc.Device
	out["key"] = loc.Key
	out["owner"] = a.key
	out["path"] = loc.Path
	out["group"] = name
	out["role"] = role
	out["running"] = loc.Running
	out["exists"] = loc.Exists
	out["files"] = len(loc.Files)
	if opt["--dry-run"] != "" {
		return out, 0, nil
	}
	if opt["--apply-plan"] != id {
		return out, 5, errors.New("review the keys and plan before connecting")
	}
	if !loc.Running {
		return out, 5, errors.New("start the remote Ferry service or ferry run first")
	}
	// Test the actual data path (including the selected port and pinned key)
	// before handing a signed membership to the management channel.
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	l, e := a.dialDirect(ctx, host, loc.Key, true)
	if e != nil {
		return out, 3, fmt.Errorf("cannot reach the remote Ferry listener over SSH. Check forwarding and the Ferry port: %w", e)
	}
	l.Close()
	p := freeze(g.Policy)
	if _, ok := p.Members[loc.Key]; !ok {
		p.Members[loc.Key] = member{loc.Device, "", role}
		a.sign(p)
	}
	q.Action = "attach"
	q.Stamp = loc.Stamp
	q.Key = loc.Key
	q.Policy = p
	remote, e := a.remoteSetup(host, q, opt["--session"] != "")
	if e != nil {
		return out, 1, e
	}
	if remote.Key != loc.Key {
		return out, 6, denied
	}
	d := a.book.Devices[loc.Key]
	d.Name = loc.Device
	d.SSH = host
	d.NoSSH = false
	if q.Relay {
		d.Relay = true
	}
	if opt["--base"] != "" {
		d.Base = opt["--base"]
	}
	a.book.Devices[loc.Key] = d
	if e = a.saveBook(); e != nil {
		return out, 1, e
	}
	g.Policy = *p
	a.disconnect(name)
	if e = a.save(name); e != nil {
		return out, 1, e
	}
	a.notify()
	out["connected"] = true
	v, c, err := a.syncGroup(name, options{"--require": loc.Device, "--timeout": "2m", "only": loc.Key})
	out["sync"] = v
	return out, c, err
}
