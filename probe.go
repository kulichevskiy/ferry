package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

// A probe travels over the pinned data connection. Use only locally generated
// reserved names, so no revision, deletion or history survives a successful test.
func probeFile(g *group, initial, edit string) (string, error) {
	r, e := openRoot(g)
	if e != nil {
		return "", e
	}
	defer r.Close()
	p := ".ferry-tmp-" + random()
	f, e := r.OpenFile(p, os.O_EXCL|os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return "", e
	}
	_, e = f.WriteString(initial)
	if e == nil {
		_, e = f.WriteString(edit)
	}
	e = errors.Join(e, f.Sync(), f.Close())
	if e != nil {
		return "", errors.Join(e, r.Remove(p))
	}
	b, e := r.ReadFile(p)
	if e != nil || string(b) != initial+edit {
		return "", errors.New("test file changed. Inspect the folder")
	}
	if e = r.Remove(p); e != nil {
		return "", e
	}
	return string(b), nil
}
func (a *app) answerProbe(l link, f frame) error {
	for _, g := range a.groups {
		if g.Policy.ID != f.Group || g.Initial || g.Paused || !g.writable(l.key) || !g.writable(a.key) || !validHash(f.Request) {
			continue
		}
		data, e := probeFile(g, f.Request, hash([]byte("edited:"+f.Request)))
		if e != nil {
			return e
		}
		return l.send(frame{Kind: "probe-reply", Request: data})
	}
	return denied
}
func (a *app) testPeers(args []string, opt options) (result, int, error) {
	n, e := a.groupName(args, opt)
	if e != nil {
		return nil, 2, e
	}
	g := a.groups[n]
	k, e := onePeer(g, a.key, opt["--peer"])
	if e != nil {
		return nil, 2, e
	}
	if !g.writable(k) || !g.writable(a.key) || g.Paused || g.Initial {
		return nil, 6, errors.New("test requires two active writers")
	}
	start := time.Now()
	data, e := probeFile(g, hash([]byte(random())), "")
	if e != nil {
		return nil, 1, e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	l, e := a.dialPeer(ctx, n, k)
	if e != nil {
		return nil, 3, e
	}
	defer l.Close()
	if e = l.send(frame{Kind: "probe", Group: g.Policy.ID, Request: data}); e != nil {
		return nil, 3, e
	}
	sent := time.Now()
	reply, e := l.recv()
	if e != nil {
		return nil, 3, e
	}
	if reply.Kind != "probe-reply" || reply.Request != data+hash([]byte("edited:"+data)) {
		return nil, 1, fmt.Errorf("round trip failed")
	}
	if _, e = probeFile(g, reply.Request, ""); e != nil {
		return nil, 1, e
	}
	return result{"group": n, "peer": g.Policy.Members[k].Name, "sent": true, "edited_reply": true, "cleaned": true, "elapsed_ms": time.Since(start).Milliseconds(), "reply_ms": time.Since(sent).Milliseconds()}, 0, nil
}
func (a *app) dialPeer(ctx context.Context, n, k string) (link, error) {
	g := a.groups[n]
	addr := g.Policy.Members[k].Address
	if a.ssh() {
		addr = a.sshTarget(g, k)
	} else if addr == "" && k == g.Policy.Owner {
		addr = g.OwnerAddress
	}
	return a.dial(ctx, addr, k)
}
