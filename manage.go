package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (a *app) remember(g *group) {
	for k, m := range g.Policy.Members {
		if k == a.key {
			continue
		}
		d := a.book.Devices[k]
		d.Name = m.Name
		if g.SSH != nil && g.SSH.Key == k && d.SSH == "" {
			d.SSH = g.SSH.Target
		}
		if !a.ssh() && k == g.firstPeer() {
			// A signed rebind supersedes the address used for enrollment.
			// Retain the inferred route for relays and other shared groups.
			if m.Address != "" {
				d.InferredTailnet = m.Address
			} else if d.InferredTailnet == "" {
				d.InferredTailnet = g.OwnerAddress
			}
		}
		a.book.Devices[k] = d
	}
}
func validBase(path string) error {
	if path == "" || path == "ask" {
		return nil
	}
	if !filepath.IsAbs(expand(path)) || path == "~/" || strings.ContainsAny(path, "\r\n") {
		return errors.New("choose a dedicated absolute directory or ~/subdirectory")
	}
	return nil
}
func (a *app) deviceCommand(pos []string, opt options) (result, int, error) {
	args := pos[1:]
	if pos[0] == "device" && len(args) == 0 {
		return result{"devices": a.book.Devices, "relay": a.book.Relay, "alternate": a.book.Alternate, "alternate_listener": a.altAddress}, 0, nil
	}
	if len(args) == 0 {
		return nil, 2, errors.New("missing device or group")
	}
	if pos[0] == "route" {
		g := a.groups[args[0]]
		if g == nil {
			return nil, 2, errors.New("unknown group")
		}
		mode := opt["--mode"]
		if mode == "" {
			return result{"routing": g.Routing, "actual": g.Actual}, 0, nil
		}
		if !slices.Contains([]string{"auto", "direct", "relay"}, mode) {
			return nil, 2, errors.New("choose auto, direct or relay")
		}
		via := opt["--via"]
		if mode == "relay" || via != "" {
			id, e := a.deviceKey(via)
			if e != nil || !a.book.Devices[id].Relay || mode == "direct" {
				return nil, 2, errors.New("select an enabled relay")
			}
			via = id
		}
		a.disconnect(args[0])
		g.Routing = routePreference{mode, via}
		g.Actual = nil
		a.notify()
		return result{"routing": g.Routing}, 0, a.save(args[0])
	}
	if pos[0] == "device" && len(args) == 2 && (args[0] == "relay" || args[0] == "alternate") {
		if args[1] != "on" && args[1] != "off" {
			return nil, 2, errors.New("expected on or off")
		}
		enable := args[1] == "on"
		if args[0] == "relay" {
			a.book.Relay = enable
		} else {
			a.book.Alternate = enable
		}
		return result{args[0]: enable}, 0, a.saveBook()
	}
	id, err := a.deviceKey(args[0])
	if err != nil {
		return nil, 2, err
	}
	d := a.book.Devices[id]
	switch pos[0] {
	case "trust":
		base, e := a.resolveTrust(opt["--path"])
		if e != nil {
			return nil, 2, e
		}
		return a.grantTrust(id, base)
	case "disconnect":
		for _, g := range a.groups {
			if g.Policy.Members[id].Role != "" && g.Policy.Owner != a.key {
				return nil, 6, errors.New("cannot revoke on groups owned by someone else")
			}
		}
		var removed []string
		for _, n := range slices.Sorted(maps.Keys(a.groups)) {
			g := a.groups[n]
			if g.Policy.Members[id].Role == "" {
				continue
			}
			if g.Policy.Owner == a.key {
				if _, code, e := a.permissions(n, "revoke", id, nil); e != nil {
					return nil, code, e
				}
			} else {
				return nil, 6, errors.New("only the owner can revoke access. Pause shared groups instead")
			}
			removed = append(removed, n)
		}
		delete(a.book.Devices, id)
		a.notify()
		return result{"disconnected": d.Name, "groups": removed, "kept_files": true, "ssh": d.SSH}, 0, a.saveBook()
	case "device":
		if len(args) == 1 {
			return result{"key": id, "device": d}, 0, nil
		}
		switch args[1] {
		case "base":
			base := opt["--path"]
			if base != "~" && !strings.HasPrefix(base, "~/") && !strings.HasPrefix(base, "/") {
				return nil, 2, errors.New("expected absolute base")
			}
			d.Base = base
		case "ssh", "tailscale":
			target := opt["--target"]
			if target == "" {
				return nil, 2, errors.New("missing --target")
			}
			if target != "off" {
				if args[1] == "ssh" {
					if _, _, e := parseSSHTarget(target, a.cfg.Port); e != nil {
						return nil, 2, e
					}
				}
				if display(target) != target {
					return nil, 2, errors.New("invalid target")
				}
			} else {
				target = ""
			}
			if args[1] == "ssh" {
				d.NoSSH = target == ""
				d.SSH = target
			} else {
				d.NoTailnet = target == ""
				d.Tailnet = target
			}
		case "relay":
			if len(args) != 3 || args[2] != "on" && args[2] != "off" {
				return nil, 2, errors.New("expected on or off")
			}
			d.Relay = args[2] == "on"
		case "role":
			n := opt["--group"]
			g := a.groups[n]
			if g == nil || g.Policy.Owner != a.key || g.Policy.Members[id].Role == "" {
				return nil, 6, denied
			}
			if (opt["--read-only"] == "") == (opt["--read-write"] == "") {
				return nil, 2, errors.New("choose a role")
			}
			m := g.Policy.Members[id]
			if opt["--read-only"] != "" {
				for rid, r := range g.Revisions {
					if r.Author == id {
						if g.Policy.Accepted == nil {
							g.Policy.Accepted = map[string]bool{}
						}
						g.Policy.Accepted[rid] = true
					}
				}
				m.Role = read
			} else {
				m.Role = write
			}
			g.Policy.Members[id] = m
			a.sign(&g.Policy)
			a.disconnect(n)
			a.notify()
			return result{"role": m.Role}, 0, a.save(n)
		default:
			return nil, 2, fmt.Errorf("unknown device setting %q", args[1])
		}
	default:
		return nil, 2, errors.New("unknown device action")
	}
	a.book.Devices[id] = d
	a.notify()
	return result{"key": id, "device": d}, 0, a.saveBook()
}

type trustDirectory struct{ Path, ID string }

func (a *app) resolveTrust(path string) (trustDirectory, error) {
	if path == "ask" {
		return trustDirectory{Path: "ask"}, nil
	}
	if path == "" || validBase(path) != nil {
		return trustDirectory{}, errors.New("choose ask or a dedicated absolute folder")
	}
	canonical, e := filepath.EvalSymlinks(expand(path))
	home, _ := os.UserHomeDir()
	home, _ = filepath.EvalSymlinks(home)
	state, err := filepath.EvalSymlinks(a.home)
	if e != nil || err != nil || overlaps(canonical, state) || canonical == home || filepath.Dir(canonical) == canonical {
		return trustDirectory{}, errors.New("use an existing dedicated directory outside state")
	}
	st, e := os.Lstat(canonical)
	id := fileIdentity(canonical)
	if e != nil || !st.IsDir() || id == "" {
		return trustDirectory{}, errors.New("invalid trust directory")
	}
	return trustDirectory{canonical, id}, nil
}

func (a *app) grantTrust(id string, base trustDirectory) (result, int, error) {
	d := a.book.Devices[id]
	d.Trust, d.TrustID = base.Path, base.ID
	a.book.Devices[id] = d
	a.notify()
	return result{"key": id, "device": d}, 0, a.saveBook()
}
