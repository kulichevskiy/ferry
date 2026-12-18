package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/term"
	"gopkg.in/yaml.v3"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// A password, when required, is read only by OpenSSH on its own terminal.
// The temporary master is local to this setup and never used by the sync loop.
func (w *wizard) login(host string) (func(), error) {
	noop := func() {}
	if loopback() {
		return noop, nil
	}
	var c config
	b, err := os.ReadFile(filepath.Join(w.home, "config.yaml"))
	if err != nil {
		return noop, err
	}
	if err = yaml.Unmarshal(b, &c); err != nil {
		return noop, err
	}
	dest, _, err := parseSSHTarget(host, c.Port)
	if err != nil {
		return noop, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	_, err = sshRun(ctx, c, host, "true", nil, false)
	cancel()
	if err == nil {
		return noop, nil
	}
	ok, err := w.confirm("Open an interactive SSH login? Verify the server fingerprint before accepting")
	if err != nil {
		return noop, err
	}
	if !ok {
		return noop, errors.New("SSH login required")
	}
	path := sessionPath(w.home, host)
	if _, err = os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return noop, errors.New("another SSH setup is active")
	}
	flags := []string{"-S", path, "-o", "ForwardAgent=no", "-o", "ClearAllForwardings=yes", "-o", "PermitLocalCommand=no", "-o", "ControlPersist=120", "-o", "StrictHostKeyChecking=ask", "-o", "UpdateHostKeys=no"}
	if c.SSHConfig != "" {
		flags = append(flags, "-F", c.SSHConfig)
	}
	cmd := exec.Command("ssh", append(flags, "-MNf", "--", dest)...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		return noop, err
	}
	w.session = true
	return func() { w.session = false; _ = exec.Command("ssh", append(flags, "-O", "exit", "--", dest)...).Run() }, nil
}
func sessionPath(home, host string) string {
	return filepath.Join(home, "login-"+hash([]byte(host))[:12])
}

//go:embed scripts/install.sh
var installScript []byte

const remotePath = `export PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:$HOME/.local/bin"; `
const inspectHost = remotePath + `if command -v ferry >/dev/null; then
if launchctl print "gui/$(id -u)/org.ferry.sync" >/dev/null 2>&1 || systemctl --user is-active --quiet ferry.service >/dev/null 2>&1; then
  echo service-active
fi
case "$(command -v ferry)" in
  /opt/homebrew/bin/ferry|/usr/local/bin/ferry) if command -v brew >/dev/null && brew list --versions kulichevskiy/tap/ferry >/dev/null 2>&1; then echo brew; else echo custom; fi ;;
  /usr/bin/ferry) if command -v dpkg-query >/dev/null && dpkg-query -W ferry >/dev/null 2>&1; then echo apt; else echo custom; fi ;;
  "$HOME/.local/bin/ferry") echo binary ;;
  *) echo custom ;;
esac
ferry version --json
elif command -v brew >/dev/null; then echo brew; elif command -v apt-get >/dev/null; then echo apt; else echo binary; fi`
const installAPT = `set -eu
sourcefile=/etc/apt/sources.list.d/ferry.sources
src=$(mktemp)
trap 'rm -f "$src"' EXIT
curl -qfsS --proto '=https' https://kulichevskiy.github.io/ferry/ferry.sources > "$src"
echo "15593c33b85745288e77409852fe5834d951800f02971673dc460c1e69ecbebf  $src" | sha256sum -c -
if test -e "$sourcefile"; then cmp "$src" "$sourcefile"; else sudo install -m 0644 "$src" "$sourcefile"; fi
sudo apt-get update
sudo apt-get install -y ferry`
const installBrew = remotePath + `brew update && if brew list --versions kulichevskiy/tap/ferry >/dev/null; then brew upgrade kulichevskiy/tap/ferry; else brew install kulichevskiy/tap/ferry; fi`

