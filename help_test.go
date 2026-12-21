package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpTopics(t *testing.T) {
	d := device{t, filepath.Join(t.TempDir(), "unused"), t.TempDir()}
	index := d.cmd(0, "help")["help"].(string)
	for _, args := range [][]string{nil, {"-h"}, {"--help"}} {
		if got := d.cmd(0, args...)["help"]; got != index {
			t.Errorf("%v returned a different index", args)
		}
	}
	for guide, steps := range map[string][]string{
		"start":   {"ferry init", "ferry add", "ferry join", "ferry requests", "ferry approve", "--dry-run", "--apply-plan", "--require"},
		"devices": {"ferry join", "ferry approve", "ferry revoke"},
		"folders": {"ferry add", "ferry join", "ferry pause", "ferry resume"},
		"ssh":     {"known_hosts", "--transport ssh", "--owner", "--require"},
	} {
		if !strings.Contains(index, "ferry help "+guide) {
			t.Errorf("guide %s missing from index", guide)
		}
		page := d.cmd(0, "help", guide)["help"].(string)
		for _, step := range steps {
			_, rest, found := strings.Cut(page, step)
			if !found {
				t.Errorf("guide %s missing step %q or steps out of order", guide, step)
				break
			}
			page = rest
		}
	}

	for _, command := range []string{
		"connect", "test", "events", "device", "accept", "invite", "invitations", "disconnect", "trust", "route", "preview", "settings", "provision", "discover",
		"init", "identity", "version", "add", "join", "requests", "approve", "revoke",
		"status", "sync", "peers", "doctor", "logs", "repair-root", "run", "pause", "resume",
		"history", "restore", "trash", "deletions", "conflicts", "resolve",
		"service", "service install", "service start", "service stop", "service uninstall", "uninstall",
		"ignore", "ignore explain", "ignore publish", "recovery", "recovery export", "recovery import",
	} {
		words := strings.Fields(command)
		page := d.cmd(0, append([]string{"help"}, words...)...)["help"].(string)
		if !strings.Contains(index, words[0]) || !strings.HasPrefix(page, "ferry "+command) {
			t.Errorf("missing help for %s", command)
		}
		if got := d.cmd(0, append(words, "--help")...)["help"]; got != page {
			t.Errorf("%s --help and help %s disagree", command, command)
		}
	}
	for _, args := range [][]string{
		{"help", "typo"}, {"help", "sync", "typo"}, {"ignore", "typo", "--help"}, {"typo", "--help"},
	} {
		if msg := d.cmd(2, args...)["error"].(string); !strings.Contains(msg, "ferry help") {
			t.Errorf("%v gave no hint: %s", args, msg)
		}
	}
	if _, err := os.Stat(d.home); !os.IsNotExist(err) {
		t.Fatalf("help touched the state directory: %v", err)
	}
}

func TestHelpWithArguments(t *testing.T) {
	d := device{t, filepath.Join(t.TempDir(), "unused"), t.TempDir()}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"init", "--transport", "ssh", "-h"}, "ferry init"},
		{[]string{"sync", "notes", "--require", "writer", "--help"}, "--apply-plan"},
		{[]string{"revoke", "notes", "worker", "--help"}, "ferry revoke"},
		{[]string{"ignore", "explain", "notes", "a.md", "--help"}, "ferry ignore explain"},
		{[]string{"recovery", "import", "notes", d.root, "--help"}, "ferry recovery import"},
		{[]string{"--version", "--help"}, "ferry version"},
	} {
		if got := d.cmd(0, tc.args...)["help"].(string); !strings.Contains(got, tc.want) {
			t.Errorf("%v did not show %q", tc.args, tc.want)
		}
	}
	if _, err := os.Stat(d.home); !os.IsNotExist(err) {
		t.Fatalf("help initialized the device: %v", err)
	}
	if d.cmd(0, "--version")["protocol"] != protocol {
		t.Fatal("lost the --version shortcut")
	}
}
