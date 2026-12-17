package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func idOf(d device) string { return d.cmd(0, "identity")["key"].(string) }
func attachDirect(t *testing.T, owner, peer device, name, addr string) {
	t.Helper()
	r := peer.cmd(0, "join", name, peer.root, "--owner", addr)
	owner.cmd(0, "approve", name, r["request"].(string), "--read-write")
	peer.cmd(0, "sync", name)
}
func TestGatewayQueue(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	owner, server, client := newDevice(t, "laptop"), newDevice(t, "storage"), newDevice(t, "mini")
	owner.put("seed.md", "hello")
	owner.cmd(0, "add", "notes", owner.root)
	// Neither the owner nor the new client needs to accept SSH here.
	addr := owner.serve()
	via := server.serve()
	attachDirect(t, owner, server, "notes", addr)
	r := client.cmd(0, "join", "notes", client.root, "--via", via, "--peer", idOf(server), "--key", idOf(owner))
	if _, e := os.Stat(filepath.Join(client.root, "seed.md")); !os.IsNotExist(e) {
		t.Fatal("unapproved transfer")
	}
	client.cmd(5, "sync", "notes")
	server.cmd(0, "sync", "notes", "--require", "laptop")
	owner.cmd(0, "approve", "notes", r["request"].(string), "--read-write")
	server.cmd(0, "sync", "notes", "--require", "laptop")
	client.cmd(0, "sync", "notes", "--require", "storage")
	client.check("seed.md", "hello")
	client.put("answer.md", "without connecting to owner")
	client.cmd(0, "sync", "notes", "--require", "storage")
	server.check("answer.md", "without connecting to owner")
}
func TestPrivateRelay(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	owner, store, mini := newDevice(t, "owner"), newDevice(t, "store"), newDevice(t, "mini")
	store.cmd(0, "add", "common", store.root)
	store.cmd(0, "device", "relay", "on")
	addr := store.serve()
	attachDirect(t, store, owner, "common", addr)
	attachDirect(t, store, mini, "common", addr)
	owner.cmd(0, "sync", "common")
	mini.cmd(0, "device", "store", "relay", "on")
	owner.cmd(0, "device", "store", "relay", "on")
	mini.serve()
	secret := t.TempDir()
	local := device{t, owner.home, secret}
	local.put("letter.md", "private payload")
	local.cmd(0, "add", "private", secret)
	local.cmd(0, "route", "private", "--mode", "relay", "--via", "store")
	local.cmd(0, "invite", "private", "mini", "--read-write")
	var id string
	for limit := time.Now().Add(8 * time.Second); time.Now().Before(limit) && id == ""; {
		runCLI(local.home, []string{"sync", "private", "--timeout", "1s"})
		incoming := mini.cmd(0, "invitations")["incoming"]
		if in, ok := incoming.(map[string]any); ok {
			for k := range in {
				id = k
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("no relayed offer")
	}
	dest := t.TempDir()
	plan := mini.cmd(0, "accept", id, "--path", dest, "--dry-run")
	mini.cmd(0, "accept", id, "--path", dest, "--apply-plan", plan["plan"].(string))
	recv := device{t, mini.home, dest}
	for limit := time.Now().Add(12 * time.Second); time.Now().Before(limit); {
		runCLI(local.home, []string{"sync", "private", "--timeout", "2s"})
		if b, _ := os.ReadFile(filepath.Join(dest, "letter.md")); string(b) == "private payload" {
			break
		}
		time.Sleep(450 * time.Millisecond)
	}
	recv.check("letter.md", "private payload")
	if store.cmd(0, "status")["folders"].(map[string]any)["private"] != nil {
		t.Fatal("relay registered private folder")
	}
	if _, err := os.Stat(filepath.Join(store.home, "objects", hash([]byte("private payload")))); !os.IsNotExist(err) {
		t.Fatal("relay stored content")
	}
	local.cmd(0, "route", "private", "--mode", "direct")
	local.cmd(3, "sync", "private")
}
func TestTrustAndRevoke(t *testing.T) {
	owner, client := pair(t, "--read-write")
	base := t.TempDir()
	client.cmd(0, "trust", "mac", "--path", base)
	owner.cmd(0, "device", "hermes", "role", "--group", "kb", "--read-only")
	client.cmd(0, "sync", "kb")
	client.check("note.md", "one\ntwo\nthree\n")
	owner.cmd(0, "disconnect", "hermes")
	client.cmd(6, "sync", "kb")
	client.check("note.md", "one\ntwo\nthree\n")
}

func TestTwoRelaysOfflineAndDenied(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	src, dst := newDevice(t, "sender"), newDevice(t, "receiver")
	first, second := newDevice(t, "first"), newDevice(t, "second")
	var routes []hop
	for _, relay := range []device{first, second} {
		group := idOf(relay)[:12]
		relay.cmd(0, "add", group, relay.root)
		relay.cmd(0, "device", "relay", "on")
		addr := relay.serve()
		for _, endpoint := range []device{src, dst} {
			attachDirect(t, relay, device{t, endpoint.home, t.TempDir()}, group, addr)
		}
		routes = append(routes, hop{address: addr, relay: idOf(relay)})
	}
	target := idOf(dst)
	dst.cmd(0, "device", "second", "relay", "on")
	dst.serve()
	a, err := openApp(src.home)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	// The first relay is reachable but the receiver only waits at the second.
	if l, _, err := a.openRoute(ctx, routes[:1], target); err == nil {
		l.Close()
		t.Fatal("receiver unexpectedly waiting on first relay")
	} else if err.Error() != "relay peer offline" || errors.Is(err, denied) {
		t.Fatalf("offline relay result: %v", err)
	}
	for {
		l, used, err := a.openRoute(ctx, routes, target)
		if err == nil {
			l.Close()
			if used != "relay via "+routes[1].relay {
				t.Fatalf("route %s", used)
			}
			break
		}
		if err.Error() != "relay peer offline" || ctx.Err() != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// Unlike an offline target, an explicit rejection must stop the search.
	first.cmd(0, "device", "relay", "off")
	if l, _, err := a.openRoute(ctx, routes, target); !errors.Is(err, denied) {
		if err == nil {
			l.Close()
		}
		t.Fatalf("expected denial on first relay, got %v", err)
	}
}

func TestMigratedOwnerRouteUsesSignedAddress(t *testing.T) {
	owner, client := pair(t, "--read-write")
	key := idOf(owner)
	a, e := openApp(client.home)
	if e != nil {
		t.Fatal(e)
	}
	g := a.groups["kb"]
	current := g.Policy.Members[key].Address
	if current == "" || !g.Policy.valid() {
		a.close()
		t.Fatal("missing signed route")
	}
	// Simulate an older join where the owner has since rebound to a new port.
	g.OwnerAddress = "127.0.0.1:0"
	e = a.save("kb")
	if e == nil {
		_, e = a.db.Exec("DROP TABLE local_settings")
	}
	a.close()
	if e != nil {
		t.Fatal(e)
	}
	owner.put("moved.md", "signed update")
	client.cmd(0, "sync", "kb", "--require", "mac", "--timeout", "1s")
	client.check("moved.md", "signed update")
	client.cmd(0, "device", "mac", "tailscale", "--target", "manual-host")
	a, e = openApp(client.home)
	if e != nil {
		t.Fatal(e)
	}
	defer a.close()
	g = a.groups["kb"]
	a.remember(g)
	if hops := a.direct(g, key); len(hops) == 0 || hops[0].address != "manual-host" {
		t.Fatal("lost override")
	}
}

func TestNonOwnerRelayAddress(t *testing.T) {
	t.Setenv("FERRY_NETWORK", "loopback")
	owner, relay, dst := newDevice(t, "owner"), newDevice(t, "relay-host"), newDevice(t, "receiver")
	owner.cmd(0, "add", "common", owner.root)
	addr := owner.serve()
	relay.cmd(0, "device", "relay", "on")
	relayAddress := relay.serve()
	attachDirect(t, owner, relay, "common", addr)
	attachDirect(t, owner, dst, "common", addr)
	relay.cmd(0, "sync", "common", "--require", "owner")
	dst.cmd(0, "device", "relay-host", "relay", "on")
	a, e := openApp(dst.home)
	if e != nil {
		t.Fatal(e)
	}
	defer a.close()
	k := idOf(relay)
	g := newGroup(t.TempDir())
	g.Routing = routePreference{"relay", k}
	check := func(want string) {
		t.Helper()
		for _, hops := range [][]hop{a.direct(nil, k), a.routes(g, idOf(owner))} {
			if want == "" && len(hops) == 0 {
				continue
			}
			if len(hops) != 1 || hops[0].address != want || hops[0].ssh {
				t.Fatalf("want %q got %v", want, hops)
			}
		}
	}
	check(relayAddress)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	l, _, e := a.openRoute(ctx, a.direct(nil, k), k)
	if e != nil {
		t.Fatal(e)
	}
	l.Close()
	for _, target := range []string{"manual-host", "off"} {
		if _, code := a.command([]string{"device", k, "tailscale"}, options{"--target": target}); code != 0 {
			t.Fatal(code)
		}
		if target == "off" {
			check("")
		} else {
			check(target)
		}
	}
}
