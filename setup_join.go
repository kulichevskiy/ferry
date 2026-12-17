package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dustin/go-humanize"
)

// Verify the exact TLS identity before disclosing the group name. The join
// connection and future retries must authenticate the same owner.
func (w *wizard) verifyPeer(a *app, target, pin string) (string, error) {
	var key, device string
	err := w.wait("Connecting to Ferry…", func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		l, e := a.dial(ctx, target, pin)
		if e != nil {
			return e
		}
		defer l.Close()
		if e = l.send(frame{Kind: "hello"}); e != nil {
			return e
		}
		hello, e := l.recv()
		if e != nil {
			return e
		}
		if hello.Kind != "hello" {
			return errors.New("owner did not answer the Ferry handshake")
		}
		key, device = l.key, hello.Device
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("could not connect to %s: %w. Check the address and the owner's listener", target, err)
	}
	if a.ssh() {
		w.ok("SSH tunnel established")
	} else {
		w.ok("Connected over Tailscale")
	}
	w.ok("Ferry is running on " + device + " · " + protocol)
	w.info("Endpoint key  " + key)
	yes, e := w.confirm("Does the full key match the owner over a trusted channel?")
	if e != nil {
		return "", e
	}
	if !yes {
		return "", errors.New("owner key unconfirmed. Verify it before joining")
	}
	return key, nil
}

func (w *wizard) join(name, path, target string) error { return w.joinThrough(name, path, target, "") }
func (w *wizard) joinThrough(name, path, target, owner string) (err error) {
	a, e := openApp(w.home)
	if e != nil {
		return e
	}
	defer func() { err = w.finishJoin(a, name, err) }()
	key, e := w.verifyPeer(a, target, "")
	if e != nil {
		return e
	}
	a.reviewing = name
	if e = w.wait("Requesting access…", func() error {
		_, _, err := a.joinAt(name, path, target, key, owner)
		return err
	}); e != nil {
		return fmt.Errorf("could not join %s: %w. Check the group name and try ferry init again", name, e)
	}
	if owner != "" && a.groups[name].JoinID != "" {
		w.info("Request ID " + a.groups[name].JoinID)
		w.info("Public key " + a.key)
		wait, e := w.confirm("Request queued. Wait here for approval?")
		if e != nil || !wait {
			w.info("Run ferry again to resume.")
			return e
		}
	}
	return w.firstSync(a, name)
}

func (w *wizard) resume(name string) (err error) {
	a, e := openApp(w.home)
	if errors.Is(e, busy) {
		return errors.New("stop the local Ferry service or ferry run and retry ferry init to review this setup")
	}
	if e != nil {
		return e
	}
	defer func() { err = w.finishJoin(a, name, err) }()
	g := a.groups[name]
	if g == nil || !g.Paused || !g.Initial {
		return errors.New("no unfinished join. Use ferry help resume for a paused group")
	}
	target := g.OwnerAddress
	if a.ssh() && g.SSH != nil {
		target = g.SSH.Target
	}
	if target == "" || g.OwnerKey == "" {
		return errors.New("missing pinned owner. Inspect ferry status before continuing")
	}
	w.info("Local folder · " + g.Path)
	w.info("Owner · " + target)
	if _, e = w.verifyPeer(a, target, g.endpointPin()); e != nil {
		return e
	}
	a.reviewing = name
	if g.JoinID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		e = a.requestAccess(ctx, name)
		cancel()
		if errors.Is(e, denied) {
			retry, err := w.confirm("Access was denied. Has the owner invited you to submit a new request?")
			if err != nil {
				return err
			}
			if !retry {
				return denied
			}
			g.JoinID = random()
			if err = a.save(name); err != nil {
				return err
			}
		} else if e != nil {
			return e
		}
	}
	g.Paused = false // save() still persists a pause until successful integration.
	return w.firstSync(a, name)
}

