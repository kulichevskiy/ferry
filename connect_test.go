package main

import (
	"fmt"
	"io"
	"net"
	"os"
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
		if r.Type != "exec" || ssh.Unmarshal(r.Payload, &cmd) != nil || cmd.Value != remotePath+"exec ferry bridge" {
			r.Reply(false, nil)
			continue
		}
		r.Reply(true, nil)
		b, e := io.ReadAll(c)
		if e != nil {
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
	a.put("note.md", "written on the laptop")
	a.cmd(0, "add", "notes", a.root)
	_, port, _ := net.SplitHostPort(addr)
	path := filepath.Join(b.root, "folder with ' and $stuff")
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
	v := a.cmd(0, "revoke", "kb", "hermes", "--dry-run")
	a.cmd(0, "pause", "kb")
	a.cmd(5, "revoke", "kb", "hermes", "--apply-plan", fmt.Sprint(v["plan"]))
	path := filepath.Join(t.TempDir(), "config")
	os.WriteFile(path, []byte("Host pod other *.example !test\nHost=work\n HostName wrong\n"), 0600)
	if got := strings.Join(sshAliases(path), " "); got != "pod other work" {
		t.Fatal(got)
	}
}
