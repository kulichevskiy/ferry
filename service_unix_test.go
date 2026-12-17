//go:build darwin || linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWizardReusesService(t *testing.T) {
	// Both the home directory and service manager are disposable.
	t.Setenv("FERRY_NETWORK", "loopback")
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("PATH", root)
	t.Setenv("CALLS", filepath.Join(root, "calls"))
	for _, tool := range []string{"systemctl", "launchctl"} {
		if err := os.WriteFile(filepath.Join(root, tool), []byte("#!/bin/sh\necho \"$*\" >> \"$CALLS\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	d := newDevice(t, "worker")
	file, body, _, err := serviceDefinition(d.home, "start")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err = exclusive(file, []byte(body)); err != nil {
		t.Fatal(err)
	}
	w, buf := scripted(t, d.home, []string{"yes"})
	if started, e := w.offerService(); !started || e != nil || !strings.Contains(buf.String(), "Start the existing") {
		t.Fatal(e, buf)
	}
	calls, err := os.ReadFile(os.Getenv("CALLS"))
	if err != nil || strings.Count(string(calls), "\n") != 1 || !(strings.Contains(string(calls), "bootstrap") || strings.Contains(string(calls), " start ")) {
		t.Fatal(string(calls), err)
	}
	other := newDevice(t, "another")
	w, buf = scripted(t, other.home, []string{"yes"})
	if started, e := w.offerService(); started || e != nil || !strings.Contains(buf.String(), "different Ferry service") {
		t.Fatal(e, buf)
	}
	after, err := os.ReadFile(file)
	if err != nil || string(after) != body {
		t.Fatal("existing service definition changed", err)
	}
	if got, e := os.ReadFile(os.Getenv("CALLS")); e != nil || string(got) != string(calls) {
		t.Fatal("invoked service for another device", e)
	}
}
