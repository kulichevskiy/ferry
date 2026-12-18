package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func sshBridgeFixture(ch ssh.NewChannel, d device) {
	c, requests, e := ch.Accept()
	if e != nil {
		return
	}
	defer c.Close()
	for r := range requests {
		var cmd struct{ Value string }
		if r.Type != "exec" || ssh.Unmarshal(r.Payload, &cmd) != nil || (cmd.Value != remotePath+"exec ferry bridge" && cmd.Value != inspectHost && cmd.Value != authorizeForwardKey) {
			r.Reply(false, nil)
			continue
		}
		r.Reply(true, nil)
		b, e := io.ReadAll(c)
		if e != nil {
			return
		}
		if cmd.Value == authorizeForwardKey {
			// Only the fixed, local script can run, with an isolated home.
			run := exec.Command("/bin/sh", "-c", authorizeForwardKey)
			run.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + d.root}
			run.Stdin = strings.NewReader(string(b))
			var status uint32
			if run.Run() != nil {
				status = 1
			}
			c.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
			c.CloseWrite()
			return
		}
		if cmd.Value == inspectHost {
			v, _ := runCLI(d.home, []string{"version", "--json"})
			c.Write(append([]byte("apt\n"), v...))
			c.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
			c.CloseWrite()
			return
		}
		answer, code := runCLI(d.home, []string{"bridge-rpc", "--input-json", string(b)})
		c.Write(answer)
		c.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(code)}))
		c.CloseWrite()
		return
	}
}
func TestSSHOwnerConnect(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("management target requires a Unix shell")
	}
	t.Setenv("FERRY_NETWORK", "loopback")
	b := sshDevice(t, "storage", "")
	addr := b.serve()
	cfg, _ := testSSH(t, addr, b)
	a := sshDevice(t, "owner", cfg)
	a.cmd(5, "provision", "ferry-test", "--method", "binary", "--dry-run")
	setup := []string{"provision", "ferry-test", "--method", "prepare", "--name", "storage"}
	p := a.cmd(0, append(setup, "--dry-run")...)
	a.cmd(5, append(setup, "--apply-plan", "wrong")...)
	info := a.cmd(0, append(setup, "--apply-plan", p["plan"].(string))...)["remote"].(map[string]any)
	if info["key"] != b.cmd(0, "identity")["key"] || info["running"] != true {
		t.Fatal("wrong provisioned device")
	}
	a.put("note.md", "written on the laptop")
	a.cmd(0, "add", "notes", a.root)
	_, port, _ := net.SplitHostPort(addr)
	path := filepath.Join(b.root, "folder with ' and $stuff")
	wrongPort := "1"
	if port == wrongPort {
		wrongPort = "2"
	}
	wrong := []string{"connect", "ferry-test:" + wrongPort, "--path", path}
	preview := a.cmd(0, append(wrong, "--dry-run")...)
	a.cmd(3, append(wrong, "--apply-plan", preview["plan"].(string))...)
	if len(b.cmd(0, "status")["folders"].(map[string]any)) != 0 || len(a.cmd(0, "status", "notes")["members"].(map[string]any)) != 1 {
		t.Fatal("data path failed after granting access")
	}
	args := []string{"connect", "ferry-test:" + port, "--path", path}
	plan := a.cmd(0, append(args, "--dry-run")...)
	if plan["send"] != float64(1) || plan["files"] != float64(0) {
		t.Fatal(plan)
	}
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("preview created root")
	}
	b.put(filepath.Join(filepath.Base(path), "remote.md"), "from the server")
	a.cmd(5, append(args, "--apply-plan", plan["plan"].(string))...)
	a.cmd(2, append(args, "--yes")...)
	if len(b.cmd(0, "status")["folders"].(map[string]any)) != 0 {
		t.Fatal("stale plan wrote membership")
	}
	plan = a.cmd(0, append(args, "--dry-run")...)
	if plan["receive"] != float64(1) {
		t.Fatal(plan)
	}
	a.cmd(0, append(args, "--apply-plan", plan["plan"].(string))...)
	b.check(filepath.Join(filepath.Base(path), "note.md"), "written on the laptop")
	a.check("remote.md", "from the server")
	if b.cmd(0, "status", "notes")["owner"] != a.cmd(0, "identity")["key"] {
		t.Fatal("owner changed")
	}
	a.cmd(0, "test", "notes", "--peer", "storage")
	files, _ := os.ReadDir(path)
	if len(files) != 2 {
		t.Fatal("probe left files behind")
	}
	a.cmd(0, "sync")
	a.cmd(0, "init")
	if len(a.cmd(0, "status")["folders"].(map[string]any)) != 1 {
		t.Fatal("reinit lost state")
	}
}
func TestManagedProbeAndPlans(t *testing.T) {
	a, b := pair(t, "--read-write")
	b.cmd(0, "test", "kb")
	a.cmd(2, "revoke", "kb", "hermes", "--yes")
	a.cmd(2, "revoke", "kb", "hermes", "--apply-plan", "")
	v := a.cmd(0, "revoke", "kb", "hermes", "--dry-run")
	a.cmd(0, "pause", "kb")
	a.cmd(5, "revoke", "kb", "hermes", "--apply-plan", fmt.Sprint(v["plan"]))
	path := filepath.Join(t.TempDir(), "config")
	os.WriteFile(path, []byte("Host pod other *.example !test\nHost=work\n HostName wrong\n"), 0600)
	if got := strings.Join(sshAliases(path), " "); got != "pod other work" {
		t.Fatal(got)
	}
}

