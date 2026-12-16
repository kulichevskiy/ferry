package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type device struct {
	t          *testing.T
	home, root string
}

func newDevice(t *testing.T, name string) device {
	t.Helper()
	d := device{t, t.TempDir(), t.TempDir()}
	if err := os.Chmod(d.home, 0700); err != nil {
		t.Fatal(err)
	}
	d.cmd(0, "init", "--name", name)
	return d
}
func (d device) cmd(code int, args ...string) map[string]any {
	d.t.Helper()
	b, n := runCLI(d.home, append(args, "--json"))
	if n != code {
		d.t.Fatalf("%v: want %d got %d: %s", args, code, n, b)
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		d.t.Fatalf("invalid JSON %s", b)
	}
	return v
}
func (d device) put(name, s string) {
	d.t.Helper()
	p := filepath.Join(d.root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		d.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0600); err != nil {
		d.t.Fatal(err)
	}
}
func (d device) check(name, want string) {
	d.t.Helper()
	b, err := os.ReadFile(filepath.Join(d.root, name))
	if err != nil || string(b) != want {
		d.t.Fatalf("%s: %q, err=%v, want %q", name, b, err, want)
	}
}
func TestLocalHistory(t *testing.T) {
	a := newDevice(t, "mac")
	a.put("note.md", "first")
	a.put(".env", "do not sync")
	a.cmd(0, "add", "kb", a.root)
	a.put("note.md", "second")
	a.cmd(3, "sync", "kb")
	h := a.cmd(0, "history", "kb", "note.md")["versions"].([]any)
	if len(h) != 2 {
		t.Fatal(h)
	}
	a.cmd(0, "restore", "kb", "note.md", "--version", h[1].(map[string]any)["id"].(string))
	a.check("note.md", "first")
	if !strings.Contains(a.cmd(0, "ignore", "explain", "kb", ".env")["rule"].(string), ".env") {
		t.Fatal("missing rule")
	}
}
