package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Serve the LocalAPI status path on a pipe. A new transport on every
// inspection would strand a live connection for every daemon poll.
func TestLocalAPIReusesConnection(t *testing.T) {
	a := &app{}
	a.tailscale.OmitAuth = true
	var opened atomic.Int32
	a.tailscale.Dial = func(context.Context, string, string) (net.Conn, error) {
		c, s := net.Pipe()
		opened.Add(1)
		t.Cleanup(func() { c.Close(); s.Close() })
		go func() {
			r := bufio.NewReader(s)
			for {
				req, e := http.ReadRequest(r)
				if e != nil {
					return
				}
				req.Body.Close()
				body := `{"BackendState":"Running","TailscaleIPs":["100.64.0.1"]}`
				fmt.Fprintf(s, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
			}
		}()
		return c, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for range 20 {
		n, e := a.tailnet(ctx)
		if e != nil || n.IP != "100.64.0.1" {
			t.Fatal(n, e)
		}
	}
	if n := opened.Load(); n != 1 {
		t.Fatalf("20 polls opened %d connections", n)
	}
}

func scripted(t *testing.T, home string, answers []string, selections ...int) (*wizard, *bytes.Buffer) {
	t.Helper()
	buf := new(bytes.Buffer)
	w := &wizard{home: home, out: buf}
	w.line = func(label string, _ bool) (string, error) {
		fmt.Fprintln(buf, label)
		if len(answers) == 0 {
			return "", io.EOF
		}
		a := answers[0]
		answers = answers[1:]
		return a, nil
	}
	w.choose = func(label string, items ...string) (int, error) {
		fmt.Fprintln(buf, label)
		if len(selections) == 0 {
			return 0, io.EOF
		}
		i := selections[0]
		selections = selections[1:]
		if i < 0 || i >= len(items) {
			t.Fatalf("no item %d for %v", i, items)
		}
		return i, nil
	}
	return w, buf
}

func TestWizardLocal(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	d := device{t, filepath.Join(t.TempDir(), "state"), filepath.Join(t.TempDir(), "notes")}
	w, buf := scripted(t, d.home, []string{"writer", d.root, "yes", ""}, 0, 2)
	if err := w.run(); err != nil {
		t.Fatal(err, buf)
	}
	for _, s := range []string{"Ahoy! Welcome to Ferry.", "Folder is empty", "Read access checked", "Setup saved"} {
		if !strings.Contains(buf.String(), s) {
			t.Fatal(buf)
		}
	}
	if _, err := os.Stat(filepath.Join(d.home, "device.key")); !os.IsNotExist(err) {
		t.Fatal("created identity before choosing transport")
	}
	if files, _ := os.ReadDir(d.root); len(files) != 0 {
		t.Fatal("probe left files behind")
	}
	if _, err := checkFolderPath(filepath.Join(d.home, "sub"), d.home, nil); err == nil {
		t.Fatal("accepted state")
	}
	if _, err := checkFolderPath(filepath.Dir(d.root), d.home, []string{d.root}); err == nil {
		t.Fatal("accepted overlapping root")
	}
	d.put("a.md", "a")
	d.put("images/b.png", "abcd")
	d.put(".env", "do not count")
	report, err := inspectFolder(d.root)
	if err != nil || report.files != 2 || report.ignored != 1 || report.dirs != 1 || report.bytes != 5 {
		t.Fatal(report, err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(d.root, "a.md"), filepath.Join(d.root, "link")); err != nil {
			t.Fatal(err)
		}
		report, err = inspectFolder(d.root)
		if err != nil || report.skipped != 1 || report.files != 2 {
			t.Fatal(report, err)
		}
	}
	s := filepath.Join(d.root, "ima")
	if path, _, ok := completeFolder(s, len(s), '\t'); !ok || path != filepath.Join(d.root, "images")+string(filepath.Separator) {
		t.Fatal(path)
	}
	if strings.ContainsAny(display("bad\x1b[2J\n\u202e"), "\x1b\n\u202e") {
		t.Fatal("unsafe output")
	}
	if interactiveInit([]string{"init", "--json"}) || interactiveInit([]string{"init", "--transport", "ssh"}) {
		t.Fatal("script would prompt")
	}
}

func TestWizardRetryAndExisting(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	a := newDevice(t, "writer")
	key := a.cmd(0, "identity")["key"]
	a.cmd(0, "add", "team", a.root)
	w, buf := scripted(t, a.home, nil, 2)
	if err := w.run(); err != nil {
		t.Fatal(err, buf)
	}
	if key != a.cmd(0, "identity")["key"] {
		t.Fatal("identity changed")
	}
	w, buf = scripted(t, a.home, []string{filepath.Join(a.root, "sub")}, 0)
	if e := w.run(); !errors.Is(e, io.EOF) || !strings.Contains(buf.String(), "overlaps") {
		t.Fatal(e, buf)
	}
	if _, e := os.Stat(filepath.Join(a.root, "sub")); !os.IsNotExist(e) {
		t.Fatal("created a nested folder")
	}
}

func TestWizardUnverifiedOwner(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	a, b := newDevice(t, "owner"), newDevice(t, "client")
	a.cmd(0, "add", "books", a.root)
	addr := a.serve()
	w, _ := scripted(t, b.home, []string{""})
	if err := w.join("books", b.root, addr); err == nil {
		t.Fatal("accepted unverified owner")
	}
	if len(a.cmd(0, "requests")["requests"].(map[string]any)["books"].(map[string]any)) != 0 || len(b.cmd(0, "status")["folders"].(map[string]any)) != 0 {
		t.Fatal("unverified request persisted")
	}
}

func TestWizardFirstSync(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	for _, role := range []string{read, write} {
		t.Run(role, func(t *testing.T) {
			a := newDevice(t, "owner")
			a.put("note.md", "on owner")
			a.cmd(0, "add", "books", a.root)
			addr := a.serve()
			b := device{t, filepath.Join(t.TempDir(), "state"), t.TempDir()}
			if role == write {
				b.put("image.png", "png")
			}
			answers := []string{"laptop", b.root, addr, "books"}
			if role == write {
				answers = append(answers, "y")
			}
			answers = append(answers, "y", "")
			w, out := scripted(t, b.home, answers, 1, 1)
			owner, _ := scripted(t, a.home, []string{"y"}, 1, 1)
			if role == read {
				owner, _ = scripted(t, a.home, []string{"y"}, 1, 2)
			}
			approved := make(chan error, 1)
			go func() { approved <- owner.run() }()
			if err := w.run(); err != nil {
				t.Fatal(err, out)
			}
			if e := <-approved; e != nil {
				t.Fatal(e)
			}
			for _, msg := range []string{"Access granted · " + role, "First sync preview", "Setup paused"} {
				if !strings.Contains(out.String(), msg) {
					t.Fatal(out)
				}
			}
			if _, err := os.Stat(filepath.Join(b.root, "note.md")); !os.IsNotExist(err) {
				t.Fatal("transferred before consent")
			}
			b.cmd(5, "sync", "books")
			if b.cmd(0, "status", "books")["paused"] != true {
				t.Fatal("automatic sync could bypass review")
			}
			retry, log := scripted(t, b.home, []string{"yes", "yes"}, 1)
			if err := retry.run(); err != nil {
				t.Fatal(err, log)
			}
			if !strings.Contains(log.String(), "Smooth sailing!") {
				t.Fatal(log)
			}
			b.check("note.md", "on owner")
			if role == write {
				a.check("image.png", "png")
			}
			b.cmd(0, "sync", "books")
		})
	}
}

func TestWizardDecision(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	a := newDevice(t, "vps")
	b := newDevice(t, "mac")
	a.cmd(0, "add", "notes", a.root)
	addr := a.serve()
	id := b.cmd(0, "join", "notes", b.root, "--owner", addr)["request"].(string)
	req := request{ID: id, Name: "mac", Key: "different"}
	w, _ := scripted(t, a.home, nil, 1, 3)
	if err := w.reviewRequest("notes", req); err == nil {
		t.Fatal("approved changed request")
	}
	req.Key = b.cmd(0, "identity")["key"].(string)
	if err := w.reviewRequest("notes", req); err != nil {
		t.Fatal(err)
	}
	b.cmd(6, "sync", "notes", "--dry-run")
	if len(a.cmd(0, "status", "notes")["members"].(map[string]any)) != 1 {
		t.Fatal("unexpected member")
	}
}

func TestWizardSSHPlanChanged(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	a := sshDevice(t, "vps", "")
	a.put("first.md", "first")
	a.cmd(0, "add", "notes", a.root)
	addr := a.serve()
	_, port, _ := net.SplitHostPort(addr)
	cfg, _ := testSSH(t, addr)
	b := sshDevice(t, "client", cfg)
	req := b.cmd(0, "join", "notes", b.root, "--owner", "ferry-test:"+port)
	a.cmd(0, "approve", "notes", req["request"].(string), "--read-write")
	b.cmd(0, "pause", "notes")
	w, out := scripted(t, b.home, nil)
	w.line = func(label string, _ bool) (string, error) {
		if strings.Contains(label, "backups") {
			a.put("second.md", "second")
		}
		return "yes", nil
	}
	if e := w.resume("notes"); e == nil || !strings.Contains(e.Error(), "plan changed") {
		t.Fatal(e, out)
	}
	if !strings.Contains(out.String(), "SSH tunnel established") {
		t.Fatal(out)
	}
	if files, _ := os.ReadDir(b.root); len(files) != 0 {
		t.Fatal("stale plan applied")
	}
	state := b.cmd(0, "status", "notes")
	if state["paused"] != true {
		t.Fatal("join not paused")
	}
}