func TestSSHThreeDeviceFlow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("management fixture requires Unix paths")
	}
	t.Setenv("FERRY_NETWORK", "loopback")
	server := sshDevice(t, "storage", "")
	addr := server.serve()
	cfg, _ := testSSH(t, addr, server)
	laptop := sshDevice(t, "laptop", cfg)
	mini := sshDevice(t, "mini", cfg)
	_, port, _ := net.SplitHostPort(addr)
	host := "ferry-test:" + port
	laptop.put("start.md", "first")
	laptop.cmd(0, "add", "notes", laptop.root)
	args := []string{"connect", host, "--group", "notes", "--path", server.root}
	plan := laptop.cmd(0, append(args, "--dry-run")...)
	laptop.cmd(0, append(args, "--apply-plan", plan["plan"].(string))...)
	req := mini.cmd(0, "join", "notes", mini.root, "--via", host, "--peer", idOf(server), "--key", idOf(laptop))
	laptop.cmd(0, "sync", "notes", "--require", "storage")
	laptop.cmd(0, "approve", "notes", req["request"].(string), "--read-write")
	laptop.cmd(0, "sync", "notes", "--require", "storage")
	mini.cmd(0, "sync", "notes", "--require", "storage")
	mini.check("start.md", "first")
	mini.put("image.png", "\x89PNG\x00")
	mini.cmd(0, "sync", "notes", "--require", "storage")
	server.check("image.png", "\x89PNG\x00")
	server.put("while-offline.md", "reply")
	mini.cmd(0, "sync", "notes", "--require", "storage")
	mini.check("while-offline.md", "reply")
	for _, file := range []string{"start.md", "image.png", "while-offline.md"} {
		if err := os.Remove(filepath.Join(mini.root, file)); err != nil {
			t.Fatal(err)
		}
	}
	mini.cmd(5, "sync", "notes", "--require", "storage")
	laptop.cmd(0, "sync", "notes", "--require", "storage")
	laptop.check("while-offline.md", "reply")
	pending := laptop.cmd(0, "deletions", "notes")["requests"].(map[string]any)
	if len(pending) != 1 {
		t.Fatalf("expected one forwarded removal, got %v", pending)
	}
	for _, r := range pending {
		laptop.cmd(0, "deletions", "notes", "--cancel", r.(map[string]any)["ID"].(string))
	}
	laptop.cmd(0, "sync", "notes")
	mini.cmd(0, "sync", "notes")
	mini.check("start.md", "first")
	base := t.TempDir()
	server.cmd(0, "trust", "laptop", "--path", base)
	laptop.cmd(0, "add", "other", t.TempDir())
	laptop.cmd(0, "invite", "other", "storage", "--read-write")
	laptop.cmd(0, "sync", "other")
	if _, err := os.Stat(filepath.Join(base, "other")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(base, "existing"), 0700); err != nil {
		t.Fatal(err)
	}
	laptop.cmd(0, "add", "existing", t.TempDir())
	laptop.cmd(0, "invite", "existing", "storage", "--read-write")
	runCLI(laptop.home, []string{"sync", "existing"})
	if _, ok := server.cmd(0, "status")["folders"].(map[string]any)["existing"]; ok {
		t.Fatal("unreviewed existing root")
	}
}

