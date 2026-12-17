package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	transportSSH       = "ssh"
	transportTailscale = "tailscale"
)

// SSH targets are private, local instructions. Never use a peer's advertised
// address or device name as an argument to the local SSH client.
type sshRoute struct {
	Target string
	Key    string
}

func (a *app) ssh() bool { return a.cfg.Transport == transportSSH }

func (a *app) sshTarget(g *group, key string) string {
	if d := a.book.Devices[key]; d.SSH != "" {
		return d.SSH
	}
	if target := a.cfg.SSHPeers[g.Policy.Members[key].Name]; target != "" {
		return target
	}
	if g.SSH != nil && g.SSH.Key == key {
		return g.SSH.Target
	}
	return ""
}

// Use an OpenSSH Host alias for IPv6 literals, nonstandard SSH ports or
// usernames with special characters. The optional port is Ferry's listener.
var sshDestination = regexp.MustCompile(`^([a-zA-Z0-9_][a-zA-Z0-9_.-]*@)?[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)

func parseSSHTarget(target string, port int) (string, string, error) {
	dest, suffix, explicit := strings.Cut(target, ":")
	if explicit {
		n, err := strconv.ParseUint(suffix, 10, 16)
		if err != nil || n == 0 {
			return "", "", errors.New("invalid remote Ferry port")
		}
		port = int(n)
	}
	if !sshDestination.MatchString(dest) {
		return "", "", errors.New("expected [user@]ssh-alias[:FERRY_PORT]")
	}
	return dest, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), nil
}

func (c *config) validateTransport() error {
	switch c.Transport {
	case "", transportTailscale:
		c.Transport = transportTailscale
	case transportSSH:
		if c.SSHConfig != "" && !filepath.IsAbs(c.SSHConfig) {
			return errors.New("ssh_config requires an absolute path")
		}
		for name, target := range c.SSHPeers {
			if name == "" {
				return errors.New("ssh_peers requires a Ferry device name")
			}
			if _, _, err := parseSSHTarget(target, c.Port); err != nil {
				return fmt.Errorf("ssh_peers entry %q: %w", name, err)
			}
		}
	default:
		return errors.New("transport must be tailscale or ssh")
	}
	return nil
}

// net.Pipe gives TLS deadlines and cancellation on all platforms, including
// systems where anonymous child process pipes cannot have deadlines.
type sshConn struct {
	net.Conn
	stop context.CancelFunc
	done chan struct{}
}

func (c *sshConn) Close() error {
	err := c.Conn.Close()
	c.stop()
	<-c.done
	return err
}

func (a *app) dialSSH(ctx context.Context, target string) (net.Conn, error) {
	dest, forward, err := parseSSHTarget(target, a.cfg.Port)
	if err != nil {
		return nil, err
	}
	args := []string{
		"-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
		"-o", "UpdateHostKeys=no", "-o", "ForwardAgent=no",
		"-o", "ControlPath=none", "-o", "ClearAllForwardings=yes",
		"-o", "ConnectTimeout=8", "-o", "PermitLocalCommand=no",
	}
	if loopback() {
		// Isolate test logins from the user's SSH configuration.
		if a.cfg.SSHConfig == "" {
			return nil, errors.New("loopback SSH tests require an isolated ssh_config")
		}
		args = append(args, "-o", "HostName=127.0.0.1", "-o", "ProxyCommand=none")
	}
	if a.cfg.SSHConfig != "" {
		args = append(args, "-F", a.cfg.SSHConfig)
	}
	id := identityFile(a.home, target)
	if _, err := os.Lstat(id); err == nil && !loopback() && a.home != "" {
		args = append(args, "-i", id, "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "--", dest, "ferry pipe")
	} else {
		args = append(args, "-W", forward, "--", dest)
	}
	child, stop := context.WithCancel(ctx)
	cmd := exec.CommandContext(child, "ssh", args...)
	if loopback() {
		// Show OpenSSH diagnostics for the isolated test server only.
		cmd.Stderr = os.Stderr
	}
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		stop()
		return nil, err
	}
	client, bridge := net.Pipe()
	cmd.Stdout = bridge
	if err := cmd.Start(); err != nil {
		stop()
		stdin.Close()
		client.Close()
		bridge.Close()
		return nil, fmt.Errorf("start OpenSSH: %w", err)
	}
	conn := &sshConn{client, stop, make(chan struct{})}
	// Copy stdin separately so Wait can observe an early SSH exit even if
	// the TLS client is waiting for its first byte from the server.
	var wg sync.WaitGroup
	wg.Go(func() {
		io.Copy(stdin, bridge)
		stdin.Close()
	})
	go func() {
		cmd.Wait()
		bridge.Close()
		stop()
		wg.Wait()
		close(conn.done)
	}()
	return conn, nil
}