func (w *wizard) firstSync(a *app, name string) error {
	g := a.groups[name]
	if g.JoinID != "" {
		w.info("Request ID " + g.JoinID)
		w.info("Device     " + a.cfg.Name)
		w.info("Public key " + a.key)
		w.info("On the owner, match the request ID, name and full key before granting access.")
		w.info("Ctrl+C pauses setup. Run ferry init to return.")
		err := w.wait("Waiting for approval…", func() error {
			for g.JoinID != "" {
				time.Sleep(time.Second)
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				e := a.requestAccess(ctx, name)
				cancel()
				if e != nil {
					return e
				}
			}
			return nil
		})
		if errors.Is(err, denied) {
			return errors.New("access denied. Ask the owner before requesting access again")
		}
		if err != nil {
			return fmt.Errorf("approval check failed: %w. Run ferry init to continue", err)
		}
	}
	if g.OwnerKey != g.Policy.Owner {
		return errors.New("owner changed. Stop and verify its identity")
	}
	role := g.Policy.Members[a.key].Role
	if role != read && role != write {
		return denied
	}
	w.ok("Access granted · " + role)
	w.info("Welcome aboard, " + a.cfg.Name + "!")
	// The wizard owns the device lock. Exchange only with the verified owner
	// until the reviewed plan is applied, even when other peers are reachable.
	a.mu.Lock()
	defer a.mu.Unlock()
	var preview transfer
	err := w.wait("Comparing both folders…", func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var e error
		preview, e = a.exchange(ctx, name, g.firstPeer(), options{"--dry-run": "true"})
		return e
	})
	if err != nil {
		return fmt.Errorf("could not preview sync: %w. Run ferry init to retry", err)
	}
	p := preview.plan
	if p == nil || g.Policy.Owner != g.OwnerKey || g.Policy.Members[a.key].Role != role {
		return errors.New("owner or access changed. Review setup again")
	}
	if len(g.Warnings) > 0 {
		w.warn(fmt.Sprintf("Skipped %d unsupported entries.", len(g.Warnings)))
	}
	if len(g.Quarantine) > 0 {
		return errors.New("some revisions are quarantined. Review the group before syncing")
	}
	w.info("First sync preview · " + name)
	w.info(fmt.Sprintf("  ↑ Upload         %s · %s", counted(p["send"].(int), "file"), humanize.Bytes(p["uploadBytes"].(uint64))))
	w.info("  ↓ Download       " + counted(p["receive"].(int), "file"))
	w.info(fmt.Sprintf("    Unchanged     %d", p["unchanged"]))
	w.info(fmt.Sprintf("    Conflicts     %d", p["conflicts"]))
	w.info(fmt.Sprintf("    Local backups %d", p["backup"]))
	w.info(fmt.Sprintf("    Local removals %d", p["removals"]))
	if p["backup"] != 0 {
		w.warn("Read-only access. Different local files will be backed up in Ferry and replaced or removed.")
	}
	if p["conflicts"] != 0 {
		w.warn("Conflicting edits may need manual review.")
	}
	yes, e := w.confirm("Have you checked your backups and want to sync now?")
	if e != nil {
		return e
	}
	if !yes {
		w.info("Setup paused. Run ferry init to review it later.")
		return nil
	}
	start := time.Now()
	var progress atomic.Value
	progress.Store("Syncing…")
	a.progress = func(direction string, done, total int) {
		n := done * 16 / total
		progress.Store(fmt.Sprintf("%s  %s%s  %d/%d", direction, strings.Repeat("█", n), strings.Repeat("░", 16-n), done, total))
	}
	defer func() { a.progress = nil }()
	var sent transfer
	err = w.animateWork(func() string { return progress.Load().(string) }, func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		var e error
		sent, e = a.exchange(ctx, name, g.firstPeer(), options{"--apply-plan": p["plan"].(string)})
		return e
	})
	if err != nil {
		return fmt.Errorf("sync failed: %w. Check ferry status before retrying", err)
	}
	if sent.plan != nil {
		return errors.New("the plan changed. Nothing was transferred. Run ferry init to review it again")
	}
	w.ok(fmt.Sprintf("%s locally · %d sent · %d received · %s", counted(len(g.Disk), "file"), sent.sent, sent.received, time.Since(start).Round(time.Millisecond)))
	if len(g.conflicts()) > 0 || g.Pending != nil || len(g.Quarantine) > 0 || len(g.Warnings) > 0 {
		w.warn("Sync needs attention. Inspect ferry status before enabling automatic sync.")
		return nil
	}
	w.ok("Smooth sailing! First sync with the owner complete.")
	return nil
}

func (w *wizard) finishJoin(a *app, name string, err error) error {
	g := a.groups[name]
	a.close()
	if err != nil || g == nil || g.Initial || len(g.conflicts()) > 0 || g.Pending != nil || len(g.Quarantine) > 0 || len(g.Warnings) > 0 {
		return err
	}
	started, e := w.autostart()
	if e != nil {
		return e
	}
	if started {
		return w.checkListener()
	}
	w.info("Use ferry run for automatic sync, or ferry sync followed by the group name for a manual exchange.")
	return nil
}