func TestSSHFallbackAndPinning(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	a := sshDevice(t, "host", "")
	a.cmd(0, "add", "kb", a.root)
	addr := a.serve()
	cfg, _ := testSSH(t, addr)
	_, port, _ := net.SplitHostPort(addr)
	b := sshDevice(t, "visitor", cfg)
	attachDirect(t, a, b, "kb", "ferry-test:"+port)
	b.cmd(0, "device", "host", "tailscale", "--target", "untrusted")
	b.cmd(0, "sync", "kb", "--require", "host")
	other := newDevice(t, "impostor")
	b.cmd(0, "device", "host", "tailscale", "--target", other.serve())
	b.cmd(6, "sync", "kb", "--require", "host")
}

func TestUpgradeDeviceBook(t *testing.T) {
	_, b := pair(t, "--read-write")
	app, err := openApp(b.home)
	if err != nil {
		t.Fatal(err)
	}
	_, err = app.db.Exec("DROP TABLE local_settings")
	app.close()
	if err != nil {
		t.Fatal(err)
	}
	b.cmd(0, "device", "mac")
	b.cmd(0, "device", "mac", "tailscale", "--target", "off")
	if b.cmd(0, "device", "mac")["device"].(map[string]any)["NoTailnet"] != true {
		t.Fatal("migration overrode explicit route choice")
	}
	fresh := device{t, t.TempDir(), t.TempDir()}
	fresh.cmd(2, "init", "--yes")
	if _, err := os.Stat(filepath.Join(fresh.home, "device.key")); !os.IsNotExist(err) {
		t.Fatal("unsupported unattended init wrote a key")
	}
}

func TestSSHListenerPreflight(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	d := newDevice(t, "storage")
	a, e := openApp(d.home)
	if e != nil {
		t.Fatal(e)
	}
	defer a.close()
	a.address = "100.64.0.2:7417"
	q := setupRequest{Action: "preview", Group: "notes", Path: d.root, Owner: strings.Repeat("a", 64)}
	if _, _, e = a.bridgeCommand(string(encode(q))); e == nil || !strings.Contains(e.Error(), "alternate on") {
		t.Fatal("management accepted an unavailable loopback listener", e)
	}
	a.book.Alternate = true
	a.altAddress = "127.0.0.1:7417"
	if _, _, e = a.bridgeCommand(string(encode(q))); e != nil {
		t.Fatal(e)
	}
	a.book.Alternate = false
	q.Action = "attach"
	if _, _, e = a.bridgeCommand(string(encode(q))); e == nil || !strings.Contains(e.Error(), "alternate on") {
		t.Fatal("disabled before attach", e)
	}
}

func TestTrustPlansBindDirectory(t *testing.T) {
	_, d := pair(t, "--read-write")
	base := t.TempDir()
	path := filepath.Join(base, "trusted")
	if e := os.Mkdir(path, 0700); e != nil {
		t.Fatal(e)
	}
	args := []string{"trust", "mac", "--path", path}
	plan := d.cmd(0, append(args, "--dry-run")...)
	if e := os.Rename(path, filepath.Join(base, "original")); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(path, 0700); e != nil {
		t.Fatal(e)
	}
	d.cmd(5, append(args, "--apply-plan", plan["plan"].(string))...)
	if d.cmd(0, "device", "mac")["device"].(map[string]any)["Trust"] != "" {
		t.Fatal("replacement trusted")
	}
	fresh := d.cmd(0, append(args, "--dry-run")...)
	if fresh["path"] == nil || fresh["directory_id"] == plan["directory_id"] {
		t.Fatal("missing directory identity")
	}
	d.cmd(0, append(args, "--apply-plan", fresh["plan"].(string))...)
}

