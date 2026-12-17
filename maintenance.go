package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (a *app) collect() error {
	keep := map[string]bool{}
	cutoff := a.cutoff()
	for name, g := range a.groups {
		retention := a.since(g)
		for h := range liveHashes(g.Revisions) {
			keep[h] = true
		}
		for _, r := range g.Revisions {
			if g.Seen[r.ID] >= retention {
				keep[r.Hash] = true
			}
		}
		for _, c := range g.conflicts() {
			for _, head := range c.Heads {
				for id := range ancestors(g, g.Revisions[head]) {
					keep[g.Revisions[id].Hash] = true
				}
			}
		}
		for _, file := range g.Disk {
			keep[file.Hash] = true
		}
		for _, file := range g.Applying {
			keep[file.Hash] = true
		}
		if g.Pending != nil {
			for _, file := range g.Pending.Paths {
				keep[file.Hash] = true
			}
		}
		backups := g.Backups[:0]
		for _, r := range g.Backups {
			if r.Time >= retention {
				keep[r.Hash] = true
				backups = append(backups, r)
			}
		}
		if len(backups) != len(g.Backups) {
			g.Backups = backups
			if e := a.save(name); e != nil {
				return e
			}
		}
	}
	files, e := os.ReadDir(filepath.Join(a.home, "objects"))
	if e != nil {
		return e
	}
	for _, f := range files {
		if keep[f.Name()] || !validHash(f.Name()) && !strings.HasPrefix(f.Name(), ".in-") {
			continue
		}
		st, e := f.Info()
		if e != nil {
			return e
		}
		if st.Mode().IsRegular() && st.ModTime().UnixNano() < cutoff {
			if e = os.Remove(a.object(f.Name())); e != nil {
				return e
			}
		}
	}
	return nil
}
func (a *app) extract(g *group, path, id, dest string) error {
	full, e := filepath.Abs(expand(dest))
	if e != nil {
		return e
	}
	dir, e := filepath.EvalSymlinks(filepath.Dir(full))
	if e != nil {
		return e
	}
	for _, other := range a.groups {
		if overlaps(other.Path, filepath.Join(dir, filepath.Base(full))) {
			return errors.New("export outside working folders")
		}
	}
	var h string
	for _, b := range g.Backups {
		if b.Path == path && b.Hash == id && b.Time >= a.since(g) {
			h = b.Hash
		}
	}
	for _, r := range history(a, g, path) {
		if r.ID == id {
			h = r.Hash
		}
	}
	if h == "" {
		return errors.New("unknown version")
	}
	f, e := os.Open(a.object(h))
	if e != nil {
		return e
	}
	defer f.Close()
	out, e := os.OpenFile(full, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	sum, e := digest(io.TeeReader(f, out))
	if e = errors.Join(e, out.Close()); e != nil || sum != h {
		os.Remove(full)
		return errors.New("export failed integrity check")
	}
	return nil
}
func (a *app) logEvent(group string, code int) {
	path := filepath.Join(a.home, "activity.log")
	if s, e := os.Stat(path); e == nil && s.Size() > 1<<20 {
		if os.Rename(path, path+".1") != nil {
			return
		}
	}
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if e != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s group=%s code=%d backups=%d\n", time.Now().UTC().Format(time.RFC3339), hash([]byte(group))[:8], code, len(a.groups[group].Backups))
}
func (a *app) diagnose(discover bool) (result, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	n, e := a.inspect(ctx)
	out := result{"transport": a.cfg.Transport, "listener_error": a.listenError, "watcher_error": a.watchError, "device": a.cfg.Name, "listening": a.address, "loopback": loopback()}
	if !a.ssh() {
		out["tailscale"] = n.IP
	}
	if e != nil {
		out["tailscale_error"] = e.Error()
	}
	if !discover {
		issues := map[string]string{}
		for name, g := range a.groups {
			root, err := openRoot(g)
			if err != nil {
				issues[name] = err.Error()
			} else {
				root.Close()
			}
			if g.LastError != "" {
				issues[name] = g.LastError
			}
		}
		out["folders"] = issues
		var bytes int64
		objects, _ := os.ReadDir(filepath.Join(a.home, "objects"))
		for _, f := range objects {
			if s, err := f.Info(); err == nil {
				bytes += s.Size()
			}
		}
		out["stored_bytes"] = bytes
		if len(issues) > 0 {
			return out, 1, errors.New("folder requires attention")
		}
		return out, 0, e
	}
	// No group names are disclosed during discovery.
	available := map[string]string{}
	addresses := map[string]bool{}
	for _, ip := range n.Peers {
		if ip != "" {
			addresses[ip] = true
		}
	}
	probeTimeout := 500 * time.Millisecond
	if a.ssh() {
		probeTimeout = 5 * time.Second
		for _, target := range a.cfg.SSHPeers {
			addresses[target] = true
		}
		for _, g := range a.groups {
			if g.SSH != nil && (g.JoinID != "" || g.Policy.Members[g.SSH.Key].Role != "") {
				addresses[g.SSH.Target] = true
			}
		}
	}
	for _, target := range slices.Sorted(maps.Keys(addresses)) {
		if ctx.Err() != nil {
			break
		}
		short, stop := context.WithTimeout(ctx, probeTimeout)
		conn, err := a.dial(short, target, "")
		if err == nil {
			if conn.send(frame{Kind: "hello"}) == nil {
				if f, err := conn.recv(); err == nil && f.Kind == "hello" {
					available[target] = f.Device + " " + conn.key
				}
			}
			conn.Close()
		}
		stop()
	}
	out["available"] = available
	return out, 0, e
}
