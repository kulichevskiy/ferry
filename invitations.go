package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"
)

type invitation struct {
	Name, Sender string
	Policy       policy
}

func (a *app) pendingOffers() result {
	out := result{}
	for name, g := range a.groups {
		if len(g.Offers) > 0 {
			out[name] = g.Offers
		}
	}
	return result{"incoming": a.book.Incoming, "outgoing": out}
}

func (a *app) invite(args []string, opt options) (result, int, error) {
	if len(args) != 2 {
		return nil, 2, errors.New("invite GROUP DEVICE --read-write or --read-only")
	}
	n := args[0]
	g := a.groups[n]
	if g == nil || g.Policy.Owner != a.key || g.Paused {
		return nil, 6, denied
	}
	k, e := a.deviceKey(args[1])
	if e != nil {
		return nil, 2, e
	}
	if opt["--cancel"] != "" {
		if g.Offers[k] == "" || opt["--cancel"] != g.Offers[k] {
			return nil, 5, errors.New("unknown invitation")
		}
		delete(g.Offers, k)
		return a.permissions(n, "revoke", k, nil)
	}
	if (opt["--read-only"] == "") == (opt["--read-write"] == "") {
		return nil, 2, errors.New("choose one access level")
	}
	if g.Policy.Members[k].Role != "" {
		return nil, 2, errors.New("already a member or invited")
	}
	d := a.book.Devices[k]
	for _, m := range g.Policy.Members {
		if m.Name == d.Name {
			return nil, 2, errors.New("duplicate name")
		}
	}
	role := read
	if opt["--read-write"] != "" {
		role = write
	}
	if g.Offers == nil {
		g.Offers = map[string]string{}
	}
	g.Policy.Members[k] = member{d.Name, "", role}
	g.Offers[k] = random()
	a.sign(&g.Policy)
	if e = a.save(n); e != nil {
		return nil, 1, e
	}
	a.notify()
	return result{"queued": g.Offers[k], "device": d.Name, "role": role}, 0, nil
}

func (a *app) sendOffers(ctx context.Context, n string) {
	g := a.groups[n]
	for _, k := range slices.Sorted(maps.Keys(g.Offers)) {
		if g.Paused || g.Policy.Owner != a.key {
			return
		}
		if g.Policy.Members[k].Role == "" {
			delete(g.Offers, k)
			continue
		}
		paths := a.routes(g, k)
		if len(paths) == 0 {
			continue
		}
		f := frame{Kind: "offer", Policy: freeze(g.Policy), Name: n, Request: g.Offers[k]}
		var reply frame
		err := a.networkWait(func() error {
			sub, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			l, _, err := a.openRoute(sub, paths, k)
			if err != nil {
				return err
			}
			defer l.Close()
			if err = l.send(f); err != nil {
				return err
			}
			reply, err = l.recv()
			return err
		})
		if err == nil && reply.Kind == "accepted" && g.Offers[k] == f.Request {
			delete(g.Offers, k)
			if e := a.save(n); e != nil {
				g.Offers[k] = f.Request
			}
		}
	}
}

func (a *app) receiveOffer(l link, f frame) error {
	p := f.Policy
	if p == nil || p.Owner != l.key || !p.valid() || p.Members[a.key].Name != a.cfg.Name || !validGroup(f.Name) || len(f.Request) != 32 {
		return denied
	}
	sender, known := a.book.Devices[l.key]
	if !known {
		return denied
	}
	if g := a.groups[f.Name]; g != nil {
		if g.Policy.ID != p.ID || g.Policy.Owner != l.key || g.Paused || g.Initial {
			return denied
		}
		return l.send(frame{Kind: "accepted"})
	}
	if len(a.book.Incoming) >= 128 {
		return denied
	}
	if a.book.Incoming == nil {
		a.book.Incoming = map[string]invitation{}
	}
	a.book.Incoming[f.Request] = invitation{f.Name, l.key, *p}
	if err := a.saveBook(); err != nil {
		return err
	}
	if sender.Trust != "" && sender.Trust != "ask" && filepath.IsAbs(sender.Trust) && f.Name[0] != '.' {
		// Only an exclusive, new direct child of the explicitly allowed root.
		base, e := filepath.EvalSymlinks(sender.Trust)
		if e == nil && base == sender.Trust && fileIdentity(base) == sender.TrustID {
			r, e := os.OpenRoot(base)
			if e == nil {
				defer r.Close()
				path := filepath.Join(base, f.Name)
				if _, err := a.safeInvitePath(path); err == nil && r.Mkdir(f.Name, 0700) == nil {
					if _, _, err = a.acceptOffer(f.Request, path, true); err == nil {
						return l.send(frame{Kind: "accepted"})
					}
				}
			}
		}
	}
	return l.send(frame{Kind: "pending"})
}

func (a *app) safeInvitePath(path string) (string, error) {
	var roots []string
	for _, g := range a.groups {
		roots = append(roots, g.Path)
	}
	return checkFolderPath(path, a.home, roots)
}
func (a *app) acceptOffer(id, path string, automatic bool) (result, int, error) {
	v, ok := a.book.Incoming[id]
	if !ok || a.groups[v.Name] != nil || !v.Policy.valid() || v.Policy.Owner != v.Sender {
		return nil, 5, errors.New("unknown invitation or conflicting group")
	}
	if _, known := a.book.Devices[v.Sender]; !known {
		return nil, 6, denied
	}
	if path == "" {
		path = "~/" + v.Name
	}
	canonical, e := a.safeInvitePath(path)
	if e != nil {
		return nil, 2, e
	}
	if automatic && canonical != path {
		return nil, 5, errors.New("directory changed")
	}
	if automatic {
		entries, err := os.ReadDir(canonical)
		if err != nil || len(entries) > 0 {
			return nil, 5, errors.New("review this existing folder first")
		}
	}
	root, e := a.folder(canonical)
	if e != nil || root != canonical {
		return nil, 1, errors.New("cannot create the selected folder")
	}
	g := newGroup(root)
	g.Policy = v.Policy
	g.OwnerKey = v.Sender
	files, e := a.inventory(v.Name, g)
	if e != nil {
		return nil, 1, e
	}
	if len(files) > 0 && (automatic || !g.writable(a.key)) {
		return nil, 5, errors.New("choose an empty directory or review a writable merge")
	}
	a.groups[v.Name] = g
	if e = a.refresh(v.Name); e != nil {
		delete(a.groups, v.Name)
		return nil, 1, e
	}
	delete(a.book.Incoming, id)
	a.remember(g)
	a.notify()
	return result{"accepted": v.Name, "path": root}, 0, a.saveBook()
}