func TestSSHForwardKeyActivation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix shell for authorized_keys")
	}
	t.Setenv("FERRY_NETWORK", "loopback")
	d := sshDevice(t, "storage", "")
	sshConfig, _ := testSSH(t, d.serve(), d)
	c := config{Port: 7417, SSHConfig: sshConfig}
	local := t.TempDir()
	path := identityFile(local, "ferry-test")
	authorize := func() error { return setupForwardKey(t.Context(), local, c, "ferry-test", false, false) }
	remote := filepath.Join(d.root, ".ssh", "authorized_keys")
	if e := os.MkdirAll(filepath.Dir(remote), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink("do-not-touch", remote); e != nil {
		t.Fatal(e)
	}
	if e := authorize(); e == nil {
		t.Fatal("server accepted symlink")
	}
	if files, e := os.ReadDir(local); e != nil || len(files) != 0 {
		t.Fatal("failed authorization left a local identity or staging files")
	}
	if e := os.Remove(remote); e != nil {
		t.Fatal(e)
	}
	if e := authorize(); e != nil {
		t.Fatal(e)
	}
	key, e := os.ReadFile(path)
	if e != nil || len(key) == 0 {
		t.Fatal("missing active key")
	}
	pub, e := os.ReadFile(path + ".pub")
	line, err := os.ReadFile(remote)
	if e != nil || err != nil || !strings.Contains(string(line), strings.TrimSpace(string(pub))) {
		t.Fatal("wrong public identity installed")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if setupForwardKey(ctx, local, c, "ferry-test", false, false) == nil {
		t.Fatal("canceled operation succeeded")
	}
	if after, e := os.ReadFile(path); e != nil || string(after) != string(key) {
		t.Fatal("replaced a working key")
	}
}

func TestProvisionActiveService(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix management host")
	}
	t.Setenv("FERRY_NETWORK", "loopback")
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	cfg := filepath.Join(dir, "ssh-config")
	a := sshDevice(t, "owner", cfg)
	// Exercise the real inspection script with a disposable PATH. Only the
	// inspection command may reach the local shell.
	for name, script := range map[string]string{
		"ssh":       "for s do :; done\n[ \"$s\" = \"$INSPECT\" ] || exit 99\nexec /bin/sh -c \"$s\"",
		"id":        "echo 123",
		"launchctl": "[ \"$*\" = 'print gui/123/org.ferry.sync' ]",
		"ferry":     "echo '{\"version\":\"0.1.0-local\",\"protocol\":\"ferry/1\"}'",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("INSPECT", inspectHost)
	info := a.cmd(0, "provision", "peer", "--method", "inspect")
	if info["service_active"] != true || info["installed"] != "0.1.0-local" {
		t.Fatal(info)
	}
	for _, method := range []string{"brew", "apt", "binary"} {
		r := a.cmd(5, "provision", "peer", "--method", method, "--dry-run")
		if r["error"] != stopBeforeUpgrade || r["plan"] != nil {
			t.Fatal(r)
		}
	}
}

func TestPrepareUnresponsiveService(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix management host")
	}
	t.Setenv("FERRY_NETWORK", "loopback")
	d := newDevice(t, "peer")
	a, err := openApp(d.home)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	listener, err := net.Listen("unix", controlPath(d.home))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			var b [1024]byte
			conn.Read(b[:])
			conn.Close()
		}
	}()
	q := string(encode(setupRequest{Action: "prepare"}))
	r := d.cmd(1, "bridge-rpc", "--input-json", q)
	if !strings.Contains(fmt.Sprint(r["error"]), "ferry service start") || !strings.Contains(fmt.Sprint(r["error"]), "Continue setup") {
		t.Fatal(r)
	}
}
