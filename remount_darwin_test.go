package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise actual Darwin volume and device IDs without touching the host's
// configured service. Both images, peers and profiles are disposable.
func TestMacSyncAfterRemount(t *testing.T) {
	if os.Getenv("FERRY_APFS_TEST") != "1" {
		t.Skip("set FERRY_APFS_TEST=1 to mount temporary APFS images")
	}
	t.Setenv("FERRY_NETWORK", "loopback")
	dir, err := os.MkdirTemp("", "ferry-apfs-")
	if err != nil {
		t.Fatal(err)
	}
	// Never recursively remove a mount point, even when detach fails.
	t.Cleanup(func() { os.Remove(dir) })
	image := func(name string) string {
		file := filepath.Join(dir, name+".sparseimage")
		if out, err := exec.Command("/usr/bin/hdiutil", "create", "-size", "128m", "-type", "SPARSE", "-fs", "APFS", "-volname", name, file).CombinedOutput(); err != nil {
			t.Fatalf("create: %v %s", err, out)
		}
		t.Cleanup(func() { os.Remove(file) })
		return file
	}
	mount := func(file, path string) func() {
		if out, err := exec.Command("/usr/bin/hdiutil", "attach", "-nobrowse", "-owners", "on", "-mountpoint", path, file).CombinedOutput(); err != nil {
			t.Fatalf("attach: %v %s", err, out)
		}
		mounted := true
		detach := func() {
			if mounted {
				if out, err := exec.Command("/usr/bin/hdiutil", "detach", path).CombinedOutput(); err != nil {
					t.Fatalf("detach: %v %s", err, out)
				}
				mounted = false
				os.Remove(path)
			}
		}
		t.Cleanup(detach)
		return detach
	}
	original, other := image("FerryOriginal"), image("FerryOther")
	path := filepath.Join(dir, "mount")
	unmount := mount(original, path)
	a, b := newDevice(t, "owner"), newDevice(t, "laptop")
	b.root = filepath.Join(path, "docs")
	a.put("existing.md", "original")
	a.cmd(0, "add", "kb", a.root)
	req := b.cmd(0, "join", "kb", b.root, "--owner", a.serve())
	a.cmd(0, "approve", "kb", req["request"].(string), "--read-write")
	b.cmd(0, "sync", "kb", "--require", "owner")
	b.check("existing.md", "original")
	before, pin := fileIdentity(b.root), rootIdentity(b.root)
	if !strings.HasPrefix(pin, "volume:") {
		t.Fatal("no volume UUID")
	}
	b.put("local.md", "before restart")
	unmount()

	// A lookalike folder on a different volume must not send or receive.
	removeOther := mount(other, path)
	b.put("other.md", "unrelated")
	b.cmd(1, "sync", "kb")
	if _, err := os.Stat(filepath.Join(a.root, "other.md")); !os.IsNotExist(err) {
		t.Fatal("accepted the wrong volume")
	}
	removeOther()
	mount(other, filepath.Join(dir, "occupied"))
	a.put("remote.md", "while away")

	// The daemon starts before the drive is available. Wait for the
	// failed attempt, then mount it and rely entirely on automatic retry.
	b.start(true)
	deadline := time.Now().Add(5 * time.Second)
	for b.cmd(0, "status", "kb")["last_error"] != errRootUnavailable.Error() {
		if time.Now().After(deadline) {
			t.Fatal("daemon did not notice the missing root")
		}
		time.Sleep(50 * time.Millisecond)
	}
	mount(original, path)
	after := fileIdentity(b.root)
	if !deviceChanged(before, after) || rootIdentity(b.root) != pin {
		t.Fatalf("expected a new device number and the same UUID and inode: %s -> %s", before, after)
	}
	t.Logf("device:inode %s -> %s, same volume UUID", before, after)
	waitContent(t, a, "local.md", "before restart")
	waitContent(t, b, "remote.md", "while away")
	b.check("existing.md", "original")
	a.check("existing.md", "original")
	if status := b.cmd(0, "status", "kb"); status["last_error"] != "" || status["pending"] != nil {
		t.Fatal("restart left a sync error or pending deletions")
	}
	if v := b.cmd(0, "sync", "kb", "--require", "owner"); v["sent"] != float64(0) || v["received"] != float64(0) {
		t.Fatal("expected a clean no-change pass")
	}
}
