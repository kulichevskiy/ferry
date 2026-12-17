package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

type alert struct {
	Group, Kind string
	Count       int
}

func (a *app) attention(now time.Time) []alert {
	if a.errorsSince == nil {
		a.errorsSince = map[string]time.Time{}
	}
	out := []alert{}
	for _, name := range slices.Sorted(maps.Keys(a.groups)) {
		g := a.groups[name]
		add := func(kind string, n int) {
			if n > 0 {
				out = append(out, alert{name, kind, n})
			}
		}
		add("request", len(g.Requests))
		add("conflict", len(g.conflicts()))
		batches := len(g.Proposals)
		if g.Pending != nil && g.Pending.Blocked {
			batches++
		}
		add("deletion", batches)
		if !g.Paused && (g.LastError != "" || len(g.Offline) > 0 || a.listenError != "" || a.watchError != "") {
			start, known := a.errorsSince[name]
			if !known {
				a.errorsSince[name] = now
			} else if now.Sub(start) >= 5*time.Minute {
				add("sync error", 1)
			}
		} else {
			delete(a.errorsSince, name)
		}
	}
	if n := len(a.book.Incoming); n > 0 {
		out = append(out, alert{"", "invitation", n})
	}
	return out
}
func (a *app) notifications(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	previous := ""
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			a.mu.Lock()
			events := a.attention(now)
			quiet := a.book.Quiet
			a.mu.Unlock()
			if len(events) == 0 || quiet {
				previous = ""
				continue
			}
			id := hash(encode(events))
			if id == previous {
				continue
			}
			previous = id
			if !loopback() {
				sendNotification(ctx, events)
			}
		}
	}
}
func sendNotification(ctx context.Context, events []alert) {
	short, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// Only use our own event categories. Never interpolate a path or a peer
	// label into an OS command or show one on the lock screen.
	kinds := []string{}
	for _, event := range events {
		if !slices.Contains(kinds, event.Kind) {
			kinds = append(kinds, event.Kind)
		}
	}
	body := "Review in Ferry · " + strings.Join(kinds, ", ")
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(short, "/usr/bin/osascript", "-e", "on run argv", "-e", `display notification (item 1 of argv) with title "Ferry"`, "-e", "end run", body)
	case "linux":
		cmd = exec.CommandContext(short, "notify-send", "--", "Ferry", body)
	case "windows":
		cmd = exec.CommandContext(short, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `Add-Type -AssemblyName System.Windows.Forms; $n = New-Object System.Windows.Forms.NotifyIcon; $n.Icon = [Drawing.SystemIcons]::Information; $n.Visible = $true; $n.ShowBalloonTip(4000,'Ferry',$env:FERRY_NOTICE,0); Start-Sleep 5; $n.Dispose()`)
		cmd.Env = append(os.Environ(), "FERRY_NOTICE="+body)
	default:
		return
	}
	_ = cmd.Run()
}
func (a *app) events(args []string) (result, int, error) {
	if len(args) != 0 {
		if len(args) != 1 || args[0] != "on" && args[0] != "off" {
			return nil, 2, errors.New("use events on or off")
		}
		a.book.Quiet = args[0] == "off"
		if e := a.saveBook(); e != nil {
			return nil, 1, e
		}
	}
	return result{"notifications": !a.book.Quiet, "events": a.attention(time.Now())}, 0, nil
}

