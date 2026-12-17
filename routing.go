package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Direct addresses and relay choices stay in local state. A peer can never
// supply the argument to an SSH process, even by setting a signed IP address.
type routePreference struct{ Mode, Via string }
type hop struct {
	address, relay string
	ssh            bool
}

func (a *app) direct(g *group, key string) []hop {
	d := a.book.Devices[key]
	ssh, tail := d.SSH, d.Tailnet
	if g != nil {
		if ssh == "" && a.ssh() {
			ssh = a.sshTarget(g, key)
		}
		if tail == "" && !a.ssh() {
			tail = g.Policy.Members[key].Address
			if tail == "" && key == g.firstPeer() {
				tail = g.OwnerAddress
			}
		}
	}
	if g == nil && tail == "" && !a.ssh() && !d.NoTailnet {
		// A relay may be an ordinary member of a different shared folder.
		// Use only current memberships and keep this address out of SSH.
		for _, name := range slices.Sorted(maps.Keys(a.groups)) {
			shared := a.groups[name]
			if shared.Paused || shared.Initial || shared.Policy.Members[a.key].Role == "" {
				continue
			}
			m := shared.Policy.Members[key]
			if m.Role != "" && m.Address != "" {
				tail = m.Address
				break
			}
		}
	}
	if tail == "" && !a.ssh() {
		tail = d.InferredTailnet
	}
	if d.NoSSH {
		ssh = ""
	}
	if d.NoTailnet {
		tail = ""
	}
	var list []hop
	if tail != "" {
		list = append(list, hop{address: tail})
	}
	if ssh != "" {
		list = append(list, hop{address: ssh, ssh: true})
	}
	return list
}
func (a *app) routes(g *group, key string) []hop {
	var r []hop
	if g.Routing.Mode != "relay" {
		r = a.direct(g, key)
	}
	if g.Routing.Mode == "direct" {
		return r
	}
	for _, k := range slices.Sorted(maps.Keys(a.book.Devices)) {
		d := a.book.Devices[k]
		if k == key || !d.Relay || g.Routing.Via != "" && g.Routing.Via != k {
			continue
		}
		for _, v := range a.direct(nil, k) {
			v.relay = k
			r = append(r, v)
		}
	}
	return r
}
func (a *app) dialPeer(ctx context.Context, n, k string) (link, error) {
	l, _, err := a.openRoute(ctx, a.routes(a.groups[n], k), k)
	return l, err
}
func (a *app) openRoute(ctx context.Context, routes []hop, key string) (link, string, error) {
	var err error
	for _, h := range routes {
		if ctx.Err() != nil {
			return link{}, "", ctx.Err()
		}
		target := key
		if h.relay != "" {
			target = h.relay
		}
		var l link
		l, err = a.dialDirect(ctx, h.address, target, h.ssh)
		if errors.Is(err, denied) {
			return link{}, "", err
		}
		if err != nil {
			continue
		}
		label := "tailscale"
		if h.ssh {
			label = "ssh"
		}
		if h.relay == "" {
			return l, label, nil
		}
		var inner link
		inner, err = a.relayDial(ctx, l, key)
		if err == nil {
			return inner, "relay via " + h.relay, nil
		}
		l.Close()
		if errors.Is(err, denied) {
			return link{}, "", err
		}
	}
	if err == nil {
		err = errors.New("no authorized route")
	}
	return link{}, "", err
}

func (a *app) allowsRelay(key string) bool {
	if !a.book.Relay {
		return false
	}
	for _, g := range a.groups {
		if !g.Initial && !g.Paused && g.Policy.Members[a.key].Role != "" && g.Policy.Members[key].Role != "" {
			return true
		}
	}
	return false
}

// The relay forwards opaque bytes between already authenticated connections.
// It has no target socket parameter, no offline spool and no inner TLS key.
type rendezvousPipe struct {
	stream link
	done   chan struct{}
}

