package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
)

type command struct {
	Args    []string
	Options options
}
type reply struct {
	Data []byte
	Code int
}

func controlPath(home string) string { return filepath.Join(home, "control.sock") }
func forward(home string, args []string, opt options) ([]byte, int) {
	// A newly installed CLI may be talking to a stale or unresponsive daemon.
	// Bound the read-only setup probe without timing out a sync or attach.
	var request setupRequest
	prepare := len(args) == 1 && args[0] == "bridge-rpc" &&
		json.Unmarshal([]byte(opt["--input-json"]), &request) == nil && request.Action == "prepare"
	fail := func(err error) ([]byte, int) {
		if prepare {
			err = fmt.Errorf("remote Ferry service is not responding. On that device check the service and profile, then run ferry service stop and ferry service start. Choose Continue setup on the owner. %w", err)
		}
		return response(nil, 1, err)
	}
	conn, e := net.DialTimeout("unix", controlPath(home), time.Second)
	if e != nil {
		return fail(e)
	}
	defer conn.Close()
	if prepare {
		conn.SetDeadline(time.Now().Add(15 * time.Second))
	}
	if e = json.NewEncoder(conn).Encode(command{args, opt}); e != nil {
		return fail(e)
	}
	var r reply
	if e = json.NewDecoder(conn).Decode(&r); e != nil {
		return fail(e)
	}
	return r.Data, r.Code
}
func (a *app) control(conn net.Conn) {
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var c command
	if json.NewDecoder(conn).Decode(&c) != nil || len(c.Args) == 0 {
		return
	}
	b, code := a.command(c.Args, c.Options)
	json.NewEncoder(conn).Encode(reply{b, code})
}
func (a *app) run() ([]byte, int) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return response(result{"status": "stopped"}, 0, a.serve(ctx, nil, true))
}
func (a *app) serve(ctx context.Context, ln net.Listener, auto bool) error {
	if ln != nil {
		defer ln.Close()
	}
	p := controlPath(a.home)
	if s, e := os.Lstat(p); e == nil && s.Mode()&os.ModeSocket != 0 {
		if e = os.Remove(p); e != nil {
			return e
		}
	}
	ipc, e := net.Listen("unix", p)
	if e != nil {
		return e
	}
	defer ipc.Close()
	if runtime.GOOS != "windows" {
		if e := os.Chmod(p, 0600); e != nil {
			return e
		}
	}
	var wg sync.WaitGroup
	start := func(listener net.Listener, fn func(net.Conn)) {
		wg.Go(func() {
			for {
				conn, e := listener.Accept()
				if e != nil {
					return
				}
				wg.Go(func() { fn(conn) })
			}
		})
	}
	start(ipc, a.control)
	wg.Go(func() { a.links(ctx) })
	// Keep the control socket and file watcher available while Tailscale is offline.
	wg.Go(func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		var bound net.Listener
		defer func() {
			if bound != nil {
				bound.Close()
			}
		}()
		for {
			if bound == nil {
				if ln != nil {
					bound = ln
				} else {
					short, cancel := context.WithTimeout(ctx, 3*time.Second)
					a.mu.Lock()
					var listenErr error
					bound, listenErr = a.listen(short)
					a.listenError = ""
					if listenErr != nil {
						a.listenError = listenErr.Error()
					}
					a.mu.Unlock()
					cancel()
				}
				if bound != nil {
					start(bound, func(conn net.Conn) { a.accept(ctx, conn) })
					if ln == nil {
						a.notify()
					}
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			if bound != nil && ln == nil && !a.ssh() && !loopback() {
				short, cancel := context.WithTimeout(ctx, 2*time.Second)
				n, err := a.inspect(short)
				cancel()
				host, _, _ := net.SplitHostPort(bound.Addr().String())
				if err != nil || n.IP != host {
					bound.Close()
					bound = nil
					a.mu.Lock()
					a.address = ""
					a.mu.Unlock()
				}
			}
		}
	})
	if auto {
		wg.Go(func() { a.notifications(ctx) })
		wg.Go(func() { a.watch(ctx) })
	}
	<-ctx.Done()
	ipc.Close()
	wg.Wait()
	return nil
}
func (a *app) watch(ctx context.Context) {
	w, e := fsnotify.NewWatcher()
	if e != nil {
		a.mu.Lock()
		a.watchError = e.Error()
		a.mu.Unlock()
		w = &fsnotify.Watcher{}
	} else {
		defer w.Close()
	}
	seen := map[string]bool{}
	addDirs := func() {
		for _, g := range a.groups {
			filepath.WalkDir(g.Path, func(p string, d os.DirEntry, e error) error {
				if e == nil && d.IsDir() && !seen[p] {
					if w.Events == nil {
						return filepath.SkipDir
					}
					if err := w.Add(p); err == nil {
						seen[p] = true
					} else {
						a.watchError = err.Error()
					}
				}
				return nil
			})
		}
	}
	// A single SSH route carries updates in both directions. Poll for edits
	// made by a peer that cannot open its own return connection.
	var poll <-chan time.Time
	{
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		poll = t.C
	}
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	retry := time.NewTicker(5 * time.Second)
	lastNetwork := ""
	defer retry.Stop()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			a.mu.Lock()
			delete(a.cache, ev.Name)
			a.mu.Unlock()
			if ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename) {
				delete(seen, ev.Name)
			}
			timer.Reset(500 * time.Millisecond)
			continue
		case <-w.Errors:
			a.mu.Lock()
			a.cache = nil
			a.mu.Unlock()
			timer.Reset(time.Millisecond)
			continue
		case <-a.wake:
			timer.Reset(100 * time.Millisecond)
			continue
		case <-retry.C:
			short, stop := context.WithTimeout(ctx, 2*time.Second)
			netState, _ := a.inspect(short)
			stop()
			slices.Sort(netState.Online)
			next := hash(encode(netState))
			needed := lastNetwork != "" && next != lastNetwork
			lastNetwork = next
			a.mu.Lock()
			for _, g := range a.groups {
				if len(g.Offers) > 0 || len(g.Mail) > 0 || len(g.Offline) > 0 || g.LastError != "" || g.Pending != nil || g.Initial {
					needed = true
				}
				for key := range g.Policy.Members {
					if key != a.key && g.Last[key] == 0 && (!a.ssh() || a.sshTarget(g, key) != "") {
						needed = true
					}
				}
			}
			a.mu.Unlock()
			if !needed {
				continue
			}
		case <-tick.C:
			a.mu.Lock()
			a.cache = nil
			if err := a.collect(); err != nil {
				for _, g := range a.groups {
					g.LastError = err.Error()
				}
			}
			a.mu.Unlock()
		case <-poll:
		case <-timer.C:
		}
		a.mu.Lock()
		addDirs()
		for _, name := range slices.Sorted(maps.Keys(a.groups)) {
			g := a.groups[name]
			if !g.Paused {
				_, _, e := a.syncGroup(name, options{"--timeout": "5m"})
				if e != nil && !errors.Is(e, denied) && !slices.Contains(g.Warnings, e.Error()) {
					g.Warnings = append(g.Warnings, e.Error())
				}
			}
		}
		a.mu.Unlock()
	}
}
