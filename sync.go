package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

func (g *group) writable(key string) bool { return g.Policy.Members[key].Role == write }
func uniqueMove(files map[string]entry, current entry) string {
	for _, inode := range []bool{true, false} {
		var found string
		for p, old := range files {
			if inode && (old.Inode == "" || old.Inode != current.Inode) {
				continue
			}
			if !inode && old.Hash != current.Hash {
				continue
			}
			if found != "" {
				return ""
			}
			found = p
		}
		if found != "" {
			return found
		}
	}
	return ""
}
func (a *app) scan(name string) (map[string]entry, error) {
	g := a.groups[name]
	if g.Paused {
		return nil, errors.New("folder paused")
	}
	if _, ok := g.Policy.Members[a.key]; !ok {
		return nil, denied
	}
	files, e := a.snapshot(name)
	if e != nil {
		return nil, e
	}
	// Recover a partly installed snapshot. Unrecognized writes remain local edits.
	for p, v := range g.Applying {
		if files[p].Hash == v.Hash {
			if v.Hash == "" {
				delete(g.Disk, p)
			} else {
				g.Disk[p] = v
			}
		}
	}
	g.Applying = nil
	missing := map[string]entry{}
	for p, old := range g.Disk {
		if a.rule(name, p) != "" {
			delete(g.Disk, p)
			continue
		}
		if _, ok := files[p]; !ok {
			missing[p] = old
		}
	}
	if !g.writable(a.key) {
		for p, f := range files {
			if f.Hash != g.Disk[p].Hash {
				g.Backups = append(g.Backups, backup{p, f.Hash, time.Now().UnixNano()})
			}
		}
		return files, nil
	}
	// Match moved files only when the old path actually disappeared.
	occupied := map[string]string{}
	for p, f := range g.Disk {
		occupied[f.File] = p
	}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		f := files[p]
		old := g.Disk[p]
		if old.Hash == f.Hash {
			continue
		}
		if old.Hash == "" {
			if from := uniqueMove(missing, f); from != "" {
				old = missing[from]
				delete(missing, from)
				delete(g.Disk, from)
			}
		}
		original := p
		if len(old.Heads) > 0 {
			r := g.Revisions[old.Heads[0]]
			if p == conflictPath(r.Path, r.ID) {
				original = r.Path
			}
		}
		if old.File == "" {
			// A re-created path must supersede its previous tombstone.
			old.File = hash(encode([]string{g.Policy.ID, p}))
			if occupied[old.File] != "" && occupied[old.File] != p {
				old.File = hash(encode([]string{old.File, p, occupied[old.File]}))
			}
			if heads := g.KnownDeletes[p]; !g.Initial && len(heads) > 0 {
				old.File = g.Revisions[heads[0]].File
				old.Heads = heads
			}
		}
		occupied[old.File] = p
		next := a.record(g, original, f.Hash, old.File, old.Heads)
		next.Inode = f.Inode
		g.Disk[p] = next
	}
	if len(missing) == 0 {
		g.Pending = nil
	} else {
		if g.Pending == nil || hash(encode(missing)) != hash(encode(g.Pending.Paths)) {
			id := random()
			n := len(missing)
			blocked := n == len(g.Disk) || n >= a.cfg.DeleteCount || n >= 5 && n*100 >= len(g.Disk)*a.cfg.DeletePercent
			g.Pending = &deletion{id, missing, time.Now().UnixNano(), blocked}
		}
		if !g.Pending.Blocked && time.Since(time.Unix(0, g.Pending.Since)) >= time.Minute {
			a.removeBatch(g, g.Pending)
		}
	}
	return files, nil
}
func (a *app) removeBatch(g *group, d *deletion) {
	for p, old := range d.Paths {
		a.record(g, p, "", old.File, old.Heads)
		delete(g.Disk, p)
	}
	g.Pending = nil
}
func (a *app) target(name string) (map[string]entry, error) {
	g := a.groups[name]
	out := map[string]entry{}
	names := map[string]string{}
	g.KnownDeletes = map[string][]string{}
	for file, ids := range tips(g.Revisions) {
		live := []string{}
		for _, id := range ids {
			rev := g.Revisions[id]
			if rev.Hash != "" {
				live = append(live, id)
			} else {
				g.KnownDeletes[rev.Path] = ids
			}
		}
		if len(live) == 0 {
			continue
		}
		r := g.Revisions[live[0]]
		if a.rule(name, r.Path) != "" {
			continue
		}
		same := true
		for _, id := range live {
			v := g.Revisions[id]
			if v.Hash != r.Hash || v.Path != r.Path {
				same = false
			}
		}
		if same {
			live = live[:1]
		} else if len(live) == 2 && g.writable(a.key) {
			if p, h, ok := a.combine(g, live); ok {
				m := a.record(g, p, h, file, ids)
				live = m.Heads
				ids = m.Heads
			}
		}
		for i, id := range live {
			v := g.Revisions[id]
			if a.rule(name, v.Path) != "" {
				continue
			}
			p := v.Path
			heads := ids
			if len(live) > 1 {
				heads = []string{id}
			}
			if i != 0 {
				p = conflictPath(p, id)
			}
			if prev := names[fold(p)]; prev != "" {
				return nil, fmt.Errorf("two files map to %s and %s", prev, p)
			}
			if !portable(p) || !a.has(v.Hash) {
				return nil, fmt.Errorf("cannot materialize %s", p)
			}
			names[fold(p)] = p
			out[p] = entry{Hash: v.Hash, File: file, Heads: heads}
		}
	}
	return out, nil
}
func (a *app) apply(name string, actual map[string]entry) error {
	g := a.groups[name]
	target, e := a.target(name)
	if e != nil {
		return e
	}
	root, e := openRoot(g)
	if e != nil {
		return e
	}
	defer root.Close()
	actions := map[string]entry{}
	aliases := map[string]string{}
	for p := range actual {
		aliases[fold(p)] = p
	}
	for p := range target {
		if prev := aliases[fold(p)]; prev != "" && prev != p {
			return fmt.Errorf("case or Unicode alias: %s vs %s; use an intermediate name", prev, p)
		}
	}
	for p, v := range target {
		if g.Pending != nil && g.Pending.Paths[p].Hash == v.Hash {
			continue
		}
		if actual[p].Hash != v.Hash {
			actions[p] = v
		}
	}
	for p := range actual {
		if _, ok := target[p]; !ok {
			actions[p] = entry{}
		}
	}
	if len(actions) > 0 {
		g.Applying = actions
		if e = a.save(name); e != nil {
			return e
		}
	}
	// Install new content before removing obsolete names during a move.
	for _, removing := range []bool{false, true} {
		for p, v := range actions {
			if (v.Hash == "") != removing {
				continue
			}
			if e = a.replace(root, p, actual[p].Hash, v.Hash); e != nil {
				return e
			}
		}
	}
	for p, v := range target {
		if g.Pending != nil && g.Pending.Paths[p].Hash == v.Hash {
			v.Inode = g.Pending.Paths[p].Inode
		} else if x, ok := actual[p]; ok && x.Hash == v.Hash {
			v.Inode = x.Inode
		} else {
			v.Inode = fileIdentity(g.Path + "/" + p)
		}
		target[p] = v
	}
	g.Disk = target
	g.Applying = nil
	return a.save(name)
}
func (a *app) refresh(name string) error {
	files, e := a.scan(name)
	if e != nil {
		return e
	}
	return a.apply(name, files)
}

