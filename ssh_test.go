package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"
)

func TestSSHOptions(t *testing.T) {
	d := device{t, filepath.Join(t.TempDir(), "h"), t.TempDir()}
	d.cmd(2, "init", "--transport", "bad")
	d.cmd(0, "init", "--transport", "ssh", "--name", "alpha")
	d.cmd(2, "sync", "notes", "--transport", "ssh")
	if got := d.cmd(0, "doctor")["transport"]; got != "ssh" {
		t.Fatal(got)
	}
	for _, bad := range []string{"-oProxyCommand=bad", "ab cd", "user@-host", "host;echo", "a@b@c", "a$(id)", "a\nb", "host:0", "h:65536", "h:22:23", "h:xyz", "user:pass@host", "a@b/dir"} {
		d.cmd(2, "join", "notes", d.root, "--owner", bad)
	}
	if len(d.cmd(0, "status")["folders"].(map[string]any)) != 0 {
		t.Fatal("invalid destination persisted a group")
	}
	host, port, err := parseSSHTarget("user@studio-2:7841", 7417)
	if err != nil || host != "user@studio-2" || port != "127.0.0.1:7841" {
		t.Fatal(host, port, err)
	}
	g := &group{Policy: policy{Members: map[string]member{"other": {"peer", "untrusted", write}}}}
	a := app{cfg: config{Transport: "ssh"}}
	if a.sshTarget(g, "other") != "" {
		t.Fatal("used remote data as SSH destination")
	}
	a.cfg.SSHPeers = map[string]string{"peer": "trusted"}
	if a.sshTarget(g, "other") != "trusted" {
		t.Fatal("local route ignored")
	}
	var legacy config
	if err := legacy.validateTransport(); err != nil || legacy.Transport != transportTailscale {
		t.Fatal("old config must use Tailscale")
	}
}

// Serve only direct-tcpip channels to one disposable local Ferry listener.
// The real OpenSSH client must authenticate with a temporary key.
func testSSH(t *testing.T, dest string, remote ...device) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("OpenSSH client unavailable")
	}
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		// File mode 0600 does not restrict inherited Windows permissions.
		// Limit the temporary directory before writing the SSH identity.
		current, err := user.Current()
		if err != nil {
			t.Fatal(err)
		}
		grant := "*" + current.Uid + ":(OI)(CI)F"
		if out, err := exec.Command("icacls.exe", dir, "/inheritance:r", "/grant:r", grant).CombinedOutput(); err != nil {
			t.Fatalf("restrict temporary SSH directory: %v: %s", err, out)
		}
	}
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		return filepath.ToSlash(p)
	}
	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	host, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	pub, clientKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(clientKey, "ferry-test")
	if err != nil {
		t.Fatal(err)
	}
	client := write("identity", pem.EncodeToMemory(block))
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	server := &ssh.ServerConfig{PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if c.User() != "tester" || !bytes.Equal(k.Marshal(), key.Marshal()) {
			return nil, errors.New("wrong test identity")
		}
		return nil, nil
	}}
	server.AddHostKey(host)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	known := write("known_hosts", fmt.Appendf(nil, "[127.0.0.1]:%d %s", port, ssh.MarshalAuthorizedKey(host.PublicKey())))
	configPath := write("ssh_config", fmt.Appendf(nil, `Host ferry-test
    HostName 127.0.0.1
    Port %d
    User tester
    IdentityFile "%s"
    IdentitiesOnly yes
    IdentityAgent none
    UserKnownHostsFile "%s"
    GlobalKnownHostsFile none
`, port, client, known))
	var wg sync.WaitGroup
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	wg.Go(func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer raw.Close()
				raw.SetDeadline(time.Now().Add(20 * time.Second))
				conn, channels, req, err := ssh.NewServerConn(raw, server)
				if err != nil {
					return
				}
				defer conn.Close()
				go ssh.DiscardRequests(req)
				for ch := range channels {
					if ch.ChannelType() == "session" && len(remote) == 1 {
						sshBridgeFixture(ch, remote[0])
						// Let OpenSSH drain the exit status before closing the transport.
						_ = conn.Wait()
						return
					}
					var f struct {
						Target string
						Port   uint32
						Origin string
						From   uint32
					}
					if ch.ChannelType() != "direct-tcpip" || ssh.Unmarshal(ch.ExtraData(), &f) != nil || fmt.Sprintf("%s:%d", f.Target, f.Port) != dest {
						ch.Reject(ssh.Prohibited, "unexpected destination")
						continue
					}
					up, err := net.DialTimeout("tcp", dest, time.Second)
					if err != nil {
						ch.Reject(ssh.ConnectionFailed, "unavailable")
						continue
					}
					defer up.Close()
					tunnel, requests, err := ch.Accept()
					if err != nil {
						return
					}
					defer tunnel.Close()
					go ssh.DiscardRequests(requests)
					done := make(chan struct{})
					go func() {
						defer close(done)
						io.Copy(up, tunnel)
						up.Close()
					}()
					io.Copy(tunnel, up)
					// Let OpenSSH drain the final reply before closing the
					// transport. The client closes its side after reading it.
					tunnel.CloseWrite()
					<-done
					return
				}
			})
		}
	})
	return configPath, known
}

