package main

import (
	"errors"
	"maps"
	"path/filepath"
	"strings"
)

// A legacy device:inode pin contains no proof of the volume. Rebinding
// always needs local operator review and the exclusive profile lock.
func (a *app) repairRoot(args []string, opt options) (result, int, error) {
	if len(args) != 1 || (opt["--dry-run"] == "" && opt["--apply-plan"] == "") {
		return nil, 2, errors.New("use repair-root GROUP --dry-run then --apply-plan ID")
	}
	for k := range opt {
		if k != "--json" && k != "--dry-run" && k != "--apply-plan" {
			return nil, 2, errors.New("unsupported repair-root option")
		}
	}
	name := args[0]
	g := a.groups[name]
	if g == nil {
		return nil, 2, errors.New("unknown group")
	}
	if g.Initial || g.Pending != nil || len(g.Applying) != 0 || len(g.Disk) == 0 {
		return nil, 5, errors.New("need an established, nonempty index without pending filesystem changes")
	}
	canonical, err := filepath.EvalSymlinks(g.Path)
	if err != nil || canonical != g.Path || !filepath.IsAbs(g.Path) {
		return nil, 5, errors.New("restore the original folder path without links")
	}
	r, current, stable, err := inspectRoot(g.Path)
	if err != nil {
		return nil, 5, err
	}
	defer r.Close()
	if stable == "" || !deviceChanged(g.RootID, current) {
		return nil, 5, errors.New("repair requires a legacy device number change, the original directory inode and a volume UUID")
	}

	// Read without a cache, writing objects, advancing revisions or changing
	// the active group's root, even if the caller supplied a stale plan.
	next := *g
	next.RootID = stable
	probe := &app{home: a.home, cfg: a.cfg, groups: map[string]*group{name: &next}}
	files, err := probe.readSnapshot(name, false)
	if err != nil {
		return nil, 5, err
	}
	mismatch := errors.New("folder does not match the saved index. Verify the original volume and backups")
	if len(files) != len(g.Disk) {
		return nil, 5, mismatch
	}
	oldDev, _, _ := strings.Cut(g.RootID, ":")
	newDev, _, _ := strings.Cut(current, ":")
	for p, old := range g.Disk {
		file, ok := files[p]
		dev, ino, _ := strings.Cut(old.Inode, ":")
		if !ok || file.Hash != old.Hash || dev != oldDev || ino == "" || file.Inode != newDev+":"+ino {
			return nil, 5, mismatch
		}
	}
	if rootIdentity(g.Path) != stable {
		return nil, 5, errRootChanged
	}
	plan := hash(encode([]any{version, a.key, name, g.Path, g.Policy, g.RootID, stable, g.Paused, g.Disk, files}))
	out := result{"group": name, "path": g.Path, "files": len(files), "paused": g.Paused, "plan": plan}
	if opt["--dry-run"] != "" {
		return out, 0, nil
	}
	if opt["--apply-plan"] != plan {
		return nil, 5, errors.New("root repair plan changed. Review again")
	}
	// Keep the group paused if it was paused. Update only local identities
	// and diagnostics. In particular do not create or publish any revisions.
	next.Disk = maps.Clone(g.Disk)
	for p, file := range files {
		old := next.Disk[p]
		old.Inode = file.Inode
		next.Disk[p] = old
	}
	if next.LastError == "folder root unavailable or changed; synchronization paused" || next.LastError == errDeviceChanged.Error() {
		next.LastError = ""
	}
	a.groups[name] = &next
	if err := a.save(name); err != nil {
		a.groups[name] = g
		return nil, 1, err
	}
	out["repaired"] = true
	return out, 0, nil
}
