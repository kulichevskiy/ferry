package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func newer(p, q policy) bool { return p.Epoch > q.Epoch || p.Epoch == q.Epoch && p.Serial > q.Serial }
func (a *app) adopt(name string, p *policy, peer string) error {
	g := a.groups[name]
	if p == nil || p.ID != g.Policy.ID || !p.valid() {
		return denied
	}
	if newer(*p, g.Policy) {
		// A signed recovery certificate supersedes even a lost owner's key.
		if p.Epoch == g.Policy.Epoch && p.Owner != g.Policy.Owner {
			return denied
		}
		a.disconnect(name)
		g.Policy = *p
		a.remember(g)
		if e := a.saveBook(); e != nil {
			return e
		}
		if e := a.save(name); e != nil {
			return e
		}
	}
	if _, ok := g.Policy.Members[a.key]; !ok {
		return denied
	}
	if _, ok := g.Policy.Members[peer]; !ok {
		return denied
	}
	return nil
}
func (a *app) enroll(l link, f frame) error {
	g := a.groups[f.Name]
	if g == nil || g.Policy.Owner != a.key || len(f.Request) != 32 || len(f.Device) > 128 {
		return denied
	}
	if _, ok := g.Policy.Members[l.key]; ok {
		return l.send(frame{Kind: "approved", Policy: &g.Policy})
	}
	if g.Rejected[l.key] == f.Request {
		return denied
	}
	host, _, _ := net.SplitHostPort(l.RemoteAddr().String())
	port := fmt.Sprint(a.cfg.Port)
	if _, p, e := net.SplitHostPort(f.Address); e == nil {
		port = p
	}
	if len(g.Requests) >= 128 {
		return denied
	}
	for id, r := range g.Requests {
		if r.Key == l.key {
			delete(g.Requests, id)
		}
	}
	if _, exists := g.Requests[f.Request]; exists {
		return denied
	}
	address := net.JoinHostPort(host, port)
	if a.ssh() || loopback() && f.Address == "" {
		// Test clients without a listener must never dial the real default port.
		// sshd connects from loopback, which is not a return route.
		address = ""
	}
	g.Requests[f.Request] = request{f.Request, l.key, f.Device, address}
	if e := a.save(f.Name); e != nil {
		return e
	}
	return l.send(frame{Kind: "pending"})
}
func (a *app) requestAccess(ctx context.Context, name string) error {
	// Approval and a polling join can contend on the owner's group lock.
	// Retry only a transient refusal with the same request and pinned keys.
	for attempt := 0; ; attempt++ {
		e := a.requestAccessOnce(ctx, name)
		if e == nil || e.Error() != "peer busy" || attempt >= 4 {
			return e
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(1<<attempt) * 100 * time.Millisecond):
		}
	}
}
func (a *app) requestAccessOnce(ctx context.Context, name string) error {
	g := a.groups[name]
	addr := g.OwnerAddress
	if a.ssh() && g.SSH != nil {
		addr = g.SSH.Target
	} else if a.ssh() || g.SSH != nil {
		return errors.New("finish the pending join using its original transport")
	}
	l, e := a.dial(ctx, addr, g.endpointPin())
	if e != nil {
		return e
	}
	defer l.Close()
	msg := frame{Kind: "join", Name: name, Device: a.cfg.Name, Address: a.advertisedAddress(), Request: g.JoinID}
	if g.Via != "" {
		msg.Kind = "forward-join"
		msg.Group = g.OwnerKey
		msg.Proof = ed25519.Sign(a.secret, admission(g.OwnerKey, l.key, name, request{g.JoinID, a.key, a.cfg.Name, ""}))
	}
	if e = l.send(msg); e != nil {
		return e
	}
	f, e := l.recv()
	if e != nil {
		return e
	}
	if g.Via == "" {
		g.OwnerKey = l.key
	}
	if g.SSH != nil {
		g.SSH.Key = l.key
	}
	if f.Kind == "approved" {
		if f.Policy == nil || !f.Policy.valid() || f.Policy.Owner != g.OwnerKey || f.Policy.Members[l.key].Role == "" || f.Policy.Members[a.key].Role == "" {
			return denied
		}
		g.Policy = *f.Policy
		a.remember(g)
		if e := a.saveBook(); e != nil {
			return e
		}
		g.JoinID = ""
	} else if f.Kind != "pending" {
		return denied
	}
	return a.save(name)
}
func (a *app) join(name, p, owner string) (result, int, error) {
	return a.joinPinned(name, p, owner, "")
}
func (a *app) joinPinned(name, p, owner, pin string) (result, int, error) {
	return a.joinAt(name, p, owner, pin, "")
}
func (a *app) joinAt(name, p, owner, pin, signer string) (result, int, error) {
	if owner == "" || p == "" || a.groups[name] != nil || !portable(name) || strings.Contains(name, "/") {
		return nil, 2, errors.New("join NEW_GROUP PATH --owner HOST")
	}
	if a.ssh() {
		if _, _, err := parseSSHTarget(owner, a.cfg.Port); err != nil {
			return nil, 2, err
		}
	}
	path, e := a.folder(p)
	if e != nil {
		return nil, 1, e
	}
	g := newGroup(path)
	g.OwnerKey = pin
	if signer != "" {
		g.Via = pin
		g.OwnerKey = signer
	}
	g.Initial = true
	if a.ssh() {
		g.SSH = &sshRoute{Target: owner}
	} else {
		g.OwnerAddress = owner
	}
	g.JoinID = random()
	a.groups[name] = g
	// A wizard has already reached and verified this owner. Persist only
	// after a reply, so a typo in the group name does not reserve the path.
	if pin == "" {
		if e = a.save(name); e != nil {
			return nil, 1, e
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out := result{"request": g.JoinID}
	if e = a.requestAccess(ctx, name); e != nil {
		if pin != "" {
			delete(a.groups, name)
			return nil, 1, e
		}
		if errors.Is(e, denied) {
			return nil, 6, e
		}
		out["queued"] = true
		out["reason"] = e.Error()
	}
	out["owner_key"] = g.OwnerKey
	a.notify()
	return out, 0, nil
}
func (a *app) permissions(name, action, arg string, opt options) (result, int, error) {
	g := a.groups[name]
	p := &g.Policy
	if p.Owner != a.key {
		return nil, 6, denied
	}
	switch action {
	case "approve":
		r, ok := g.Requests[arg]
		if !ok {
			return nil, 2, errors.New("unknown request")
		}
		if (opt["--read-only"] == "") == (opt["--read-write"] == "") {
			return nil, 2, errors.New("specify either --read-only or --read-write")
		}
		role := read
		if opt["--read-write"] != "" {
			role = write
		}
		for key, m := range p.Members {
			if m.Name == r.Name && key != r.Key {
				return nil, 2, errors.New("duplicate device name")
			}
		}
		p.Members[r.Key] = member{r.Name, r.Address, role}
		delete(g.Requests, arg)
	case "revoke":
		var found string
		for k, m := range p.Members {
			if arg == m.Name || arg == k {
				found = k
			}
		}
		if found == "" || found == a.key {
			return nil, 2, errors.New("unknown member or owner")
		}
		if p.Accepted == nil {
			p.Accepted = map[string]bool{}
		}
		for id, r := range g.Revisions {
			if r.Author == found {
				p.Accepted[id] = true
			}
		}
		a.disconnect(name)
		delete(p.Members, found)
	}
	a.sign(p)
	a.remember(g)
	if e := a.saveBook(); e != nil {
		return nil, 1, e
	}
	a.notify()
	return result{"members": p.Members, "policy": p.Serial}, 0, a.save(name)
}

type recovery struct {
	Seed   []byte
	Policy policy
}

func (a *app) recovery(args []string, opt options) (result, int, error) {
	if len(args) < 2 {
		return nil, 2, errors.New("recovery export GROUP --output FILE | import GROUP PATH --input FILE")
	}
	name := args[1]
	g := a.groups[name]
	if args[0] == "export" {
		if g == nil || g.Policy.Owner != a.key {
			return nil, 6, denied
		}
		output := opt["--output"]
		if output == "" {
			return nil, 2, errors.New("--output required")
		}
		full, e := filepath.Abs(output)
		if e != nil {
			return nil, 1, e
		}
		dir, e := filepath.EvalSymlinks(filepath.Dir(full))
		if e != nil {
			return nil, 1, e
		}
		for _, f := range a.groups {
			if overlaps(f.Path, filepath.Join(dir, filepath.Base(full))) {
				return nil, 2, errors.New("choose a location outside synchronized folders")
			}
		}
		seed, e := os.ReadFile(filepath.Join(a.home, g.Policy.ID+".recovery"))
		if e != nil {
			return nil, 1, e
		}
		return result{"saved": output}, 0, exclusive(full, encode(recovery{seed, g.Policy}))
	}
	if args[0] != "import" || len(args) != 3 || g != nil {
		return nil, 2, errors.New("import into a new group with a local path")
	}
	data, e := os.ReadFile(opt["--input"])
	if e != nil {
		return nil, 1, e
	}
	var rec recovery
	if json.Unmarshal(data, &rec) != nil || len(rec.Seed) != 32 || !rec.Policy.valid() {
		return nil, 2, errors.New("invalid recovery file")
	}
	key := ed25519.NewKeyFromSeed(rec.Seed)
	if public(key) != rec.Policy.ID {
		return nil, 6, denied
	}
	if opt["--peer"] == "" {
		return nil, 2, errors.New("select a surviving device with --peer HOST")
	}
	latest, e := a.recoverFrom(opt["--peer"], key, rec.Policy)
	if e != nil {
		return nil, 1, e
	}
	p, e := a.folder(args[2])
	if e != nil {
		return nil, 1, e
	}
	g = newGroup(p)
	g.Policy = latest
	// Recovery keeps exactly one witness. Keep its SSH route private.
	if a.ssh() {
		for peer := range latest.Members {
			g.SSH = &sshRoute{Target: opt["--peer"], Key: peer}
		}
	}
	g.Initial = true
	a.takeOwnership(&g.Policy, key)
	if e = exclusive(filepath.Join(a.home, g.Policy.ID+".recovery"), rec.Seed); e != nil {
		return nil, 1, e
	}
	a.groups[name] = g
	a.notify()
	return result{"owner": a.key, "members": g.Policy.Members}, 0, a.save(name)
}

// The seed never crosses the wire. The survivor supplies current membership
// and the IDs of revisions it had already accepted before the recovery.
func recoveryProof(group, key string) []byte {
	return encode([]string{"ferry-recovery-v1", group, key})
}
func (a *app) recoverFrom(addr string, key ed25519.PrivateKey, prior policy) (policy, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	l, e := a.dial(ctx, addr, "")
	if e != nil {
		return policy{}, e
	}
	defer l.Close()
	msg := frame{Kind: "recover", Group: prior.ID, Proof: ed25519.Sign(key, recoveryProof(prior.ID, a.key))}
	if e = l.send(msg); e != nil {
		return policy{}, e
	}
	f, e := l.recv()
	if e != nil {
		return policy{}, e
	}
	if f.Kind != "snapshot" || f.Policy == nil || f.Policy.ID != prior.ID || !f.Policy.valid() || newer(prior, *f.Policy) || f.Policy.Members[l.key].Role == "" || l.key == f.Policy.Owner {
		return policy{}, denied
	}
	p := *f.Policy
	// Never revive the membership of a possibly stale backup. Only the
	// explicitly chosen witness remains enrolled alongside the new owner.
	witness := p.Members[l.key]
	if a.ssh() {
		witness.Address = ""
	} else {
		witness.Address = l.RemoteAddr().String()
	}
	p.Members = map[string]member{l.key: witness}
	p.Accepted = map[string]bool{}
	for id, r := range f.Revisions {
		if id != r.ID || r.Group != p.ID || !r.valid() {
			return policy{}, denied
		}
		if r.Author != l.key {
			p.Accepted[id] = true
		}
	}
	return p, nil
}
