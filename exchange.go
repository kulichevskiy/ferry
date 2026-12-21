package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"os"
	"slices"
	"time"
)

func (a *app) manifest(name string) frame {
	g := a.groups[name]
	f := frame{Kind: "manifest", Policy: freeze(g.Policy), Revisions: map[string]revision{}}
	for id, r := range g.Revisions {
		if a.rule(name, r.Path) == "" {
			f.Revisions[id] = r
		}
	}
	if g.Pending != nil && g.Pending.Blocked {
		f.Pending = g.Pending
	}
	return f
}
func liveHashes(revs map[string]revision) map[string]bool {
	out := map[string]bool{}
	for _, ids := range tips(revs) {
		for _, id := range ids {
			if h := revs[id].Hash; h != "" {
				out[h] = true
			}
		}
	}
	return out
}
func validHash(h string) bool { _, e := hex.DecodeString(h); return len(h) == 64 && e == nil }
func (a *app) validate(name string, f frame) ([]string, error) {
	g := a.groups[name]
	if f.Kind != "manifest" {
		return nil, errors.New("bad manifest")
	}
	for id, r := range f.Revisions {
		if known, ok := g.Revisions[id]; ok {
			f.Revisions[id] = known
			continue
		}
		if id != r.ID || r.Group != g.Policy.ID || !validHash(r.File) || !portable(r.Path) || r.Hash != "" && !validHash(r.Hash) || !r.valid() {
			return nil, denied
		}
		if !g.writable(r.Author) && !g.Policy.Accepted[id] {
			if g.Quarantine == nil {
				g.Quarantine = map[string]revision{}
			}
			g.Quarantine[id] = r
			delete(f.Revisions, id)
			continue
		}
		if a.rule(name, r.Path) != "" {
			delete(f.Revisions, id)
		}
	}
	for _, r := range f.Revisions {
		for _, pid := range r.Parents {
			if !validHash(pid) {
				return nil, denied
			}
			prev, ok := g.Revisions[pid]
			if !ok {
				prev, ok = f.Revisions[pid]
			}
			if ok && prev.File != r.File {
				return nil, denied
			}
		}
	}
	need := []string{}
	for h := range liveHashes(f.Revisions) {
		if !a.has(h) {
			need = append(need, h)
		}
	}
	slices.Sort(need)
	return need, nil
}
func (a *app) sendFiles(l link, need []string, offered frame) error {
	allowed := liveHashes(offered.Revisions)
	for i, h := range need {
		if !allowed[h] {
			return denied
		}
		delete(allowed, h)
		f, e := os.Open(a.object(h))
		if e != nil {
			return e
		}
		st, e := f.Stat()
		if e == nil {
			e = binary.Write(l, binary.BigEndian, st.Size())
		}
		if e == nil {
			_, e = io.CopyN(l, f, st.Size())
		}
		f.Close()
		if e != nil {
			return e
		}
		if a.progress != nil {
			a.progress("Uploading", i+1, len(need))
		}
	}
	return nil
}
func (a *app) receiveFiles(l link, ids []string) error {
	for i, h := range ids {
		var n int64
		if e := binary.Read(l, binary.BigEndian, &n); e != nil {
			return e
		}
		if n < 0 {
			return errors.New("negative length")
		}
		r := io.LimitedReader{R: l, N: n}
		if _, e := a.store(&r, h); e != nil {
			return e
		}
		if r.N != 0 {
			return io.ErrUnexpectedEOF
		}
		if a.progress != nil {
			a.progress("Downloading", i+1, len(ids))
		}
	}
	return nil
}
func (a *app) integrate(name string, peer string, f frame) error {
	g := a.groups[name]
	actual, e := a.scan(name)
	if e != nil {
		return e
	}
	for id, r := range f.Revisions {
		if _, ok := g.Revisions[id]; !ok {
			g.Revisions[id] = r
			g.Seen[id] = time.Now().UnixNano()
			for _, parent := range r.Parents {
				g.Seen[parent] = g.Seen[id]
			}
		}
	}
	a.deliver(name, peer, f)
	if g.Policy.Owner == a.key && f.Pending != nil && g.writable(peer) {
		if g.Proposals == nil {
			g.Proposals = map[string]*deletion{}
		}
		if len(f.Pending.ID) == 32 && g.Policy.Decisions[peer] != f.Pending.ID {
			g.Proposals[peer] = f.Pending
		}
	}
	if g.Pending != nil && g.Policy.Decisions[a.key] == g.Pending.ID {
		g.Pending = nil
	}
	if e = a.apply(name, actual); e != nil {
		return e
	}
	g.Last[peer] = time.Now().Unix()
	g.Initial = false
	return a.save(name)
}

