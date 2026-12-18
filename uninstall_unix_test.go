//go:build darwin || linux

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func uninstallFixture(t *testing.T) (device, string) {
	t.Helper()
	t.Setenv("FERRY_NETWORK", "loopback")
	user := t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("PATH", user)
	t.Setenv("CALLS", filepath.Join(user, "calls"))
	for _, tool := range []string{"launchctl", "systemctl"} {
		if err := os.WriteFile(filepath.Join(user, tool), []byte("#!/bin/sh\necho \"$*\" >> \"$CALLS\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	d := newDevice(t, "laptop")
	d.put("note.md", "preserve me")
	d.cmd(0, "add", "notes", d.root)
	bin := filepath.Join(user, "ferry")
	if e := os.WriteFile(bin, []byte("standalone"), 0700); e != nil {
		t.Fatal(e)
	}
	return d, bin
}
func removalCall(t *testing.T, home, bin string, opt options, code int) result {
	t.Helper()
	b, n := runRemoval(home, bin, opt, nil)
	if n != code {
		t.Fatalf("want %d got %d: %s", code, n, b)
	}
	var v result
	if json.Unmarshal(b, &v) != nil {
		t.Fatal(string(b))
	}
	return v
}
func present(t *testing.T, path string, want bool) {
	t.Helper()
	_, e := os.Lstat(path)
	if want && e != nil || !want && !os.IsNotExist(e) {
		t.Fatalf("expected %s present=%v, got %v", path, want, e)
	}
}

func TestUninstallStandalone(t *testing.T) {
	for _, purge := range []bool{false, true} {
		d, bin := uninstallFixture(t)
		opt := options{"--json": "true"}
		if purge {
			opt["--purge"] = "true"
		}
		removalCall(t, d.home, bin, opt, 5)
		opt["--dry-run"] = "true"
		plan := removalCall(t, d.home, bin, opt, 0)
		if plan["method"] != "standalone" || plan["purge"] != purge || plan["synced_folders"] != "kept" {
			t.Fatal(plan)
		}
		if purge && plan["recovery_keys"] != float64(1) {
			t.Fatal(plan)
		}
		present(t, bin, true)
		delete(opt, "--dry-run")
		opt["--apply-plan"] = plan["plan"].(string)
		removalCall(t, d.home, bin, opt, 0)
		d.check("note.md", "preserve me")
		present(t, bin, false)
		present(t, d.home, !purge)
		if !purge {
			d.cmd(0, "status", "notes")
		}
	}
}

func TestUninstallCustomServiceHome(t *testing.T) {
	d, bin := uninstallFixture(t)
	home := filepath.Join(filepath.Dir(d.home), "custom & 100%")
	if e := os.Rename(d.home, home); e != nil {
		t.Fatal(e)
	}
	bin, e := filepath.EvalSymlinks(bin)
	if e != nil {
		t.Fatal(e)
	}
	file, body, _, e := renderService(os.Getenv("HOME"), home, bin, "uninstall")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.MkdirAll(filepath.Dir(file), 0700); e != nil {
		t.Fatal(e)
	}
	if e = exclusive(file, []byte(body)); e != nil {
		t.Fatal(e)
	}
	opt := options{"--purge": "true", "--dry-run": "true"}
	removalCall(t, t.TempDir(), bin, opt, 1)
	v := removalCall(t, "", bin, opt, 0)
	if v["profile"] != home || v["service"] != file {
		t.Fatal(v)
	}
	delete(opt, "--dry-run")
	opt["--apply-plan"] = v["plan"].(string)
	if e = os.WriteFile(file, []byte(body+"custom"), 0600); e != nil {
		t.Fatal(e)
	}
	removalCall(t, "", bin, opt, 1)
	present(t, os.Getenv("CALLS"), false)
	if e = os.WriteFile(file, []byte(body), 0600); e != nil {
		t.Fatal(e)
	}
	removalCall(t, "", bin, opt, 0)
	for _, p := range []string{bin, file, home} {
		present(t, p, false)
	}
	b, e := os.ReadFile(os.Getenv("CALLS"))
	if e != nil || (!strings.Contains(string(b), "bootout") && !strings.Contains(string(b), "disable --now")) {
		t.Fatal(string(b), e)
	}
	d.check("note.md", "preserve me")
}

func TestUninstallRefusesStaleOrUnsafeProfile(t *testing.T) {
	d, bin := uninstallFixture(t)
	plan := removalCall(t, d.home, bin, options{"--purge": "true", "--dry-run": "true"}, 0)["plan"].(string)
	removalCall(t, d.home, bin, options{"--apply-plan": plan}, 5)
	opt := options{"--apply-plan": plan, "--purge": "true"}
	link := filepath.Join(d.home, "objects", strings.Repeat("a", 64))
	if e := os.Symlink(filepath.Join(d.root, "note.md"), link); e != nil {
		t.Fatal(e)
	}
	removalCall(t, d.home, bin, opt, 1)
	if e := os.Remove(link); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(d.home, "unknown")
	if e := os.WriteFile(path, []byte("mine"), 0600); e != nil {
		t.Fatal(e)
	}
	removalCall(t, d.home, bin, opt, 1)
	present(t, path, true)
	if e := os.Remove(path); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(d.home, "device.key"), make([]byte, 32), 0600); e != nil {
		t.Fatal(e)
	}
	removalCall(t, d.home, bin, opt, 5)
	present(t, bin, true)
	d.check("note.md", "preserve me")
}

func TestUninstallBusyDevice(t *testing.T) {
	d, bin := uninstallFixture(t)
	a, e := openApp(d.home)
	if e != nil {
		t.Fatal(e)
	}
	defer a.close()
	plan := removalCall(t, d.home, bin, options{"--purge": "true", "--dry-run": "true"}, 0)
	removalCall(t, d.home, bin, options{"--purge": "true", "--apply-plan": plan["plan"].(string)}, 1)
	present(t, bin, true)
	present(t, d.home, true)
}

func TestUninstallHomebrew(t *testing.T) {
	d, _ := uninstallFixture(t)
	prefix := t.TempDir()
	keg := filepath.Join(prefix, "Cellar", "ferry", "0.3.0")
	bin := filepath.Join(keg, "bin", "ferry")
	brew := filepath.Join(prefix, "bin", "brew")
	for _, file := range []string{brew, bin} {
		if e := os.MkdirAll(filepath.Dir(file), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(file, []byte("#!/bin/sh\nexit 1\n"), 0700); e != nil {
			t.Fatal(e)
		}
	}
	t.Setenv("TARGET", bin)
	opt := options{"--purge": "true", "--dry-run": "true"}
	removalCall(t, d.home, bin, opt, 1)
	if e := exclusive(filepath.Join(keg, "INSTALL_RECEIPT.json"), []byte(`{"source":{"tap":"kulichevskiy/tap"}}`)); e != nil {
		t.Fatal(e)
	}
	v := removalCall(t, d.home, bin, opt, 0)
	if v["method"] != "homebrew" {
		t.Fatal(v)
	}
	delete(opt, "--dry-run")
	opt["--apply-plan"] = v["plan"].(string)
	removalCall(t, d.home, bin, opt, 1)
	present(t, bin, true)
	present(t, d.home, true)
	script := "#!/bin/sh\n[ \"$*\" = \"uninstall --formula kulichevskiy/tap/ferry\" ] && [ \"$HOMEBREW_NO_AUTOREMOVE\" = 1 ] && /bin/rm \"$TARGET\"\n"
	if e := os.WriteFile(brew, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	removalCall(t, d.home, bin, opt, 0)
	present(t, bin, false)
	present(t, d.home, false)
	d.check("note.md", "preserve me")
}

func TestUninstallWizard(t *testing.T) {
	for _, tc := range []struct {
		answers         []string
		removed, erased bool
	}{
		{[]string{"", ""}, false, false},
		{[]string{"y", "y"}, false, false},
		{[]string{"n", "y"}, true, false},
		{[]string{"yes", "DELETE"}, true, true},
	} {
		d, bin := uninstallFixture(t)
		w, log := scripted(t, d.home, tc.answers)
		data, code := runRemoval(d.home, bin, nil, w)
		if code != 0 || !strings.Contains(log.String(), d.home) {
			t.Fatalf("%s %s", data, log)
		}
		present(t, bin, !tc.removed)
		present(t, d.home, !tc.erased)
		d.check("note.md", "preserve me")
	}
}

func TestUninstallNoProfile(t *testing.T) {
	d, bin := uninstallFixture(t)
	home := filepath.Join(os.Getenv("HOME"), ".ferry")
	plan := removalCall(t, "", bin, options{"--purge": "true", "--dry-run": "true"}, 0)
	if plan["profile"] != home {
		t.Fatal(plan)
	}
	for _, args := range [][]string{
		{"uninstall", "--yes"}, {"uninstall", "--all"}, {"uninstall", "extra"},
		{"service", "uninstall", "--purge"}, {"uninstall", "--apply-plan", "old", "--dry-run"},
	} {
		if b, code := runCLI(home, args); code != 2 {
			t.Fatal(args, string(b))
		}
	}
	removalCall(t, "", bin, options{"--purge": "true", "--apply-plan": plan["plan"].(string)}, 0)
	present(t, home, false)
	present(t, bin, false)
	present(t, d.home, true)
}

func TestUninstallOrphanedService(t *testing.T) {
	d, bin := uninstallFixture(t)
	user := os.Getenv("HOME")
	missing := filepath.Join(user, "missing")
	file, body, _, e := renderService(user, missing, bin, "uninstall")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.MkdirAll(filepath.Dir(file), 0700); e != nil {
		t.Fatal(e)
	}
	if e = exclusive(file, []byte(body)); e != nil {
		t.Fatal(e)
	}
	plan := removalCall(t, "", bin, options{"--dry-run": "true"}, 0)
	removalCall(t, "", bin, options{"--apply-plan": plan["plan"].(string)}, 0)
	present(t, file, false)
	present(t, bin, false)
	present(t, d.home, true)
}

func TestUninstallChangedForwardingKey(t *testing.T) {
	d, bin := uninstallFixture(t)
	key := identityFile(d.home, "peer")
	if err := os.WriteFile(key, []byte("first temporary fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	opt := options{"--purge": "true", "--dry-run": "true"}
	plan := removalCall(t, d.home, bin, opt, 0)
	if plan["forwarding_keys"] != float64(1) {
		t.Fatal(plan)
	}
	if err := os.WriteFile(key, []byte("replaced in place"), 0600); err != nil {
		t.Fatal(err)
	}
	delete(opt, "--dry-run")
	opt["--apply-plan"] = plan["plan"].(string)
	removalCall(t, d.home, bin, opt, 5)
	present(t, bin, true)
	present(t, key, true)
}