// Service lifecycle belongs to the invoking CLI, never to the process holding
// the database lock. Do not repair mismatched profiles or regenerate keys.
func repairCLI(home string, o options) ([]byte, int) {
	if o["--yes"] != "" {
		return response(nil, 2, errors.New("review the proposed repair first"))
	}
	b, code := runCLI(home, []string{"doctor", "--json"})
	var check struct {
		Device    string
		Listening string
		Listener  string `json:"listener_error"`
		Watcher   string `json:"watcher_error"`
		Folders   map[string]string
	}
	if json.Unmarshal(b, &check) != nil || check.Device == "" {
		return b, code
	}
	var actions []string
	if check.Listening == "" && check.Listener == "" {
		actions = append(actions, "start matching user service")
	}
	if len(check.Folders) > 0 || check.Listener != "" || check.Watcher != "" {
		actions = append(actions, "retry active folders and report remaining problems")
	}
	if len(actions) == 0 {
		return response(result{"status": "healthy"}, 0, nil)
	}
	id := hash(encode([]any{version, home, actions, check}))
	out := result{"actions": actions, "plan": id}
	if o["--dry-run"] != "" || o["--apply-plan"] == "" {
		return response(out, 0, nil)
	}
	if o["--apply-plan"] != id {
		return response(nil, 5, errors.New("repair plan changed"))
	}
	if check.Listening == "" && check.Listener == "" {
		if e := ensureService(home); e != nil {
			return response(out, 1, e)
		}
	}
	if len(check.Folders) > 0 {
		if r, c := runCLI(home, []string{"sync", "--json"}); c != 0 {
			return r, c
		}
	}
	return runCLI(home, []string{"doctor", "--json"})
}
func (w *wizard) doctorMenu() error {
	var report result
	b, _ := runCLI(w.home, []string{"doctor", "--json"})
	if json.Unmarshal(b, &report) != nil {
		return errors.New("invalid diagnostics")
	}
	w.info("Device · " + fmt.Sprint(report["device"]))
	w.info("Listening · " + fmt.Sprint(report["listening"]))
	for _, k := range []string{"listener_error", "watcher_error", "error"} {
		if report[k] != nil && report[k] != "" {
			w.warn(fmt.Sprint(report[k]))
		}
	}
	if folders, ok := report["folders"].(map[string]any); ok {
		for n, msg := range folders {
			w.warn(n + " · " + fmt.Sprint(msg))
		}
	}
	var v struct {
		Notifications bool
		Events        []alert
	}
	if e := w.call(&v, "events"); e != nil {
		return e
	}
	for _, a := range v.Events {
		w.info(fmt.Sprintf("%s · %s · %d", a.Group, a.Kind, a.Count))
	}
	toggle := "on"
	if v.Notifications {
		toggle = "off"
	}
	i, e := w.choose("Diagnostics", "Review fixes", "Check a remote installation", "Turn notifications "+toggle, "Back")
	if e != nil {
		return e
	}
	switch i {
	case 0:
		var plan struct {
			Actions []string
			Plan    string
		}
		if e = w.call(&plan, "doctor", "--fix", "--dry-run"); e != nil {
			return e
		}
		if len(plan.Actions) == 0 {
			w.ok("No repairs required")
			return nil
		}
		for _, s := range plan.Actions {
			w.info("  " + s)
		}
		ok, e := w.confirm("Apply these repairs?")
		if e != nil || !ok {
			return e
		}
		return w.show("doctor", "--fix", "--apply-plan", plan.Plan)
	case 1:
		host, e := w.ask("SSH host", "", false)
		if e != nil {
			return e
		}
		closeLogin, e := w.login(host)
		if e != nil {
			return e
		}
		defer closeLogin()
		r, e := w.provision(host, "inspect", "")
		if e != nil {
			return e
		}
		w.info("Remote version · " + fmt.Sprint(r["installed"]))
		if r["installed"] != version {
			method, e := w.pick("Install matching version", []string{"brew", "apt", "binary"})
			if e != nil || method == "" {
				return e
			}
			_, e = w.provision(host, method, "Update Ferry via "+method+"?")
			return e
		}
		_, e = w.provision(host, "service", "Ensure the matching remote service is running?")
		return e
	case 2:
		return w.show("events", toggle)
	}
	return nil
}

type checkpoint struct{ Group, Host string }

func (w *wizard) connectWithResume(n, host string) error {
	path := filepath.Join(w.home, "connection.json")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		if err = exclusive(path, encode(checkpoint{n, host})); err != nil {
			return err
		}
	}
	if err := w.connectHost(n, host); err != nil {
		return err
	}
	b, e := os.ReadFile(path)
	if e == nil && string(b) == string(encode(checkpoint{n, host})) {
		return os.Remove(path)
	}
	return nil
}
func (w *wizard) resumeConnect() error {
	path := filepath.Join(w.home, "connection.json")
	b, e := os.ReadFile(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	var last checkpoint
	if e != nil || json.Unmarshal(b, &last) != nil {
		return errors.New("inspect the unfinished Ferry connection record")
	}
	i, e := w.choose("Unfinished setup · "+last.Group+" on "+last.Host, "Continue setup", "Diagnose and repair", "Decide later", "Cancel setup and keep files")
	if e != nil {
		return e
	}
	switch i {
	case 0:
		return w.connectWithResume(last.Group, last.Host)
	case 1:
		return w.doctorMenu()
	case 3:
		return os.Remove(path)
	}
	return nil
}