// A command holds mu while it consults or changes local state. Release it for
// network I/O so that two devices can initiate a sync at the same time.
func (a *app) networkWait(fn func() error) error {
	a.mu.Unlock()
	defer a.mu.Lock()
	return fn()
}
func freeze(p policy) *policy {
	p.Members = maps.Clone(p.Members)
	p.Accepted = maps.Clone(p.Accepted)
	p.Decisions = maps.Clone(p.Decisions)
	return &p
}
func (a *app) transfer(name string, l link, ours frame, fn func() error) error {
	if a.active == nil {
		a.active = map[link]string{}
	}
	a.active[l] = name
	defer delete(a.active, l)
	e := a.networkWait(fn)
	if g := a.groups[name]; g.Paused || newer(g.Policy, *ours.Policy) {
		return denied
	}
	return e
}
func (a *app) disconnect(name string) {
	for l, n := range a.active {
		if n == name {
			l.NetConn().Close()
		}
	}
}
func (a *app) incoming(l link, first frame) error {
	if first.Kind == "offer" {
		return a.receiveOffer(l, first)
	}
	if first.Kind == "probe" {
		return a.answerProbe(l, first)
	}
	if first.Kind == "forward-join" {
		return a.queueRequest(l, first)
	}
	if first.Kind == "join" {
		return a.enroll(l, first)
	}
	if (first.Kind != "sync" && first.Kind != "recover") || first.Group == "" {
		return denied
	}
	name := ""
	for n, g := range a.groups {
		if g.Policy.ID == first.Group {
			name = n
			break
		}
	}
	if name == "" {
		return denied
	}
	g := a.groups[name]
	if first.Kind == "recover" {
		if !verify(first.Group, recoveryProof(first.Group, l.key), first.Proof) || g.Paused || g.Initial || g.Policy.Members[a.key].Role == "" {
			return denied
		}
		f := a.manifest(name)
		f.Kind = "snapshot"
		return l.send(f)
	}
	if e := a.adopt(name, first.Policy, l.key); e != nil {
		if first.Policy != nil && first.Policy.ID == g.Policy.ID && first.Policy.valid() && first.Policy.Members[l.key].Role != "" {
			return l.send(frame{Kind: "revoked", Policy: &g.Policy})
		}
		return e
	}
	if !a.ssh() && g.Policy.Owner == a.key && first.Address != "" {
		host, _, _ := net.SplitHostPort(l.RemoteAddr().String())
		h, port, e := net.SplitHostPort(first.Address)
		m := g.Policy.Members[l.key]
		if e == nil && h == host && port != "" && m.Address != first.Address {
			m.Address = first.Address
			g.Policy.Members[l.key] = m
			a.sign(&g.Policy)
		}
	}
	if g.Initial || g.Paused {
		return l.send(frame{Error: "peer not ready"})
	}
	if e := a.refresh(name); e != nil {
		return e
	}
	ours := a.carry(name, l.key, a.manifest(name))
	var theirs frame
	e := a.transfer(name, l, ours, func() error {
		if err := l.send(ours); err != nil {
			return err
		}
		var err error
		theirs, err = l.recv()
		return err
	})
	if e != nil {
		return e
	}
	if theirs.Kind == "preview" {
		return nil
	}
	need, e := a.validate(name, theirs)
	if e != nil {
		return e
	}
	e = a.transfer(name, l, ours, func() error {
		if err := l.send(frame{Kind: "need", Need: need}); err != nil {
			return err
		}
		if err := a.sendFiles(l, theirs.Need, ours); err != nil {
			return err
		}
		return a.receiveFiles(l, need)
	})
	if e != nil {
		return e
	}
	if e = a.integrate(name, l.key, theirs); e != nil {
		return e
	}
	return l.send(frame{Kind: "saved"})
}
func (a *app) plan(name string, files map[string]entry, theirs frame) result {
	g := a.groups[name]
	remote := map[string]string{}
	conflicts, send, receive, backup, skip := 0, 0, 0, 0, 0
	removals := 0
	var uploading uint64
	for _, ids := range tips(theirs.Revisions) {
		for _, id := range ids {
			r := theirs.Revisions[id]
			if r.Hash != "" {
				remote[r.Path] = r.Hash
			}
		}
	}
	for p, f := range files {
		if f.Hash == remote[p] {
			skip++
			continue
		}
		if !g.writable(a.key) {
			backup++
			if remote[p] == "" {
				removals++
			}
			continue
		}
		if remote[p] != "" {
			conflicts++
		}
		send++
		if a.reviewing == name {
			if st, e := os.Stat(a.object(f.Hash)); e == nil {
				uploading += uint64(st.Size())
			}
		}
	}
	for p, h := range remote {
		if files[p].Hash != h {
			receive++
		}
	}
	id := hash(encode([]any{name, files, g.Policy, theirs.Revisions}))[:20]
	out := result{"plan": id, "conflicts": conflicts, "send": send, "receive": receive, "backup": backup, "unchanged": skip}
	if a.reviewing == name {
		out["removals"], out["uploadBytes"] = removals, uploading
	}
	return out
}

