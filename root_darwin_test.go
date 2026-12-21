package main

import (
	"os"
	"strings"
	"testing"
)

func TestMacRootUsesVolumeIdentity(t *testing.T) {
	d := newDevice(t, "laptop")
	d.put("doc", "test")
	d.cmd(0, "add", "work", d.root)
	a, err := openApp(d.home)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	g := a.groups["work"]
	if !strings.HasPrefix(g.RootID, "volume:") {
		t.Fatal("folder still pinned to temporary device number")
	}
	g.RootID = "volume:00000000000000000000000000000000:" + strings.Split(g.RootID, ":")[2]
	if r, e := openRoot(g); e == nil {
		r.Close()
		t.Fatal("same inode on another volume was accepted")
	}
}

func legacyMacFolder(t *testing.T) device {
	t.Helper()
	d := newDevice(t, "writer")
	d.put("one.md", "one")
	d.put("two.md", "two")
	d.cmd(0, "add", "work", d.root)
	d.cmd(0, "pause", "work")
	a, err := openApp(d.home)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	g := a.groups["work"]
	old := func(path string) string {
		_, ino, _ := strings.Cut(fileIdentity(path), ":")
		return "999999999:" + ino
	}
	g.RootID = old(d.root)
	for p, f := range g.Disk {
		f.Inode = old(d.root + "/" + p)
		g.Disk[p] = f
	}
	if err = a.save("work"); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestMacRootRepair(t *testing.T) {
	d := legacyMacFolder(t)
	d.cmd(1, "doctor")
	d.cmd(2, "repair-root", "work")
	v := d.cmd(0, "repair-root", "work", "--dry-run")
	if v["files"] != float64(2) || v["paused"] != true {
		t.Fatal(v)
	}
	d.cmd(1, "doctor")
	d.cmd(5, "repair-root", "work", "--apply-plan", "stale")
	d.cmd(0, "repair-root", "work", "--apply-plan", v["plan"].(string))
	d.cmd(0, "doctor")
	if d.cmd(0, "status", "work")["paused"] != true {
		t.Fatal("repair resumed a paused folder")
	}
	d.check("one.md", "one")
	d.cmd(5, "repair-root", "work", "--dry-run")
	d.cmd(0, "resume", "work")
	d.cmd(3, "sync", "work")
	if err := os.Rename(d.root, d.root+"-original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(d.root, 0700); err != nil {
		t.Fatal(err)
	}
	d.cmd(1, "sync", "work")
	d.cmd(5, "repair-root", "work", "--dry-run")
}

func TestMacRootRepairChecksFilesAgain(t *testing.T) {
	d := legacyMacFolder(t)
	plan := d.cmd(0, "repair-root", "work", "--dry-run")["plan"].(string)
	d.put("one.md", "changed")
	d.cmd(5, "repair-root", "work", "--apply-plan", plan)
	d.check("one.md", "changed")
	d.cmd(1, "doctor")
	d.put("one.md", "one")
	d.put("extra", "third")
	d.cmd(5, "repair-root", "work", "--dry-run")
}

func TestMacRootLegacyUpgrade(t *testing.T) {
	d := newDevice(t, "writer")
	d.put("one.md", "one")
	d.cmd(0, "add", "work", d.root)
	a, err := openApp(d.home)
	if err != nil {
		t.Fatal(err)
	}
	g := a.groups["work"]
	stable := g.RootID
	g.RootID = fileIdentity(g.Path)
	if err = a.save("work"); err != nil {
		t.Fatal(err)
	}
	a.close()
	d.cmd(3, "sync", "work")
	a, err = openApp(d.home)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if a.groups["work"].RootID != stable {
		t.Fatal("verified legacy identity not upgraded")
	}
	d.cmd(5, "repair-root", "work", "--dry-run")
}

func TestMacRepairRejectsSameContentReplacement(t *testing.T) {
	d := legacyMacFolder(t)
	plan := d.cmd(0, "repair-root", "work", "--dry-run")["plan"].(string)
	if err := os.Rename(d.root+"/one.md", d.root+"-old"); err != nil {
		t.Fatal(err)
	}
	d.put("one.md", "one")
	d.cmd(5, "repair-root", "work", "--apply-plan", plan)
	d.cmd(1, "doctor")
}
