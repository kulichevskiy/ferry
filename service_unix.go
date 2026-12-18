//go:build !windows

package main

import (
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func serviceDefinition(home, act string) (string, string, *exec.Cmd, error) {
	user, e := os.UserHomeDir()
	if e != nil {
		return "", "", nil, e
	}
	bin, e := os.Executable()
	if e != nil {
		return "", "", nil, e
	}
	home, e = filepath.Abs(home)
	if e != nil {
		return "", "", nil, e
	}
	if _, e = os.Stat(filepath.Join(home, "config.yaml")); e != nil {
		return "", "", nil, e
	}
	return renderService(user, home, bin, act)
}

// The uninstaller also checks older definitions against the exact template.
func renderService(user, home, bin, act string) (string, string, *exec.Cmd, error) {
	if strings.ContainsAny(bin+home, "\n\r") {
		return "", "", nil, errors.New("invalid service path")
	}
	var file, body string
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		const label = "org.ferry.sync"
		file = filepath.Join(user, "Library/LaunchAgents", label+".plist")
		domain := "gui/" + strconv.Itoa(os.Getuid())
		body = fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>run</string></array>
<key>EnvironmentVariables</key><dict><key>FERRY_HOME</key><string>%s</string></dict>
<key>KeepAlive</key><true/><key>RunAtLoad</key><true/>
</dict></plist>
`, label, html.EscapeString(bin), html.EscapeString(home))
		if act == "start" {
			cmd = exec.Command("launchctl", "bootstrap", domain, file)
		}
		if act == "stop" || act == "uninstall" {
			cmd = exec.Command("launchctl", "bootout", domain+"/"+label)
		}
	case "linux":
		file = filepath.Join(user, ".config/systemd/user/ferry.service")
		body = fmt.Sprintf("[Unit]\nDescription=Ferry folder sync\nAfter=network-online.target\n[Service]\nEnvironment=%s\nExecStart=%s run\nRestart=on-failure\nRestartSec=10\nUMask=0077\n[Install]\nWantedBy=default.target\n",
			strconv.Quote(strings.ReplaceAll("FERRY_HOME="+home, "%", "%%")), strconv.Quote(strings.NewReplacer("%", "%%", "$", "$$").Replace(bin)))
		switch act {
		case "start", "stop":
			cmd = exec.Command("systemctl", "--user", act, "ferry.service")
		case "install":
			cmd = exec.Command("systemctl", "--user", "enable", "ferry.service")
		case "uninstall":
			cmd = exec.Command("systemctl", "--user", "disable", "--now", "ferry.service")
		}
	default:
		return "", "", nil, errors.New("unsupported OS")
	}
	return file, body, cmd, nil
}

// Only offer to start an existing definition when both its state directory
// and executable still match this installation. Preserve custom units.
func existingService(home string) (bool, error) {
	file, expected, _, err := serviceDefinition(home, "start")
	if err != nil {
		return false, err
	}
	st, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	mismatch := errors.New("a different Ferry service is installed. Check its executable and FERRY_HOME with ferry help service")
	if !st.Mode().IsRegular() || st.Size() != int64(len(expected)) {
		return false, mismatch
	}
	actual, err := os.ReadFile(file)
	if err != nil {
		return false, err
	}
	if string(actual) != expected {
		return false, mismatch
	}
	return true, nil
}

func service(home string, argv []string) error {
	if len(argv) != 1 {
		return errors.New("service install | start | stop | uninstall")
	}
	act := argv[0]
	file, body, cmd, e := serviceDefinition(home, act)
	if e != nil {
		return e
	}
	if act == "install" {
		if e = os.MkdirAll(filepath.Dir(file), 0700); e != nil {
			return e
		}
		if e = exclusive(file, []byte(body)); e != nil {
			return e
		}
	} else if cmd == nil {
		return errors.New("unknown service operation")
	}
	return runServiceCommand(file, act, cmd)
}

func runServiceCommand(file, act string, cmd *exec.Cmd) error {
	if cmd != nil {
		if b, e := cmd.CombinedOutput(); e != nil {
			alreadyStopped := act == "uninstall" && runtime.GOOS == "darwin" &&
				(strings.Contains(string(b), "Could not find service") || strings.Contains(string(b), "Boot-out failed: 3: No such process"))
			if !alreadyStopped {
				return fmt.Errorf("%w: %s", e, b)
			}
		}
	}
	if act == "uninstall" {
		return os.Remove(file)
	}
	return nil
}

func (w *wizard) offerService() (bool, error) {
	installed, e := existingService(w.home)
	if e != nil {
		w.warn(e.Error())
		return false, nil
	}
	prompt := "Install and start the Ferry user service at login?"
	if installed {
		prompt = "Start the existing Ferry service for this device?"
	}
	yes, e := w.confirm(prompt)
	if e != nil || !yes {
		return false, e
	}
	if installed {
		if match, err := existingService(w.home); err != nil || !match {
			return false, errors.New("service changed during setup. Review it before starting")
		}
	} else if e = service(w.home, []string{"install"}); e != nil {
		return false, fmt.Errorf("service install failed: %w. Check ferry help service before retrying", e)
	}
	if e = service(w.home, []string{"start"}); e != nil {
		return false, fmt.Errorf("service installed but startup failed: %w. See ferry help service", e)
	}
	return true, nil
}

func ensureService(home string) error {
	if loopback() {
		return errors.New("service changes disabled in loopback")
	}
	w := wizard{home: home}
	if w.running() {
		return nil
	}
	installed, e := existingService(home)
	if e != nil {
		return e
	}
	if !installed {
		if e = service(home, []string{"install"}); e != nil {
			return e
		}
	}
	if e = service(home, []string{"start"}); e != nil {
		return e
	}
	for range 60 {
		if w.running() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("check ferry doctor. Service not ready")
}