func sshDevice(t *testing.T, name, configPath string) device {
	t.Helper()
	d := device{t, filepath.Join(t.TempDir(), "h"), t.TempDir()}
	d.cmd(0, "init", "--transport", "ssh", "--name", name)
	if configPath != "" {
		p := filepath.Join(d.home, "config.yaml")
		file, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		err = yaml.NewEncoder(file).Encode(map[string]string{"ssh_config": configPath})
		if e := errors.Join(err, file.Close()); e != nil {
			t.Fatal(e)
		}
	}
	return d
}

func TestSSHExchange(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	a := sshDevice(t, "writer", "")
	a.put("hello.md", "hello")
	a.put("img/image.png", "\x89PNG\x00")
	a.cmd(0, "add", "notes", a.root)
	addr := a.serve()
	host, port, _ := net.SplitHostPort(addr)
	if host != "127.0.0.1" {
		t.Fatal(addr)
	}
	cfg, known := testSSH(t, addr)
	b := sshDevice(t, "worker", cfg)
	b.put("reply.md", "reply")
	req := b.cmd(0, "join", "notes", b.root, "--owner", "ferry-test:"+port)
	if req["owner_key"] != a.cmd(0, "identity")["key"] {
		t.Fatal(req)
	}
	b.cmd(5, "sync", "notes", "--dry-run")
	members := a.cmd(0, "approve", "notes", req["request"].(string), "--read-write")
	for _, m := range members["members"].(map[string]any) {
		if m.(map[string]any)["Address"] != "" {
			t.Fatal("SSH route leaked to policy")
		}
	}
	plan := b.cmd(0, "sync", "notes", "--dry-run")
	if plan["send"] != float64(1) || plan["receive"] != float64(2) {
		t.Fatal(plan)
	}
	b.cmd(5, "sync", "notes")
	b.cmd(0, "sync", "notes", "--apply-plan", plan["plan"].(string), "--require", "writer")
	b.check("hello.md", "hello")
	b.check("img/image.png", "\x89PNG\x00")
	a.check("reply.md", "reply")
	quiet := b.cmd(0, "sync", "notes", "--all")
	if quiet["sent"] != float64(0) || quiet["received"] != float64(0) {
		t.Fatal(quiet)
	}
	if v := a.cmd(3, "sync", "notes", "--all"); v["inbound_only"].([]any)[0] != "worker" {
		t.Fatal(v)
	}
	if d := b.cmd(0, "doctor"); d["tailscale"] != nil || d["transport"] != "ssh" {
		t.Fatal(d)
	}
	if p := b.cmd(0, "peers"); len(p["available"].(map[string]any)) != 1 {
		t.Fatal(p)
	}
	a.put("hello.md", "new owner content")
	b.put("reply.md", "new peer content")
	b.cmd(0, "sync", "notes", "--require", "writer")
	b.check("hello.md", "new owner content")
	a.check("reply.md", "new peer content")
	// A replacement TLS identity is rejected even with the right SSH host key.
	app, err := openApp(b.home)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	_, err = app.dial(ctx, "ferry-test:"+port, strings.Repeat("0", 64))
	cancel()
	app.close()
	if !errors.Is(err, denied) {
		t.Fatalf("Ferry key mismatch: %v", err)
	}
	if err := os.WriteFile(known, nil, 0600); err != nil {
		t.Fatal(err)
	}
	b.put("blocked.md", "must stay local")
	fail := b.cmd(3, "sync", "notes", "--all", "--timeout", "3s")
	if !strings.Contains(fmt.Sprint(fail["offline"]), "SSH") {
		t.Fatal(fail)
	}
	if _, err := os.Stat(filepath.Join(a.root, "blocked.md")); !os.IsNotExist(err) {
		t.Fatal("unknown SSH key accepted")
	}
}