func (a *app) relayStream(ctx context.Context, l link, f frame) {
	a.mu.Lock()
	if !a.allowsRelay(l.key) {
		a.mu.Unlock()
		l.send(frame{Error: denied.Error()})
		return
	}
	if a.rendezvous == nil {
		a.rendezvous = map[string]chan rendezvousPipe{}
	}
	if f.Kind == "relay-wait" {
		if a.rendezvous[l.key] != nil {
			a.mu.Unlock()
			return
		}
		ch := make(chan rendezvousPipe)
		a.rendezvous[l.key] = ch
		a.mu.Unlock()
		defer func() {
			a.mu.Lock()
			if a.rendezvous[l.key] == ch {
				delete(a.rendezvous, l.key)
			}
			a.mu.Unlock()
		}()
		var p rendezvousPipe
		select {
		case <-ctx.Done():
			return
		case <-time.After(12 * time.Second):
			return
		case p = <-ch:
		}
		defer close(p.done)
		a.mu.Lock()
		delete(a.rendezvous, l.key)
		permitted := a.allowsRelay(l.key) && a.allowsRelay(p.stream.key)
		a.mu.Unlock()
		if !permitted {
			return
		}
		limit := time.Now().Add(6 * time.Minute)
		l.SetDeadline(limit)
		p.stream.SetDeadline(limit)
		if l.send(frame{Kind: "ready"}) != nil || p.stream.send(frame{Kind: "ready"}) != nil {
			return
		}
		done := make(chan struct{})
		go func() { io.Copy(l, p.stream); l.SetDeadline(time.Now()); close(done) }()
		io.Copy(p.stream, l)
		p.stream.SetDeadline(time.Now())
		<-done
		return
	}
	ch := a.rendezvous[f.Device]
	a.mu.Unlock()
	if ch == nil || l.key == f.Device {
		l.send(frame{Error: "relay peer offline"})
		return
	}
	p := rendezvousPipe{l, make(chan struct{})}
	select {
	case ch <- p:
		<-p.done
	case <-ctx.Done():
	case <-time.After(time.Second):
	}
}
func (a *app) relayDial(ctx context.Context, l link, key string) (link, error) {
	if e := l.send(frame{Kind: "relay-open", Device: key}); e != nil {
		return link{}, e
	}
	f, e := l.recv()
	if e != nil {
		return link{}, e
	}
	if f.Kind != "ready" {
		return link{}, denied
	}
	cfg, e := a.tlsConfig(key)
	if e != nil {
		return link{}, e
	}
	c := tls.Client(l, cfg)
	if e = c.HandshakeContext(ctx); e != nil {
		return link{}, e
	}
	return link{c, key}, nil
}

func (a *app) waitRelay(ctx context.Context, k string, routes []hop) {
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 7*time.Minute)
		l, _, e := a.openRoute(attempt, routes, k)
		if e == nil {
			stop := context.AfterFunc(ctx, func() { l.SetDeadline(time.Now()) })
			l.SetDeadline(time.Now().Add(16 * time.Second))
			if e = l.send(frame{Kind: "relay-wait"}); e == nil {
				var f frame
				f, e = l.recv()
				if e == nil && f.Kind == "ready" {
					a.acceptVia(ctx, l, true, k)
				}
			}
			stop()
			l.Close()
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(350 * time.Millisecond):
		}
	}
}
func (a *app) links(ctx context.Context) {
	var wg sync.WaitGroup
	active := map[string]context.CancelFunc{}
	var alt net.Listener
	defer func() {
		for _, stop := range active {
			stop()
		}
		if alt != nil {
			alt.Close()
		}
		wg.Wait()
	}()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		a.mu.Lock()
		wanted := map[string]bool{}
		for k, d := range a.book.Devices {
			if !d.Relay {
				continue
			}
			routes := a.direct(nil, k)
			if len(routes) == 0 {
				continue
			}
			// A signed route change must also restart the waiting connection.
			addresses := make([]string, 0, len(routes))
			for _, route := range routes {
				addresses = append(addresses, route.address)
			}
			id := hash(encode([]any{k, d, addresses}))
			wanted[id] = true
			if active[id] == nil {
				child, cancel := context.WithCancel(ctx)
				active[id] = cancel
				wg.Go(func() { a.waitRelay(child, k, routes) })
			}
		}
		for id, stop := range active {
			if !wanted[id] {
				stop()
				delete(active, id)
			}
		}
		enabled := a.book.Alternate && !loopback()
		a.mu.Unlock()
		ip := ""
		if enabled {
			ip = "127.0.0.1"
			if a.ssh() {
				short, cancel := context.WithTimeout(ctx, time.Second)
				n, _ := a.tailnet(short)
				ip = n.IP
				cancel()
			}
		}
		addr := net.JoinHostPort(ip, strconv.Itoa(a.cfg.Port))
		if alt != nil && alt.Addr().String() != addr {
			alt.Close()
			alt = nil
			a.mu.Lock()
			a.altAddress = ""
			a.mu.Unlock()
		}
		if ip != "" && alt == nil {
			if ln, e := net.Listen("tcp", addr); e == nil {
				alt = ln
				a.mu.Lock()
				a.altAddress = addr
				a.mu.Unlock()
				wg.Go(func() {
					for {
						c, err := ln.Accept()
						if err != nil {
							return
						}
						wg.Go(func() { a.acceptVia(ctx, c, !a.ssh(), "") })
					}
				})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (a *app) deviceKey(id string) (string, error) {
	var found string
	for k, d := range a.book.Devices {
		if k == id {
			return k, nil
		}
		if d.Name == id {
			if found != "" {
				return "", errors.New("ambiguous device. Specify its key")
			}
			found = k
		}
	}
	if found == "" {
		return "", fmt.Errorf("unknown device %q", id)
	}
	return found, nil
}