var denied = errors.New("folder access denied")

func history(a *app, g *group, p string) []revision {
	file := g.Disk[p].File
	rows := []revision{}
	for _, r := range g.Revisions {
		if (r.Path == p || file != "" && r.File == file) && a.has(r.Hash) && g.Seen[r.ID] >= a.since(g) {
			rows = append(rows, r)
		}
	}
	slices.SortFunc(rows, func(a, b revision) int { return time.Unix(0, b.Time).Compare(time.Unix(0, a.Time)) })
	return rows
}
func (a *app) restore(name, p, version string) error {
	g := a.groups[name]
	if !g.writable(a.key) {
		return denied
	}
	if e := a.refresh(name); e != nil {
		return e
	}
	for _, r := range history(a, g, p) {
		if version != "" && r.ID != version {
			continue
		}
		file := r.File
		if current := g.Disk[p]; current.File != "" {
			file = current.File
		}
		parents := tips(g.Revisions)[file]
		if len(parents) > 1 {
			return errors.New("resolve conflicts before restoring")
		}
		a.record(g, p, r.Hash, file, parents)
		g.Pending = nil
		return a.apply(name, g.Disk)
	}
	return errors.New("version unavailable")
}
func (a *app) deletions(name string, opt options) (result, int, error) {
	g := a.groups[name]
	if opt["--confirm"] == "" && opt["--cancel"] == "" {
		return result{"pending": g.Pending, "requests": g.Proposals}, 0, nil
	}
	if g.Policy.Owner != a.key {
		return nil, 6, denied
	}
	id := opt["--confirm"]
	approve := id != ""
	if !approve {
		id = opt["--cancel"]
	} else if opt["--cancel"] != "" {
		return nil, 2, errors.New("choose one action")
	}
	actual, e := a.scan(name)
	if e != nil {
		return nil, 1, e
	}
	if g.Pending != nil && g.Pending.ID == id {
		if approve {
			a.removeBatch(g, g.Pending)
		} else {
			g.Pending = nil
		}
	} else {
		var peer string
		for k, d := range g.Proposals {
			if d.ID == id && g.writable(k) {
				peer = k
			}
		}
		if peer == "" {
			return nil, 5, errors.New("unknown or stale deletion batch")
		}
		if approve {
			for p, old := range g.Proposals[peer].Paths {
				cur, ok := g.Disk[p]
				if !ok || cur.Hash != old.Hash || cur.File != old.File || !slices.Equal(cur.Heads, old.Heads) {
					return nil, 5, fmt.Errorf("file changed: %s", p)
				}
			}
			for p, old := range g.Proposals[peer].Paths {
				a.record(g, p, "", old.File, old.Heads)
			}
		}
		if g.Policy.Decisions == nil {
			g.Policy.Decisions = map[string]string{}
		}
		g.Policy.Decisions[peer] = id
		a.sign(&g.Policy)
		delete(g.Proposals, peer)
	}
	a.notify()
	return result{"batch": id, "deleted": approve}, 0, a.apply(name, actual)
}