type transfer struct {
	sent, received int
	plan           result
}

func (a *app) exchange(ctx context.Context, name, key string, opt options) (transfer, error) {
	var t transfer
	g := a.groups[name]
	route := a.routes(g, key)
	var used string
	var l link
	var theirs frame
	header := frame{Kind: "sync", Address: a.advertisedAddress(), Group: g.Policy.ID, Policy: freeze(g.Policy)}
	e := a.networkWait(func() error {
		var err error
		l, used, err = a.openRoute(ctx, route, key)
		if err != nil {
			return fmt.Errorf("%w: %w", unreachable, err)
		}
		if err = l.send(header); err != nil {
			return err
		}
		theirs, err = l.recv()
		return err
	})
	if l.Conn != nil {
		defer l.Close()
	}
	if e != nil {
		return t, e
	}
	if g.Paused {
		return t, errors.New("paused")
	}
	if e = a.adopt(name, theirs.Policy, key); e != nil {
		return t, e
	}
	need, e := a.validate(name, theirs)
	if e != nil {
		return t, e
	}
	if g.Initial || opt["--dry-run"] != "" {
		files, e := a.snapshot(name)
		if e != nil {
			return t, e
		}
		plan := a.plan(name, files, theirs)
		if opt["--dry-run"] != "" || (len(files) > 0 || opt["--apply-plan"] != "") && opt["--apply-plan"] != plan["plan"] {
			t.plan = plan
			return t, l.send(frame{Kind: "preview"})
		}
	}
	if g.Initial && g.writable(a.key) || !g.Initial && newer(g.Policy, *header.Policy) {
		if e = a.refresh(name); e != nil {
			return t, e
		}
	}
	ours := a.carry(name, l.key, a.manifest(name))
	ours.Need = need
	e = a.transfer(name, l, ours, func() error {
		if err := l.send(ours); err != nil {
			return err
		}
		req, err := l.recv()
		if err != nil {
			return err
		}
		if req.Kind != "need" {
			return errors.New("invalid request")
		}
		if err = a.receiveFiles(l, need); err != nil {
			return err
		}
		if err = a.sendFiles(l, req.Need, ours); err != nil {
			return err
		}
		ack, err := l.recv()
		if err != nil {
			return err
		}
		if ack.Kind != "saved" {
			return errors.New("missing acknowledgment")
		}
		t.sent = len(req.Need)
		t.received = len(need)
		return nil
	})
	if e != nil {
		return t, e
	}
	if g.Actual == nil {
		g.Actual = map[string]string{}
	}
	g.Actual[key] = used
	return t, a.integrate(name, key, theirs)
}

var unreachable = errors.New("unavailable")

