package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFolderProfiles(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	d := newDevice(t, "writer")
	for _, p := range []string{"page.md", ".obsidian/appearance.json", ".obsidian/hotkeys.json", ".obsidian/plugins/tool/main.js", ".obsidian/workspace.json", ".ssh/private", ".env"} {
		d.put(p, "x")
	}
	if suggestedProfile(d.root) != "obsidian" {
		t.Fatal("did not detect Obsidian")
	}
	if n := d.cmd(0, "add", "kb", d.root, "--profile", "obsidian")["files"]; n != float64(3) {
		t.Fatal(n)
	}
	v := d.cmd(0, "settings", "kb", "--rules", "page.md", "--dry-run")
	if v["preview"].(map[string]any)["files"] != float64(2) {
		t.Fatal(v)
	}
	d.cmd(0, "settings", "kb", "--rules", "page.md", "--apply-plan", v["plan"].(string))
	d.cmd(3, "sync", "kb")
	d.check("page.md", "x")
	d.cmd(0, "settings", "kb", "--profile", "obsidian:plugins,workspace")
	d.cmd(3, "sync", "kb")
	for _, p := range []string{".obsidian/appearance.json", ".obsidian/hotkeys.json", ".ssh/private", ".env"} {
		if d.cmd(0, "ignore", "explain", "kb", p)["rule"] == "" {
			t.Fatal(p)
		}
		d.check(p, "x")
	}
	if d.cmd(0, "ignore", "explain", "kb", ".obsidian/plugins/tool/main.js")["rule"] != "" {
		t.Fatal("missing plugin opt-in")
	}
	d.cmd(2, "settings", "kb", "--rules", "!.ssh")
}
func TestPerFolderHistory(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	d := newDevice(t, "writer")
	d.put("note.md", "original")
	d.cmd(0, "add", "old", d.root)
	d.cmd(0, "add", "short", t.TempDir())
	d.cmd(0, "settings", "old", "--days", "forever")
	d.cmd(0, "settings", "short", "--days", "1")
	a, e := openApp(d.home)
	if e != nil {
		t.Fatal(e)
	}
	g := a.groups["old"]
	for id := range g.Seen {
		g.Seen[id] = time.Now().AddDate(-1, 0, 0).UnixNano()
	}
	if a.since(g) != 0 || a.since(a.groups["short"]) == 0 {
		t.Fatal("retention mixed between folders")
	}
	if e = a.save("old"); e != nil {
		t.Fatal(e)
	}
	a.close()
	rows := d.cmd(0, "history", "old", "note.md")["versions"].([]any)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	id := rows[0].(map[string]any)["id"].(string)
	if d.cmd(0, "preview", "old", "note.md", "--version", id)["text"] != "original" {
		t.Fatal("wrong version")
	}
}
func TestConflictDiffKeepBoth(t *testing.T) {
	a, b := pair(t, "--read-write")
	a.put("note.md", "alpha\n")
	b.put("note.md", "beta\n")
	v := b.cmd(5, "sync", "kb")["conflicts"].([]any)[0].(map[string]any)
	id := v["id"].(string)
	text := b.cmd(0, "preview", "kb", id)["text"].(string)
	if !strings.Contains(text, "alpha") || !strings.Contains(text, "beta") {
		t.Fatal(text)
	}
	b.cmd(0, "resolve", "kb", id, "--keep-both")
	b.cmd(0, "sync", "kb")
	for _, d := range []device{a, b} {
		var contents string
		for _, p := range v["paths"].([]any) {
			data, e := os.ReadFile(filepath.Join(d.root, p.(string)))
			if e != nil {
				t.Fatal(e)
			}
			contents += string(data)
		}
		if !strings.Contains(contents, "alpha") || !strings.Contains(contents, "beta") {
			t.Fatal(contents)
		}
		if len(d.cmd(0, "conflicts", "kb")["conflicts"].([]any)) != 0 {
			t.Fatal("resolution reopened")
		}
	}
}
func TestAttentionAndRepair(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	d := newDevice(t, "writer")
	d.cmd(0, "add", "notes", d.root)
	if d.cmd(0, "events", "off")["notifications"] != false {
		t.Fatal("notifications not muted")
	}
	plan := d.cmd(0, "doctor", "--fix", "--dry-run")
	if plan["plan"] == nil {
		t.Fatal(plan)
	}
	d.cmd(5, "doctor", "--fix", "--apply-plan", "stale")
	a, e := openApp(d.home)
	if e != nil {
		t.Fatal(e)
	}
	defer a.close()
	g := a.groups["notes"]
	g.LastError = "offline"
	now := time.Now()
	if len(a.attention(now)) > 0 {
		t.Fatal("temporary outage notified")
	}
	if v := a.attention(now.Add(6 * time.Minute)); len(v) != 1 || v[0].Kind != "sync error" {
		t.Fatal(v)
	}
	g.LastError = ""
	if len(a.attention(now.Add(7*time.Minute))) > 0 {
		t.Fatal("stale alarm")
	}
}
func TestDashboardActions(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	d := newDevice(t, "writer")
	d.cmd(0, "add", "notes", d.root)
	w, b := scripted(t, d.home, nil, 0, 9, 7)
	if e := w.dashboard(); e != nil || !strings.Contains(b.String(), "notes") || !strings.Contains(b.String(), "Owner") {
		t.Fatal(e, b.String())
	}
}
