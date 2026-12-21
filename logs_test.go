package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLogsRootDeviceChange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix device number and inode")
	}
	d := newDevice(t, "laptop")
	d.put("private.md", "local text")
	d.cmd(0, "add", "private-folder", d.root)
	a, err := openApp(d.home)
	if err != nil {
		t.Fatal(err)
	}
	g := a.groups["private-folder"]
	_, ino, _ := strings.Cut(fileIdentity(d.root), ":")
	g.RootID = "999999999:" + ino
	err = a.save("private-folder")
	a.close()
	if err != nil {
		t.Fatal(err)
	}

	for range 2 {
		d.cmd(1, "sync", "private-folder")
	}
	d.check("private.md", "local text")
	log, err := os.ReadFile(filepath.Join(d.home, "activity.log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(log), "reason=root_device_changed") != 2 || strings.Contains(string(log), "private") || strings.Contains(string(log), d.root) {
		t.Fatalf("expected a safe reason on each failed attempt, got %q", log)
	}
	rows := d.cmd(0, "logs", "private-folder", "--lines", "1")["logs"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["reason"] != "root_device_changed" {
		t.Fatal(rows)
	}
}

func TestLogsLegacyAndFilter(t *testing.T) {
	d := device{t, t.TempDir(), t.TempDir()}
	path := filepath.Join(d.home, "activity.log")
	const old = "2026-03-02T10:00:00Z group=ab5aa970 code=3 backups=0\n"
	const fresh = "2026-03-02T10:00:20Z group=ab5aa970 code=1 backups=1 reason=root_identity_changed watcher_error\n"
	const other = "2026-03-02T10:00:30Z group=ffffffff code=0 backups=0\n"
	if err := os.WriteFile(path+".1", []byte(strings.Repeat(old, 32)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(fresh+other+"invalid\x1b[2J\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if rows := d.cmd(0, "logs")["logs"].([]any); len(rows) != 30 {
		t.Fatal("default tail size", len(rows))
	}
	rows := d.cmd(0, "logs", "notes", "--lines", "2")["logs"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["reason"] != "no_peer_exchange" || rows[1].(map[string]any)["watcher_error"] != true {
		t.Fatal(rows)
	}
	if len(d.cmd(0, "logs", "--lines", "0")["logs"].([]any)) != 0 {
		t.Fatal("expected an empty tail")
	}
	d.cmd(2, "logs", "--lines", "-1")
	d.cmd(2, "logs", "--lines", "bad")
	d.cmd(2, "logs", "--all")
	d.cmd(2, "logs", "a", "b")
	d.cmd(2, "sync", "--follow")
	d.cmd(2, "events", "--lines", "1")
	files, err := os.ReadDir(d.home)
	if err != nil || len(files) != 2 {
		t.Fatalf("logs created state: %v %v", files, err)
	}
}

func TestLogFollowAcrossRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "activity.log")
	r := logReader{path: path}
	poll := func(want ...int) {
		t.Helper()
		rows, err := r.poll()
		if err != nil || len(rows) != len(want) {
			t.Fatalf("want %v, got %v, err=%v", want, rows, err)
		}
		for i, code := range want {
			if rows[i].Code != code {
				t.Fatalf("want %v, got %v", want, rows)
			}
		}
	}
	appendLog := func(s string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString(s)
		if e := f.Close(); err != nil || e != nil {
			t.Fatal(err, e)
		}
	}
	const line = "2026-03-02T10:00:00Z group=ab5aa970 code=3 backups=0"
	poll()
	appendLog(line)
	poll()
	appendLog("\n" + line + "\n")
	poll(3, 3)
	poll()
	appendLog(line + "\n")
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	appendLog(strings.Replace(line, "code=3", "code=0", 1) + "\n")
	poll(3, 0)
	poll()
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	poll()
	appendLog(line + "\n")
	poll(3)
}

func TestLogPrivacyAndReasons(t *testing.T) {
	d := newDevice(t, "laptop")
	d.cmd(0, "add", "notes", d.root)
	a, err := openApp(d.home)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	a.listenError, a.watchError = "private address", "private path"
	out := result{"offline": map[string]string{"private device": "unavailable: " + sshHandshakeFailure + ": private target"}}
	a.logEvent("notes", 3, syncReason(out, 3, nil))
	got, err := os.ReadFile(filepath.Join(d.home, "activity.log"))
	if err != nil || strings.Contains(string(got), "private") || strings.Contains(string(got), "notes") {
		t.Fatal(string(got), err)
	}
	entry, ok := parseLogLine([]byte(strings.TrimSpace(string(got))))
	if !ok || !entry.ListenerError || !entry.WatcherError || entry.Reason != "ssh_tunnel_or_handshake_failed" {
		t.Fatal(entry)
	}
	if syncReason(out, 0, nil) != "synced_with_offline_peers" || syncReason(nil, 1, errRootUnavailable) != "root_unavailable" {
		t.Fatal("incorrect failure category")
	}
	// The CLI can read local logs while this process holds the profile lock.
	d.cmd(0, "logs", "notes")
}

func TestLogRejectNonRegularFile(t *testing.T) {
	d := device{t, t.TempDir(), t.TempDir()}
	if err := os.Mkdir(filepath.Join(d.home, "activity.log"), 0700); err != nil {
		t.Fatal(err)
	}
	d.cmd(1, "logs")
}

func TestLogAttentionReasons(t *testing.T) {
	for _, tc := range []struct {
		out  result
		want string
	}{
		{result{"conflicts": []conflict{{}}}, "conflict"},
		{result{"pending": &deletion{}}, "deletion_pending"},
		{result{"pending": (*deletion)(nil), "quarantined": 1}, "quarantined"},
		{result{"plan": "private"}, "review_plan"},
		{result{"status": "awaiting approval"}, "awaiting_approval"},
	} {
		if got := syncReason(tc.out, 5, nil); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}