func (a *app) syncGroup(name string, opt options) (result, int, error) {
	out, code, err := a.synchronize(name, opt)
	g := a.groups[name]
	if opt["--dry-run"] == "" {
		g.LastError = ""
		if err != nil {
			g.LastError = err.Error()
		}
		if offline, ok := out["offline"].(map[string]string); ok {
			g.Offline = offline
		}
		if e := a.save(name); e != nil {
			a.logEvent(name, 1, "state_save_failed")
			return out, 1, e
		}
		a.logEvent(name, code, syncReason(out, code, err))
	}
	return out, code, err
}
func (a *app) synchronize(name string, opt options) (result, int, error) {
	g := a.groups[name]
	timeout := 30 * time.Second
	if g.Initial {
		timeout = 5 * time.Minute
	}
	if v := opt["--timeout"]; v != "" {
		var e error
		timeout, e = time.ParseDuration(v)
		if e != nil || timeout <= 0 {
			return nil, 2, errors.New("invalid timeout")
		}
	}
	if g.Paused {
		return nil, 5, errors.New("paused")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if g.JoinID != "" {
		if e := a.requestAccess(ctx, name); e != nil {
			return nil, 3, e
		}
		if g.JoinID != "" {
			return result{"request": g.JoinID, "status": "awaiting approval"}, 5, nil
		}
	}
	if opt["--dry-run"] == "" && len(g.Offers) > 0 {
		a.sendOffers(ctx, name)
	}
	if !g.Initial && opt["--dry-run"] == "" {
		if e := a.refresh(name); e != nil {
			return nil, 1, e
		}
	}
	required := opt["--require"]
	if required != "" {
		found := false
		for k, m := range g.Policy.Members {
			if k != a.key && m.Name == required {
				found = true
			}
		}
		if !found {
			return nil, 2, errors.New("unknown required peer")
		}
	}
	synced := []string{}
	offline := map[string]string{}
	var inboundOnly []string
	sent, received := 0, 0
	peers := slices.Sorted(maps.Keys(g.Policy.Members))
	if g.Initial && g.Policy.Owner != a.key {
		peers = append([]string{g.Policy.Owner}, slices.DeleteFunc(peers, func(k string) bool { return k == g.Policy.Owner })...)
	}
	failures := map[string]string{}
	for len(peers) > 0 {
		retry := []string{}
		for _, key := range peers {
			m, ok := g.Policy.Members[key]
			if !ok || key == a.key || opt["only"] != "" && opt["only"] != key {
				continue
			}
			if len(a.routes(g, key)) == 0 {
				inboundOnly = append(inboundOnly, m.Name)
				continue
			}
			if g.Initial && g.Policy.Owner != a.key && key != g.firstPeer() {
				offline[m.Name] = "initial sync requires owner"
				retry = append(retry, key)
				continue
			}
			t, e := a.exchange(ctx, name, key, opt)
			if e != nil {
				if errors.Is(e, denied) {
					return nil, 6, e
				}
				var ne net.Error
				if !errors.Is(e, unreachable) && !errors.As(e, &ne) && e.Error() != "peer busy" && e.Error() != "peer not ready" {
					failures[m.Name] = e.Error()
					continue
				}
				offline[m.Name] = e.Error()
				if e.Error() == "peer busy" || !a.ssh() && (m.Name == required || opt["--all"] != "") {
					retry = append(retry, key)
				}
				continue
			}
			if t.plan != nil {
				if opt["--dry-run"] != "" {
					return t.plan, 0, nil
				}
				return t.plan, 5, errors.New("review the plan and pass --apply-plan ID")
			}
			delete(offline, m.Name)
			synced = append(synced, m.Name)
			sent += t.sent
			received += t.received
		}
		if len(retry) == 0 || ctx.Err() != nil || g.Initial && opt["--all"] == "" && required == "" {
			break
		}
		a.networkWait(func() error {
			select {
			case <-ctx.Done():
			case <-time.After(time.Duration(60+rand.IntN(145)) * time.Millisecond):
			}
			return nil
		})
		if ctx.Err() != nil {
			break
		}
		peers = retry
	}
	conflicts := g.conflicts()
	out := result{"folder": name, "synced": synced, "offline": offline, "received": received, "sent": sent, "conflicts": conflicts, "pending": g.Pending, "policy": g.Policy.Serial, "last_contact": g.Last, "quarantined": len(g.Quarantine)}
	if len(inboundOnly) > 0 {
		out["inbound_only"] = inboundOnly
	}
	if len(failures) > 0 {
		out["errors"] = failures
		return out, 1, errors.New("transfer failed")
	}
	if len(synced) == 0 {
		out["status"] = "offline"
		if len(inboundOnly) > 0 && len(offline) == 0 {
			out["status"] = "inbound only"
		}
		return out, 3, nil
	}
	missing := opt["--all"] != "" && len(offline)+len(inboundOnly) > 0
	if missing || required != "" && (offline[required] != "" || slices.Contains(inboundOnly, required)) {
		return out, 4, fmt.Errorf("required peer unavailable")
	}
	if len(conflicts) > 0 || g.Pending != nil || len(g.Quarantine) > 0 {
		out["status"] = "attention"
		return out, 5, nil
	}
	out["status"] = "synced"
	return out, 0, nil
}
