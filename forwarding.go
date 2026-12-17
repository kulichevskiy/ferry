package main

import (
	"crypto/ed25519"
	"errors"
	"maps"
)

type forwardedRequest struct {
	Request   request
	Signature []byte
}
type forwardedRemoval struct {
	Batch     deletion
	Signature []byte
}

func admission(owner, via, name string, r request) []byte {
	return encode([]any{"ferry-admit-1", owner, via, name, r})
}
func removal(id string, d deletion) []byte { return encode([]any{"ferry-removal-1", id, d}) }
func (g *group) firstPeer() string {
	if g.Via != "" {
		return g.Via
	}
	return g.Policy.Owner
}
func (g *group) endpointPin() string {
	if g.Via != "" {
		return g.Via
	}
	return g.OwnerKey
}

// A storage member can hold a signed request until the owner next connects.
// It never obtains policy-signing authority.
func (a *app) queueRequest(l link, f frame) error {
	g := a.groups[f.Name]
	if g == nil || g.Initial || g.Paused || g.Policy.Owner != f.Group || g.Policy.Members[a.key].Role == "" || len(f.Request) != 32 || len(f.Device) > 128 || f.Device == "" || display(f.Device) != f.Device {
		return denied
	}
	r := request{f.Request, l.key, f.Device, ""}
	if !verify(l.key, admission(f.Group, a.key, f.Name, r), f.Proof) {
		return denied
	}
	if g.Policy.Members[l.key].Role != "" {
		return l.send(frame{Kind: "approved", Policy: &g.Policy})
	}
	if g.Rejected[l.key] == r.ID {
		return denied
	}
	if g.Mail == nil {
		g.Mail = map[string]forwardedRequest{}
	}
	if len(g.Mail) >= 128 && g.Mail[l.key].Request.ID == "" {
		return denied
	}
	g.Mail[l.key] = forwardedRequest{r, f.Proof}
	if err := a.save(f.Name); err != nil {
		return err
	}
	return l.send(frame{Kind: "pending"})
}

func (a *app) carry(n, peer string, f frame) frame {
	g := a.groups[n]
	if peer == g.Policy.Owner {
		f.Mail = maps.Clone(g.Mail)
		f.Removals = maps.Clone(g.Removals)
	} else if g.Policy.Owner == a.key {
		for _, r := range g.Rejected {
			if r != "" {
				f.Refused = append(f.Refused, r)
			}
		}
	}
	if f.Pending != nil {
		f.Proof = ed25519.Sign(a.secret, removal(g.Policy.ID, *f.Pending))
	}
	return f
}
func (a *app) deliver(n, peer string, f frame) {
	g := a.groups[n]
	if g.Policy.Owner == a.key {
		for key, item := range f.Mail {
			r := item.Request
			if len(g.Requests) >= 128 || key != r.Key || len(r.ID) != 32 || len(r.Name) > 128 || display(r.Name) != r.Name || r.Name == "" || r.Address != "" || g.Policy.Members[key].Role != "" || g.Rejected[key] == r.ID {
				continue
			}
			if verify(key, admission(a.key, peer, n, r), item.Signature) {
				if existing, ok := g.Requests[r.ID]; !ok || existing == r {
					g.Requests[r.ID] = r
				}
			}
		}
		for k, d := range f.Removals {
			if !g.writable(k) || len(d.Batch.ID) != 32 || g.Policy.Decisions[k] == d.Batch.ID || !d.Batch.Blocked || !verify(k, removal(g.Policy.ID, d.Batch), d.Signature) {
				continue
			}
			if g.Proposals == nil {
				g.Proposals = map[string]*deletion{}
			}
			g.Proposals[k] = &d.Batch
		}
	} else {
		if peer == g.Policy.Owner {
			for _, id := range f.Refused {
				for k, r := range g.Mail {
					if id == r.Request.ID {
						if g.Rejected == nil {
							g.Rejected = map[string]string{}
						}
						g.Rejected[k] = id
						delete(g.Mail, k)
					}
				}
			}
		}
		for k := range g.Mail {
			if g.Policy.Members[k].Role != "" {
				delete(g.Mail, k)
			}
		}
		if f.Pending != nil && f.Pending.Blocked && g.writable(peer) && verify(peer, removal(g.Policy.ID, *f.Pending), f.Proof) {
			if g.Removals == nil {
				g.Removals = map[string]forwardedRemoval{}
			}
			g.Removals[peer] = forwardedRemoval{*f.Pending, f.Proof}
		}
		for k, d := range g.Removals {
			if g.Policy.Decisions[k] == d.Batch.ID || !g.writable(k) {
				delete(g.Removals, k)
			}
		}
	}
}
func (a *app) joinVia(name, path, host, pin, owner string) (result, int, error) {
	if !validHash(pin) || !validHash(owner) || owner == pin || owner == a.key {
		return nil, 2, errors.New("verify --key OWNER_KEY and --peer SERVER_KEY")
	}
	return a.joinAt(name, path, host, pin, owner)
}