func sshRun(ctx context.Context, c config, host, script string, input []byte, interactive bool) ([]byte, error) {
	dest, _, err := parseSSHTarget(host, c.Port)
	if err != nil {
		return nil, err
	}
	control := "none"
	if c.session != "" {
		control = c.session
	}
	flags := []string{"-o", "ConnectTimeout=10", "-o", "ForwardAgent=no", "-o", "PermitLocalCommand=no", "-o", "ControlPath=" + control, "-o", "ClearAllForwardings=yes", "-o", "UpdateHostKeys=no", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes"}
	tty := interactive && input == nil && script != inspectHost
	if tty {
		flags = append(flags, "-t")
	} else {
		flags = append(flags, "-T")
	}
	if loopback() {
		if c.SSHConfig == "" {
			return nil, errors.New("test SSH requires an isolated config")
		}
		flags = append(flags, "-o", "HostName=127.0.0.1", "-o", "ProxyCommand=none")
	}
	if c.SSHConfig != "" {
		flags = append(flags, "-F", c.SSHConfig)
	}
	flags = append(flags, "--", dest, script)
	cmd := exec.CommandContext(ctx, "ssh", flags...)
	cmd.WaitDelay = time.Second
	cmd.Stdin = bytes.NewReader(input)
	if interactive || loopback() {
		cmd.Stderr = os.Stderr
	}
	if tty {
		cmd.Stdout = os.Stdout
		cmd.Stdin = os.Stdin
		return nil, cmd.Run()
	}
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	data, e := io.ReadAll(io.LimitReader(pipe, 8<<20))
	pipe.Close()
	return data, errors.Join(e, cmd.Wait())
}

func identityFile(home, host string) string {
	return filepath.Join(home, "ssh-"+hash([]byte(host))[:32])
}

const authorizeForwardKey = `set -eu
umask 077
mkdir -p "$HOME/.ssh"
cd "$HOME/.ssh"
test ! -L authorized_keys
IFS= read -r entry
grep -qxF "$entry" authorized_keys 2>/dev/null || printf '\n%s\n' "$entry" >> authorized_keys`

func setupForwardKey(ctx context.Context, home string, c config, host string, interactive, remove bool) error {
	active := identityFile(home, host)
	path := active
	if _, err := os.Lstat(active); errors.Is(err, os.ErrNotExist) && !remove {
		dir, e := os.MkdirTemp(home, ".forward-key-")
		if e != nil {
			return e
		}
		defer os.RemoveAll(dir)
		path = filepath.Join(dir, "identity")
		if e := exec.CommandContext(ctx, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "ferry-sync", "-f", path).Run(); e != nil {
			return e
		}
	}
	pub, e := exec.CommandContext(ctx, "ssh-keygen", "-y", "-P", "", "-f", path).Output()
	if e != nil {
		return e
	}
	fields := strings.Fields(string(pub))
	if len(fields) < 2 || fields[0] != "ssh-ed25519" {
		return errors.New("invalid forwarding key")
	}
	line := `restrict,command="PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:$HOME/.local/bin; exec ferry pipe" ssh-ed25519 ` + fields[1] + " ferry-sync"
	script := authorizeForwardKey
	if remove {
		script = `set -eu
cd "$HOME/.ssh"
test ! -L authorized_keys
IFS= read -r entry
grep -qxF "$entry" authorized_keys
tmp=$(mktemp ./authorized_keys.XXXXXXXX)
awk -v line="$entry" '$0 != line' authorized_keys > "$tmp"
mv "$tmp" authorized_keys`
	}
	_, e = sshRun(ctx, c, host, script, []byte(line+"\n"), interactive)
	if e != nil {
		return e
	}
	if path != active {
		// dialSSH selects the private key by its presence. Activate it last,
		// without replacing a key installed by another setup session.
		if e = os.Link(path+".pub", active+".pub"); e != nil {
			return e
		}
		if e = os.Link(path, active); e != nil {
			return errors.Join(e, os.Remove(active+".pub"))
		}
	}
	if remove {
		e = os.Remove(path)
		if e == nil {
			e = os.Remove(path + ".pub")
		}
	}
	return e
}
func pipeMain() int {
	home, err := stateHome(os.Getenv("FERRY_HOME"))
	if err != nil {
		return 1
	}
	b, err := os.ReadFile(filepath.Join(home, "config.yaml"))
	var c config
	if err != nil || yaml.Unmarshal(b, &c) != nil || c.Port <= 0 || loopback() {
		return 1
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", c.Port), 5*time.Second)
	if err != nil {
		return 1
	}
	defer conn.Close()
	go func() { io.Copy(conn, os.Stdin); conn.(*net.TCPConn).CloseWrite() }()
	_, err = io.Copy(os.Stdout, conn)
	if err != nil {
		return 1
	}
	return 0
}

func provisionCLI(home string, args []string, o options) ([]byte, int) {
	if len(args) != 1 || o["--yes"] != "" {
		return response(nil, 2, errors.New("provision HOST --method inspect|prepare|service|linger|brew|apt|binary|key|remove-key --dry-run or --apply-plan ID"))
	}
	host := args[0]
	c := config{Port: 7417}
	if b, err := os.ReadFile(filepath.Join(home, "config.yaml")); err == nil {
		if err = yaml.Unmarshal(b, &c); err != nil {
			return response(nil, 1, err)
		}
	}
	if o["--session"] != "" {
		c.session = sessionPath(home, host)
	}
	interactive := o["--local"] != "" && o["--json"] == "" && term.IsTerminal(int(os.Stdin.Fd()))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	raw, e := sshRun(ctx, c, host, inspectHost, nil, interactive)
	if e != nil {
		return response(nil, 3, fmt.Errorf("SSH login failed. Verify the host key and account: %w", e))
	}
	var current struct{ Version, Protocol string }
	method := o["--method"]
	recommended := strings.TrimSpace(string(raw))
	recommended, active := strings.CutPrefix(recommended, "service-active\n")
	manager, details, installed := strings.Cut(recommended, "\n")
	if installed {
		if manager != "apt" && manager != "brew" && manager != "binary" && manager != "custom" || json.Unmarshal([]byte(details), &current) != nil || current.Version == "" {
			return response(nil, 1, errors.New("unexpected installed version response"))
		}
		recommended = manager
		if current.Version == version {
			recommended = "prepare"
		}
	} else if recommended != "brew" && recommended != "apt" && recommended != "binary" {
		return response(nil, 1, errors.New("unexpected SSH response"))
	}
	out := result{"host": host, "method": method, "recommended": recommended, "installed": current.Version, "expected": version, "service_active": active}
	if method == "" || method == "inspect" {
		return response(out, 0, nil)
	}
	if installed && (method == "apt" || method == "brew" || method == "binary") {
		if active {
			return response(out, 5, errors.New(stopBeforeUpgrade))
		}
		if method != manager {
			return response(out, 5, errors.New("update the existing Ferry installation using its original method"))
		}
	}
	script := ""
	var data []byte
	switch method {
	case "brew":
		script = installBrew
	case "apt":
		script = installAPT
	case "binary":
		script = "sh -s"
		data = installScript
	case "prepare":
		script = remotePath + "exec ferry bridge"
		data = encode(setupRequest{Action: "prepare", Device: o["--name"]})
	case "service":
		script = remotePath + "exec ferry start-user-service --json"
		data = []byte{}
	case "linger":
		script = `loginctl enable-linger "$(id -un)" && test "$(loginctl show-user "$(id -un)" -p Linger --value)" = yes`
	case "key", "remove-key":
		if _, e = os.Stat(filepath.Join(home, "device.key")); e != nil {
			return response(nil, 1, errors.New("initialize the owner first"))
		}
	default:
		return response(nil, 2, errors.New("unknown provisioning method"))
	}
	if method == "binary" && current.Version != "" {
		script += " -- --replace"
	}
	if method == "prepare" && current.Version != version {
		return response(out, 5, errors.New("install the matching Ferry release before setup"))
	}
	plan := hash(encode([]any{host, method, c.SSHConfig, raw, script, data, version}))
	out["plan"] = plan
	if o["--dry-run"] != "" {
		return response(out, 0, nil)
	}
	if o["--apply-plan"] != plan {
		return response(out, 5, errors.New("review provisioning plan first"))
	}
	if method == "key" || method == "remove-key" {
		e = setupForwardKey(ctx, home, c, host, interactive, method == "remove-key")
	} else {
		var b []byte
		b, e = sshRun(ctx, c, host, script, data, interactive)
		if method == "prepare" || method == "service" {
			var remote result
			if json.Unmarshal(b, &remote) != nil {
				return response(out, 1, errors.New("invalid remote response"))
			}
			if msg, ok := remote["error"].(string); ok {
				return response(out, 1, errors.New(display(msg)))
			}
			out["remote"] = remote
		}
	}
	if e != nil {
		return response(out, 1, fmt.Errorf("remote %s failed: %w", method, e))
	}
	out["completed"] = true
	return response(out, 0, nil)
}
