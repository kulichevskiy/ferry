package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"
)

func suggestedProfile(dir string) string {
	entries, e := os.ReadDir(dir)
	if e != nil {
		return ""
	}
	photos, total := 0, 0
	code := false
	for _, d := range entries {
		if d.Name() == ".obsidian" && d.IsDir() {
			return "obsidian"
		}
		switch d.Name() {
		case ".git", "go.mod", "Cargo.toml", "package.json", "pyproject.toml":
			code = true
		}
		if d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		total++
		switch strings.ToLower(filepath.Ext(d.Name())) {
		case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".heic", ".tif", ".tiff", ".avif":
			photos++
		}
	}
	if code {
		return "code"
	}
	if photos > 0 && photos*2 >= total {
		return "photos"
	}
	return ""
}

func profileRules(profile string) ([]string, error) {
	switch profile {
	case "", "general":
		return nil, nil
	case "code":
		return []string{".venv/", "venv/", "__pycache__/", "target/", "dist/", "build/", ".next/", ".cache/", "*.pyc"}, nil
	case "photos":
		return []string{".thumbnails/", "@eaDir/", "*.lrprev/", "*.lrcat-lock", "._*"}, nil
	case "obsidian-agent":
		return []string{".obsidian/"}, nil
	case "obsidian":
		profile = "obsidian:appearance,preferences"
	}
	parts, ok := strings.CutPrefix(profile, "obsidian:")
	if !ok {
		return nil, errors.New("unknown profile")
	}
	categories := strings.Split(parts, ",")
	for _, s := range categories {
		if !slices.Contains([]string{"", "appearance", "preferences", "plugins", "workspace"}, s) {
			return nil, errors.New("unknown Obsidian category")
		}
	}
	rules := []string{".obsidian/"}
	if slices.Contains(categories, "appearance") {
		rules = append(rules, "!.obsidian/themes/", "!.obsidian/snippets/", "!.obsidian/appearance.json")
	}
	if slices.Contains(categories, "preferences") {
		rules = append(rules, "!.obsidian/app.json", "!.obsidian/hotkeys.json", "!.obsidian/core-plugins.json", "!.obsidian/graph.json")
	}
	if slices.Contains(categories, "plugins") {
		rules = append(rules, "!.obsidian/community-plugins.json", "!.obsidian/plugins/")
	}
	if slices.Contains(categories, "workspace") {
		rules = append(rules, "!.obsidian/workspace*.json")
	}
	return rules, nil
}
func (g *group) sharedRules() ([]string, error) {
	base, e := readRules(g)
	if e != nil {
		return nil, e
	}
	profile, e := profileRules(g.Profile)
	// Keep local and owner exclusions effective even when a profile opts into a category.
	return append(profile, base...), e
}
func (a *app) historyDays(g *group) int {
	if g.Retention != nil {
		return *g.Retention
	}
	return a.cfg.HistoryDays
}
func (a *app) since(g *group) int64 {
	n := a.historyDays(g)
	if n == 0 {
		return 0
	}
	return time.Now().AddDate(0, 0, -n).UnixNano()
}
func (a *app) settings(n string, opt options) (result, int, error) {
	g := a.groups[n]
	if g == nil {
		return nil, 2, errors.New("unknown group")
	}
	next := *g
	changed := false
	if value := opt["--days"]; value != "" {
		days, err := strconv.Atoi(value)
		if value == "forever" {
			days = 0
			err = nil
		}
		if err != nil || days < 0 || days > 365000 {
			return nil, 2, errors.New("expected retention in days or forever")
		}
		next.Retention = &days
		changed = true
	}
	if p := opt["--profile"]; p != "" {
		if g.Policy.Owner != a.key {
			return nil, 6, denied
		}
		next.Profile = p
		rules, e := next.sharedRules()
		if e != nil {
			return nil, 2, e
		}
		next.Policy.Rules = rules
		a.sign(&next.Policy)
		changed = true
	}
	if value, ok := opt["--rules"]; ok {
		rules := strings.Split(value, "\n")
		if value == "" {
			rules = nil
		}
		for _, r := range rules {
			if !doublestar.ValidatePattern(r) || strings.HasPrefix(strings.TrimSpace(r), "!") {
				return nil, 2, errors.New("expected local exclusions only")
			}
		}
		next.LocalRules = rules
		changed = true
	}
	files, e := a.inventory(n, &next)
	if e != nil {
		return nil, 1, e
	}
	var excluded []string
	for p := range g.Disk {
		if _, ok := files[p]; !ok {
			excluded = append(excluded, p)
		}
	}
	slices.Sort(excluded)
	out := result{"profile": next.Profile, "history_days": a.historyDays(&next), "shared_rules": next.Policy.Rules, "local_rules": next.LocalRules, "files": len(files), "excluded": excluded}
	if len(next.LocalRules) > 0 && len(g.Policy.Members) > 2 {
		out["warning"] = "Files excluded on this device cannot pass through its stored copy."
	}
	if changed && opt["--dry-run"] == "" {
		a.disconnect(n)
		*g = next
		a.notify()
		if e = a.save(n); e != nil {
			return out, 1, e
		}
	}
	return out, 0, nil
}
func (w *wizard) profile(path string) (string, error) {
	p := suggestedProfile(path)
	if p == "" {
		return "", nil
	}
	w.ok("Detected " + p + " folder")
	if p == "obsidian" {
		choices := []string{"Appearance and themes", "Hotkeys and preferences", "Community plugins · executable code", "Workspace layout"}
		tags := []string{"appearance", "preferences", "plugins", "workspace"}
		on := []bool{true, true, false, false}
		for {
			opts := []string{"Continue with these settings"}
			selected := []string{}
			for i, t := range choices {
				mark := "○"
				if on[i] {
					mark = "●"
					selected = append(selected, tags[i])
				}
				opts = append(opts, mark+" "+t)
			}
			opts = append(opts, "Exclude all .obsidian settings")
			i, e := w.choose("Notes and attachments included · toggle a category", opts...)
			if e != nil {
				return "", e
			}
			if i == 0 {
				p = "obsidian:" + strings.Join(selected, ",")
				break
			}
			if i == len(opts)-1 {
				p = "obsidian-agent"
				break
			}
			if i == 3 && !on[2] {
				ok, e := w.confirm("Plugin files can execute code on other devices. Include trusted plugins?")
				if e != nil {
					return "", e
				}
				if !ok {
					continue
				}
			}
			on[i-1] = !on[i-1]
		}
	}
	for {
		g := newGroup(path)
		g.Profile = p
		rules, e := g.sharedRules()
		if e != nil {
			return "", e
		}
		var excluded []string
		count := 0
		e = filepath.WalkDir(path, func(file string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, e := filepath.Rel(path, file)
			if e != nil {
				return e
			}
			rel = filepath.ToSlash(rel)
			if match(rules, rel) != "" || builtIn(rules, rel) != "" || rel == ".ferryignore" {
				excluded = append(excluded, rel)
			} else {
				count++
			}
			return nil
		})
		if e != nil {
			return "", e
		}
		w.info(fmt.Sprintf("%d files to sync · %d excluded", count, len(excluded)))
		j, e := w.choose("Shared settings", "Use "+p, "Inspect excluded files", "Use general defaults")
		if e != nil {
			return "", e
		}
		if j == 0 {
			return p, nil
		}
		if j == 2 {
			return "", nil
		}
		for _, s := range excluded {
			w.info("  " + s)
		}
	}
}
func builtIn(rules []string, p string) string {
	r := match(defaults, p)
	if r == ".obsidian/workspace*.json" && slices.Contains(rules, "!.obsidian/workspace*.json") {
		return ""
	}
	return r
}
