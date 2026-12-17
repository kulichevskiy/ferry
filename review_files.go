package main

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pmezard/go-difflib/difflib"
)

func (a *app) previewText(id string) (string, error) {
	if !validHash(id) {
		return "", errors.New("invalid object")
	}
	st, e := os.Stat(a.object(id))
	if e != nil {
		return "", e
	}
	if st.Size() > 2<<20 {
		return "", errors.New("preview limited to 2 MiB. Export a copy instead")
	}
	data, e := os.ReadFile(a.object(id))
	if e != nil {
		return "", e
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || bytes.Count(data, []byte("\n")) > 20000 {
		return "", errors.New("binary or large file. Export a copy instead")
	}
	if hash(data) != id {
		return "", errors.New("stored content failed integrity check")
	}
	return string(data), nil
}
func (a *app) filePreview(g *group, path string, o options) (result, int, error) {
	if id := o["--version"]; id != "" {
		for _, r := range history(a, g, path) {
			if r.ID == id {
				s, e := a.previewText(r.Hash)
				if e != nil {
					return nil, 1, e
				}
				return result{"text": s, "path": path, "id": id}, 0, nil
			}
		}
		return nil, 2, errors.New("version unavailable")
	}
	for _, c := range g.conflicts() {
		if c.ID != path {
			continue
		}
		left, right := c.Paths[0], c.Paths[1]
		if value := o["--use-file"]; value != "" {
			if !slices.Contains(c.Paths, value) || value == left {
				return nil, 2, errors.New("select a different variant")
			}
			right = value
		}
		l, e := a.previewText(g.Disk[left].Hash)
		if e != nil {
			return nil, 1, e
		}
		r, e := a.previewText(g.Disk[right].Hash)
		if e != nil {
			return nil, 1, e
		}
		diff, e := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{A: difflib.SplitLines(l), B: difflib.SplitLines(r), FromFile: left, ToFile: right, Context: 3})
		if e != nil {
			return nil, 1, e
		}
		return result{"text": diff, "conflict": path}, 0, nil
	}
	return nil, 5, errors.New("unknown conflict")
}
func (a *app) keepBoth(n string, c conflict) (result, int, error) {
	g := a.groups[n]
	if g.Paused || !g.writable(a.key) {
		return nil, 6, denied
	}
	files, e := a.snapshot(n)
	if e != nil {
		return nil, 1, e
	}
	for _, p := range c.Paths {
		if files[p].Hash == "" || files[p].Hash != g.Disk[p].Hash {
			return nil, 5, errors.New("conflict changed. Sync and review again")
		}
	}
	original := c.Paths[0]
	for _, p := range c.Paths {
		for _, id := range c.Heads {
			if g.Revisions[id].Path == p {
				original = p
				break
			}
		}
	}
	for _, p := range c.Paths {
		if p == original {
			a.record(g, p, files[p].Hash, c.File, c.Heads)
		} else {
			a.record(g, p, files[p].Hash, hash([]byte("keep:"+c.ID+":"+p)), nil)
		}
	}
	a.notify()
	return result{"kept": c.Paths}, 0, a.apply(n, maps.Clone(g.Disk))
}
func (w *wizard) conflictMenu(n string) error {
	var list struct{ Conflicts []conflict }
	if e := w.call(&list, "conflicts", n); e != nil {
		return e
	}
	if len(list.Conflicts) == 0 {
		w.ok("No conflicts")
		return nil
	}
	var items []string
	for _, c := range list.Conflicts {
		items = append(items, strings.Join(c.Paths, " · "))
	}
	i, e := w.choose("Conflicting copies", append(items, "Back")...)
	if e != nil || i == len(items) {
		return e
	}
	c := list.Conflicts[i]
	for {
		items = []string{"Show differences", "Keep all copies as separate files"}
		for _, p := range c.Paths {
			items = append(items, "Keep "+p)
		}
		j, e := w.choose("Resolve conflict", append(items, "Decide later")...)
		if e != nil || j == len(items) {
			return e
		}
		if j == 0 {
			var res struct{ Text string }
			if e = w.call(&res, "preview", n, c.ID); e != nil {
				w.warn(e.Error())
				continue
			}
			for _, s := range strings.Split(res.Text, "\n") {
				w.info(s)
			}
			continue
		}
		args := []string{"resolve", n, c.ID}
		if j == 1 {
			args = append(args, "--keep-both")
		} else {
			args = append(args, "--use-file", c.Paths[j-2])
		}
		return w.reviewAction("Apply this resolution to all copies?", args...)
	}
}
func (w *wizard) restoreMenu(n string) error {
	p, e := w.ask("Relative path including deleted files", "", false)
	if e != nil {
		return e
	}
	var history struct{ Versions []revision }
	if e = w.call(&history, "history", n, p); e != nil {
		return e
	}
	if len(history.Versions) == 0 {
		w.info("No versions available")
		return nil
	}
	items := []string{}
	for _, v := range history.Versions {
		items = append(items, time.Unix(0, v.Time).Format("2006-01-02 15:04:05")+" · "+v.Author[:12]+" · "+v.Path)
	}
	i, e := w.choose("Restore "+p, append(items, "Back")...)
	if e != nil || i == len(items) {
		return e
	}
	id := history.Versions[i].ID
	for {
		j, e := w.choose("Version history", "Preview", "Restore as a new version", "Save a copy outside synced folders", "Back")
		if e != nil || j == 3 {
			return e
		}
		if j == 0 {
			var res struct{ Text string }
			if e = w.call(&res, "preview", n, p, "--version", id); e != nil {
				w.warn(e.Error())
				continue
			}
			for _, s := range strings.Split(res.Text, "\n") {
				w.info(s)
			}
			continue
		}
		args := []string{"restore", n, p, "--version", id}
		if j == 2 {
			out, e := w.ask("Output file", "", true)
			if e != nil {
				return e
			}
			args = append(args, "--output", out)
		}
		return w.reviewAction("Restore the selected version?", args...)
	}
}
func (w *wizard) deletionMenu(n string) error {
	var res struct {
		Pending  *deletion
		Requests map[string]*deletion
	}
	if e := w.call(&res, "deletions", n); e != nil {
		return e
	}
	var batches []*deletion
	if res.Pending != nil {
		batches = append(batches, res.Pending)
	}
	for _, d := range res.Requests {
		batches = append(batches, d)
	}
	if len(batches) == 0 {
		w.ok("No pending deletions")
		return nil
	}
	for _, d := range batches {
		w.info(fmt.Sprintf("Deletion %s · %d files", d.ID, len(d.Paths)))
		for _, p := range slices.Sorted(maps.Keys(d.Paths)) {
			w.info("  " + p)
		}
		i, e := w.choose("Review these files", "Decide later", "Restore deleted files", "Confirm deletion")
		if e != nil {
			return e
		}
		if i > 0 {
			return w.reviewAction("Apply this decision?", "deletions", n, []string{"", "--cancel", "--confirm"}[i], d.ID)
		}
	}
	return nil
}
func (w *wizard) folderSettings(n, path string) error {
	var info struct {
		Profile string
		History int      `json:"history_days"`
		Rules   []string `json:"shared_rules"`
		Local   []string `json:"local_rules"`
		Warning string
	}
	if e := w.call(&info, "settings", n); e != nil {
		return e
	}
	w.info("Shared · " + strings.Join(info.Rules, ", "))
	w.info("Local · " + strings.Join(info.Local, ", "))
	if info.Warning != "" {
		w.warn(info.Warning)
	}
	i, e := w.choose("Folder settings", "Version history", "Change shared profile", "Replace extra local exclusions", "Reload .ferryignore", "Back")
	if e != nil || i == 4 {
		return e
	}
	args := []string{"settings", n}
	switch i {
	case 0:
		days, e := w.ask("Days to keep or forever", fmt.Sprint(info.History), false)
		if e != nil {
			return e
		}
		args = append(args, "--days", days)
	case 1:
		p, e := w.pick("Shared profile", []string{"general", "code", "photos", "obsidian", "obsidian-agent"})
		if e != nil || p == "" {
			return e
		}
		if p == "obsidian" && suggestedProfile(path) == "obsidian" {
			p, e = w.profile(path)
			if e != nil {
				return e
			}
			if p == "" {
				p = "general"
			}
		}
		args = append(args, "--profile", p)
	case 2:
		rules, e := w.ask("Patterns separated by commas or 'clear'", "", false)
		if e != nil {
			return e
		}
		if rules == "clear" {
			rules = ""
		}
		args = append(args, "--rules", strings.ReplaceAll(rules, ",", "\n"))
	case 3:
		return w.reviewAction("Publish these rules to all members?", "ignore", "publish", n)
	}
	var plan struct {
		Preview struct {
			Files    int
			Excluded []string
			Warning  string
		}
	}
	if e = w.call(&plan, append(args, "--dry-run")...); e != nil {
		return e
	}
	w.info(fmt.Sprintf("Preview · %d files", plan.Preview.Files))
	for _, p := range plan.Preview.Excluded {
		w.info("Exclude · " + p)
	}
	if plan.Preview.Warning != "" {
		w.warn(plan.Preview.Warning)
	}
	return w.reviewAction("Apply folder settings?", args...)
}