func TestSSHRecovery(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	a := sshDevice(t, "writer", "")
	a.put("one.md", "original")
	a.cmd(0, "add", "notes", a.root)
	server := a.serve()
	_, port, _ := net.SplitHostPort(server)
	cfg, _ := testSSH(t, server)
	b := sshDevice(t, "worker", cfg)
	req := b.cmd(0, "join", "notes", b.root, "--owner", "ferry-test:"+port)
	a.cmd(0, "approve", "notes", req["request"].(string), "--read-only")
	b.cmd(0, "sync", "notes")
	b.put("one.md", "private")
	b.cmd(0, "sync", "notes")
	b.check("one.md", "original")
	export := filepath.Join(t.TempDir(), "rescue")
	a.cmd(0, "recovery", "export", "notes", "--output", export)
	survivor := b.serve()
	_, port, _ = net.SplitHostPort(survivor)
	cfg, _ = testSSH(t, survivor)
	c := sshDevice(t, "replacement", cfg)
	c.cmd(0, "recovery", "import", "notes", c.root, "--input", export, "--peer", "ferry-test:"+port)
	c.cmd(0, "sync", "notes", "--require", "worker")
	c.check("one.md", "original")
	c.put("one.md", "replacement")
	c.cmd(0, "sync", "notes", "--all")
	b.check("one.md", "replacement")
}

func TestSSHTunnelFinalReply(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg, _ := testSSH(t, ln.Addr().String())
	a := app{cfg: config{SSHConfig: cfg, Port: ln.Addr().(*net.TCPAddr).Port}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	ln.SetDeadline(deadline)
	client, err := a.dialSSH(ctx, "ferry-test")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server, err := ln.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	// Close the service before reading a reply larger than a pipe buffer.
	server.SetDeadline(deadline)
	want := bytes.Repeat([]byte("final reply\n"), 32<<10)
	_, err = server.Write(want)
	if err := errors.Join(err, server.Close()); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if n, err := io.ReadFull(client, got); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("received %d of %d bytes: %v", n, len(want), err)
	}
}

func TestSSHTunnelTimeout(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	hung, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hung.Close()
	cfg, _ := testSSH(t, hung.Addr().String())
	_, port, _ := net.SplitHostPort(hung.Addr().String())
	d := sshDevice(t, "worker", cfg)
	a, err := openApp(d.home)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := a.dial(ctx, "ferry-test:"+port, ""); err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("SSH timeout took %s, error %v", time.Since(start), err)
	}
}

func TestSSHExistingGroup(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	a, b := newDevice(t, "writer"), newDevice(t, "worker")
	a.put("saved.md", "before")
	a.cmd(0, "add", "notes", a.root)
	t.Run("original-transport", func(t *testing.T) {
		owner := a
		owner.t = t
		req := b.cmd(0, "join", "notes", b.root, "--owner", owner.serve())
		owner.cmd(0, "approve", "notes", req["request"].(string), "--read-write")
		b.cmd(0, "sync", "notes")
	})
	before := b.cmd(0, "status", "notes")
	change := func(d device, sshConfig, target string) {
		t.Helper()
		p := filepath.Join(d.home, "config.yaml")
		v, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var cfg config
		if err := yaml.Unmarshal(v, &cfg); err != nil {
			t.Fatal(err)
		}
		cfg.Transport = transportSSH
		cfg.SSHConfig = sshConfig
		if target != "" {
			cfg.SSHPeers = map[string]string{"writer": target}
		}
		v, err = yaml.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, v, 0600); err != nil {
			t.Fatal(err)
		}
	}
	change(a, "", "")
	addr := a.serve()
	_, port, _ := net.SplitHostPort(addr)
	cfg, _ := testSSH(t, addr)
	change(b, cfg, "")
	// The old signed IP must not be interpreted as a local SSH login.
	b.cmd(3, "sync", "notes", "--all")
	change(b, cfg, "ferry-test:"+port)
	a.put("saved.md", "after")
	b.put("reply.md", "ok")
	b.cmd(0, "sync", "notes", "--all")
	b.check("saved.md", "after")
	a.check("reply.md", "ok")
	after := b.cmd(0, "status", "notes")
	if before["id"] != after["id"] || before["self"] != after["self"] || before["role"] != after["role"] {
		t.Fatal("migration changed existing membership")
	}
}
