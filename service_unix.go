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
)

func service(home string, argv []string) error {
	if len(argv) != 1 {
		return errors.New("service install | start | stop | uninstall")
	}
	act := argv[0]
	user, e := os.UserHomeDir()
	if e != nil {
		return e
	}
	bin, e := os.Executable()
	if e != nil {
		return e
	}
	home, e = filepath.Abs(home)
	if e != nil {
		return e
	}
	if _, e = os.Stat(filepath.Join(home, "config.yaml")); e != nil {
		return e
	}
	if strings.ContainsAny(bin+home, "\n\r") {
		return errors.New("invalid service path")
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
		return errors.New("unsupported OS")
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
	if cmd != nil {
		if b, e := cmd.CombinedOutput(); e != nil {
			if !(act == "uninstall" && runtime.GOOS == "darwin" && strings.Contains(string(b), "Could not find service")) {
				return fmt.Errorf("%w: %s", e, b)
			}
		}
	}
	if act == "uninstall" {
		return os.Remove(file)
	}
	return nil
}
