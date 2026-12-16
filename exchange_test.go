package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func (d device) serve() string { return d.start(false) }
func (d device) start(auto bool) string {
	d.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	a, e := openApp(d.home)
	if e != nil {
		d.t.Fatal(e)
	}
	listener, e := a.listen(ctx)
	if e != nil {
		a.close()
		cancel()
		d.t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() { done <- a.serve(ctx, listener, auto) }()
	d.t.Cleanup(func() { cancel(); <-done; a.close() })
	for i := 0; i < 100; i++ {
		if _, e := os.Stat(filepath.Join(d.home, "control.sock")); e == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return listener.Addr().String()
}
func pair(t *testing.T, role string) (device, device) {
	t.Setenv("FERRY_NETWORK", "loopback")
	a, b := newDevice(t, "mac"), newDevice(t, "hermes")
	a.put("note.md", "one\ntwo\nthree\n")
	a.put("img/p.png", "\x89PNG\x00")
	a.cmd(0, "add", "kb", a.root)
	address := a.serve()
	req := b.cmd(0, "join", "kb", b.root, "--owner", address)
	a.cmd(0, "approve", "kb", req["request"].(string), role)
	b.cmd(0, "sync", "kb")
	b.check("note.md", "one\ntwo\nthree\n")
	b.check("img/p.png", "\x89PNG\x00")
	return a, b
}
func TestExchange(t *testing.T) {
	a, b := pair(t, "--read-write")
	a.put("note.md", "A\ntwo\nthree\n")
	b.put("note.md", "one\ntwo\nB\n")
	b.put("reply.md", "yes")
	b.cmd(0, "sync", "kb")
	a.check("note.md", "A\ntwo\nB\n")
	b.check("note.md", "A\ntwo\nB\n")
	a.check("reply.md", "yes")
	pass := b.cmd(0, "sync", "kb")
	if pass["received"] != float64(0) || pass["sent"] != float64(0) {
		t.Fatal(pass)
	}
}
func TestReadOnlyAndRevoke(t *testing.T) {
	a, b := pair(t, "--read-only")
	b.put("note.md", "oops")
	b.put("private.md", "mine")
	b.cmd(0, "sync", "kb")
	b.check("note.md", "one\ntwo\nthree\n")
	a.check("note.md", "one\ntwo\nthree\n")
	if _, e := os.Stat(filepath.Join(a.root, "private.md")); !os.IsNotExist(e) {
		t.Fatal("read-only published a file")
	}
	if b.cmd(0, "status", "kb")["backups"].(float64) < 2 {
		t.Fatal("no local backups")
	}
	a.cmd(0, "revoke", "kb", "hermes")
	a.put("note.md", "secret")
	b.cmd(6, "sync", "kb")
	b.check("note.md", "one\ntwo\nthree\n")
}
func TestConflictResolution(t *testing.T) {
	a, b := pair(t, "--read-write")
	a.put("note.md", "left")
	b.put("note.md", "right")
	pass := b.cmd(5, "sync", "kb")
	c := pass["conflicts"].([]any)[0].(map[string]any)
	if len(c["paths"].([]any)) != 2 {
		t.Fatal(c)
	}
	b.cmd(0, "resolve", "kb", c["id"].(string), "--use-file", "note.md")
	b.cmd(0, "sync", "kb")
	if len(a.cmd(0, "conflicts", "kb")["conflicts"].([]any)) != 0 {
		t.Fatal("conflict reopened")
	}
}
func TestRenameDuringEdit(t *testing.T) {
	a, b := pair(t, "--read-write")
	if err := os.Rename(filepath.Join(a.root, "note.md"), filepath.Join(a.root, "moved.md")); err != nil {
		t.Fatal(err)
	}
	b.put("note.md", "offline changes")
	b.cmd(0, "sync", "kb")
	for _, d := range []device{a, b} {
		d.check("moved.md", "offline changes")
	}
}
func TestFirstPlan(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	a, b := newDevice(t, "mac"), newDevice(t, "hermes")
	a.put("from-a", "A")
	b.put("from-b", "B")
	a.cmd(0, "add", "kb", a.root)
	addr := a.serve()
	req := b.cmd(0, "join", "kb", b.root, "--owner", addr)
	a.cmd(0, "approve", "kb", req["request"].(string), "--read-write")
	plan := b.cmd(0, "sync", "kb", "--dry-run")["plan"].(string)
	if _, err := os.Stat(filepath.Join(a.root, "from-b")); !os.IsNotExist(err) {
		t.Fatal("preview published data")
	}
	b.cmd(0, "sync", "kb", "--apply-plan", plan)
	a.check("from-b", "B")
	b.check("from-a", "A")
}
func TestRemoteMassDelete(t *testing.T) {
	a, b := pair(t, "--read-write")
	for _, p := range []string{"note.md", "img/p.png"} {
		if e := os.Remove(filepath.Join(b.root, p)); e != nil {
			t.Fatal(e)
		}
	}
	pass := b.cmd(5, "sync", "kb")
	id := pass["pending"].(map[string]any)["ID"].(string)
	a.check("note.md", "one\ntwo\nthree\n")
	a.cmd(0, "deletions", "kb", "--confirm", id)
	b.cmd(0, "sync", "kb")
	if _, e := os.Stat(filepath.Join(a.root, "note.md")); !os.IsNotExist(e) {
		t.Fatal("removal lost")
	}
	a.cmd(0, "restore", "kb", "note.md")
	b.cmd(0, "sync", "kb")
	b.check("note.md", "one\ntwo\nthree\n")
}
func TestRecoveryOnReplacement(t *testing.T) {
	a, b := pair(t, "--read-write")
	export := filepath.Join(t.TempDir(), "rescue")
	a.cmd(0, "recovery", "export", "kb", "--output", export)
	survivor := b.serve()
	c := newDevice(t, "newmac")
	c.cmd(0, "recovery", "import", "kb", c.root, "--peer", survivor, "--input", export)
	c.cmd(0, "sync", "kb")
	c.check("note.md", "one\ntwo\nthree\n")
	c.put("note.md", "recovered")
	c.cmd(0, "sync", "kb")
	b.check("note.md", "recovered")
}
func TestReuseAfterRename(t *testing.T) {
	a, b := pair(t, "--read-write")
	if e := os.Rename(filepath.Join(a.root, "note.md"), filepath.Join(a.root, "archive.md")); e != nil {
		t.Fatal(e)
	}
	b.cmd(0, "sync", "kb")
	a.put("note.md", "fresh")
	b.cmd(0, "sync", "kb")
	b.check("note.md", "fresh")
	b.check("archive.md", "one\ntwo\nthree\n")
}
func TestManualResolution(t *testing.T) {
	a, b := pair(t, "--read-write")
	a.put("note.md", "one")
	b.put("note.md", "two")
	c := b.cmd(5, "sync", "kb")["conflicts"].([]any)[0].(map[string]any)
	b.put("note.md", "one + two")
	b.cmd(0, "resolve", "kb", c["id"].(string), "--use-file", "note.md")
	b.cmd(0, "sync", "kb")
	a.check("note.md", "one + two")
}
func TestStrictInitial(t *testing.T) {
	a, _ := pair(t, "--read-write")
	c := newDevice(t, "third")
	addr := a.cmd(0, "doctor")["listening"].(string)
	req := c.cmd(0, "join", "kb", c.root, "--owner", addr)
	a.cmd(0, "approve", "kb", req["request"].(string), "--read-only")
	c.cmd(4, "sync", "kb", "--require", "hermes", "--timeout", "500ms")
	c.check("note.md", "one\ntwo\nthree\n")
}
func waitContent(t *testing.T, d device, name, want string) time.Duration {
	t.Helper()
	start := time.Now()
	for time.Since(start) < 8*time.Second {
		b, err := os.ReadFile(filepath.Join(d.root, name))
		if err == nil && string(b) == want {
			return time.Since(start)
		}
		time.Sleep(10 * time.Millisecond)
	}
	d.check(name, want)
	return time.Since(start)
}
func TestAutomatic(t *testing.T) {
	a, b := pair(t, "--read-write")
	addr := b.start(true)
	waitContent(t, b, "note.md", "one\ntwo\nthree\n")
	b.put("new/changes.md", "automated")
	elapsed := waitContent(t, a, "new/changes.md", "automated")
	t.Log("watcher delivery", elapsed)
	if addr == "" {
		t.Fatal("no listener")
	}
}
func TestThreePeers(t *testing.T) {
	a, b := pair(t, "--read-write")
	b.serve()
	b.cmd(0, "sync", "kb")
	c := newDevice(t, "third")
	addr := a.cmd(0, "doctor")["listening"].(string)
	req := c.cmd(0, "join", "kb", c.root, "--owner", addr)
	a.cmd(0, "approve", "kb", req["request"].(string), "--read-write")
	c.cmd(0, "sync", "kb", "--all", "--timeout", "3s")
	a.cmd(0, "pause", "kb")
	b.put("relay.md", "without owner")
	c.cmd(0, "sync", "kb", "--require", "hermes")
	c.check("relay.md", "without owner")
}
func TestBinaryConflict(t *testing.T) {
	a, b := pair(t, "--read-write")
	a.put("img/p.png", "\x00A")
	b.put("img/p.png", "\x00B")
	pass := b.cmd(5, "sync", "kb")
	c := pass["conflicts"].([]any)[0].(map[string]any)
	for _, device := range []device{a, b} {
		found := map[string]bool{}
		for _, p := range c["paths"].([]any) {
			data, e := os.ReadFile(filepath.Join(device.root, p.(string)))
			if e != nil {
				t.Fatal(e)
			}
			found[string(data)] = true
		}
		if !found["\x00A"] || !found["\x00B"] {
			t.Fatal("lost content")
		}
	}
}
func TestIgnoreAndLostRoot(t *testing.T) {
	a, b := pair(t, "--read-write")
	a.put(".ferryignore", "note.md\n")
	a.cmd(0, "ignore", "publish", "kb")
	b.cmd(0, "sync", "kb")
	b.check("note.md", "one\ntwo\nthree\n")
	if err := os.Rename(b.root, b.root+"-away"); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(b.root+"-away", b.root)
	b.cmd(1, "sync", "kb")
	a.check("img/p.png", "\x89PNG\x00")
}
func TestCaseOnlyRename(t *testing.T) {
	a, b := pair(t, "--read-write")
	if err := os.Rename(filepath.Join(a.root, "note.md"), filepath.Join(a.root, "Note.md")); err != nil {
		t.Fatal(err)
	}
	b.cmd(1, "sync", "kb")
	b.check("note.md", "one\ntwo\nthree\n")
}
func TestDeliveryDistribution(t *testing.T) {
	if os.Getenv("FERRY_BENCH") != "1" {
		t.Skip("set FERRY_BENCH=1")
	}
	a, b := pair(t, "--read-write")
	b.start(true)
	b.put("warmup", "ok")
	waitContent(t, a, "warmup", "ok")
	time.Sleep(time.Second)
	var delays []time.Duration
	for i := range 100 {
		text := fmt.Sprintf("%d\n%s", i, strings.Repeat("x", 99000))
		b.put("latency.md", text)
		delays = append(delays, waitContent(t, a, "latency.md", text))
	}
	slices.Sort(delays)
	t.Logf("100 local writes of 99 kB: p50=%s p95=%s max=%s", delays[49], delays[94], delays[99])
}
func TestScale(t *testing.T) {
	if os.Getenv("FERRY_BENCH") != "1" {
		t.Skip("set FERRY_BENCH=1")
	}
	t.Setenv("FERRY_NETWORK", "loopback")
	a, b := newDevice(t, "mac"), newDevice(t, "server")
	for i := range 9980 {
		a.put(fmt.Sprintf("%02d/%05d.md", i%50, i), fmt.Sprintf("note %d", i))
	}
	data := make([]byte, 50_000_000)
	for i := range 20 {
		data[0] = byte(i)
		a.put(fmt.Sprintf("media/%02d.bin", i), string(data))
	}
	start := time.Now()
	a.cmd(0, "add", "kb", a.root)
	t.Log("index 10000 files / 1 GB", time.Since(start))
	addr := a.serve()
	req := b.cmd(0, "join", "kb", b.root, "--owner", addr)
	a.cmd(0, "approve", "kb", req["request"].(string), "--read-write")
	start = time.Now()
	pass := b.cmd(0, "sync", "kb", "--timeout", "3m")
	if pass["received"] != float64(10000) {
		t.Fatal(pass)
	}
	t.Log("initial sync", time.Since(start))
	start = time.Now()
	pass = b.cmd(0, "sync", "kb", "--timeout", "90s")
	if pass["received"] != float64(0) || pass["sent"] != float64(0) {
		t.Fatal(pass)
	}
	t.Log("repeat sync", time.Since(start))
	b.check("media/19.bin", string(data))
	b.check("29/09979.md", "note 9979")
}
