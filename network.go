package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

const protocol = "ferry/1"
const sshHandshakeFailure = "SSH tunnel or Ferry handshake failed"

func loopback() bool { return os.Getenv("FERRY_NETWORK") == "loopback" }

type network struct {
	Online []string
	IP     string
	Peers  map[string]string
}

func (a *app) inspect(ctx context.Context) (network, error) {
	n := network{Peers: map[string]string{}}
	if a.ssh() || loopback() {
		n.IP = "127.0.0.1"
		return n, nil
	}
	return a.tailnet(ctx)
}

func (a *app) tailnet(ctx context.Context) (network, error) {
	n := network{Peers: map[string]string{}}
	s, e := a.tailscale.Status(ctx)
	if e != nil {
		return n, fmt.Errorf("Tailscale unavailable: %w", e)
	}
	if s.BackendState != "Running" || len(s.TailscaleIPs) == 0 {
		return n, errors.New("Tailscale offline")
	}
	n.IP = s.TailscaleIPs[0].String()
	for _, p := range s.Peer {
		if len(p.TailscaleIPs) == 0 {
			continue
		}
		if p.Online {
			n.Online = append(n.Online, p.TailscaleIPs[0].String())
		}
		dns := strings.TrimSuffix(p.DNSName, ".")
		for _, v := range []string{p.HostName, dns, strings.Split(dns, ".")[0], p.TailscaleIPs[0].String()} {
			if v == "" {
				continue
			}
			if old, ok := n.Peers[v]; ok && old != p.TailscaleIPs[0].String() {
				n.Peers[v] = ""
			} else {
				n.Peers[v] = p.TailscaleIPs[0].String()
			}
		}
	}
	return n, nil
}
func (a *app) endpoint(ctx context.Context, addr string) (string, error) {
	host, port, e := net.SplitHostPort(addr)
	if e != nil {
		host = addr
		port = strconv.Itoa(a.cfg.Port)
	}
	if loopback() {
		if host != "127.0.0.1" {
			return "", errors.New("loopback only")
		}
		return net.JoinHostPort(host, port), nil
	}
	n, e := a.tailnet(ctx)
	if e != nil {
		return "", e
	}
	ip := n.Peers[host]
	if ip == "" {
		return "", fmt.Errorf("unknown or ambiguous tailnet peer %q", host)
	}
	return net.JoinHostPort(ip, port), nil
}
func (a *app) advertisedAddress() string {
	if a.ssh() {
		return ""
	}
	return a.address
}

func (a *app) listen(ctx context.Context) (net.Listener, error) {
	n, e := a.inspect(ctx)
	if e != nil {
		return nil, e
	}
	port := a.cfg.Port
	if loopback() {
		port = 0
	}
	ln, e := net.Listen("tcp", net.JoinHostPort(n.IP, strconv.Itoa(port)))
	if e != nil {
		return nil, e
	}
	a.address = ln.Addr().String()
	address := a.advertisedAddress()
	for name, g := range a.groups {
		if g.Policy.Owner == a.key && g.Policy.Members[a.key].Address != address {
			g.Policy.Members[a.key] = member{a.cfg.Name, address, write}
			a.sign(&g.Policy)
			if e = a.save(name); e != nil {
				ln.Close()
				return nil, e
			}
		}
	}
	return ln, nil
}
func peerKey(s tls.ConnectionState) string {
	if s.NegotiatedProtocol != protocol || len(s.PeerCertificates) != 1 {
		return ""
	}
	pk, ok := s.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	if !ok {
		return ""
	}
	return hex.EncodeToString(pk)
}
func (a *app) tlsConfig(pin string) (*tls.Config, error) {
	tmpl := x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, e := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, a.secret.Public(), a.secret)
	if e != nil {
		return nil, e
	}
	// TLS proves possession of the long-lived Ed25519 device key. The first
	// enrollment uses the selected Tailscale or SSH host, then we pin the key.
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: a.secret}},
		MinVersion: tls.VersionTLS13, NextProtos: []string{protocol}, ClientAuth: tls.RequireAnyClientCert,
		InsecureSkipVerify: true, SessionTicketsDisabled: true, VerifyConnection: func(s tls.ConnectionState) error {
			key := peerKey(s)
			if key == "" || key == a.key || pin != "" && key != pin {
				return denied
			}
			return nil
		}}, nil
}

type frame struct {
	Mail     map[string]forwardedRequest `json:",omitempty"`
	Removals map[string]forwardedRemoval `json:",omitempty"`
	Refused  []string                    `json:",omitempty"`

	Proof                                              []byte
	Kind, Name, Group, Request, Address, Device, Error string
	Policy                                             *policy
	Revisions                                          map[string]revision
	Need                                               []string
	Pending                                            *deletion
}
type link struct {
	*tls.Conn
	key string
}

func (l link) send(f frame) error {
	b := encode(f)
	if len(b) > 64<<20 {
		return errors.New("manifest too large")
	}
	if e := binary.Write(l, binary.BigEndian, uint32(len(b))); e != nil {
		return e
	}
	_, e := l.Write(b)
	return e
}
func (l link) recv() (frame, error) {
	var f frame
	var n uint32
	if e := binary.Read(l, binary.BigEndian, &n); e != nil {
		return f, e
	}
	if n > 64<<20 {
		return f, errors.New("invalid frame size")
	}
	b := make([]byte, n)
	if _, e := io.ReadFull(l, b); e != nil {
		return f, e
	}
	if e := json.Unmarshal(b, &f); e != nil {
		return f, e
	}
	if f.Error != "" {
		if f.Error == denied.Error() {
			return f, denied
		}
		return f, errors.New(f.Error)
	}
	return f, nil
}
func (a *app) dial(ctx context.Context, addr, pin string) (link, error) {
	return a.dialDirect(ctx, addr, pin, a.ssh())
}
func (a *app) dialDirect(ctx context.Context, addr, pin string, ssh bool) (link, error) {
	cfg, e := a.tlsConfig(pin)
	if e != nil {
		return link{}, e
	}
	var raw net.Conn
	var handshake context.Context
	var cancel context.CancelFunc
	if ssh {
		raw, e = a.dialSSH(ctx, addr)
		handshake, cancel = context.WithTimeout(ctx, 10*time.Second)
	} else {
		endpoint, err := a.endpoint(ctx, addr)
		if err != nil {
			return link{}, err
		}
		handshake, cancel = context.WithTimeout(ctx, 3*time.Second)
		raw, e = (&net.Dialer{}).DialContext(handshake, "tcp", endpoint)
	}
	defer cancel()
	if e != nil {
		return link{}, e
	}
	conn := tls.Client(raw, cfg)
	if e = conn.HandshakeContext(handshake); e != nil {
		raw.Close()
		if ssh && !errors.Is(e, denied) {
			return link{}, fmt.Errorf(sshHandshakeFailure+" (check known_hosts, login, forwarding and listener): %w", e)
		}
		return link{}, e
	}
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	return link{conn, peerKey(conn.ConnectionState())}, nil
}
func (a *app) accept(ctx context.Context, raw net.Conn) {
	a.acceptVia(ctx, raw, a.ssh(), "")
}
func (a *app) acceptVia(ctx context.Context, raw net.Conn, local bool, relay string) {
	via := relay != ""
	defer raw.Close()
	raw.SetDeadline(time.Now().Add(10 * time.Second))
	if !via && local {
		addr, ok := raw.RemoteAddr().(*net.TCPAddr)
		if !ok || !addr.IP.IsLoopback() {
			return
		}
	} else if !via && !loopback() {
		who, e := a.tailscale.WhoIs(ctx, raw.RemoteAddr().String())
		if e != nil || who.Node == nil {
			return
		}
	}
	cfg, e := a.tlsConfig("")
	if e != nil {
		return
	}
	conn := tls.Server(raw, cfg)
	if conn.HandshakeContext(ctx) != nil {
		return
	}
	l := link{conn, peerKey(conn.ConnectionState())}
	f, e := l.recv()
	if e != nil {
		return
	}
	if via && f.Kind != "sync" && f.Kind != "probe" && f.Kind != "offer" {
		return
	}
	if f.Kind == "relay-wait" || f.Kind == "relay-open" {
		a.relayStream(ctx, l, f)
		return
	}
	if f.Kind == "hello" {
		l.send(frame{Kind: "hello", Device: a.cfg.Name})
		return
	}
	if !a.mu.TryLock() {
		l.send(frame{Error: "peer busy"})
		return
	}
	defer a.mu.Unlock()
	if f.Kind == "sync" || f.Kind == "probe" {
		for _, g := range a.groups {
			if g.Policy.ID != f.Group {
				continue
			}
			if via && g.Routing.Mode == "direct" || g.Routing.Mode == "relay" && (!via || g.Routing.Via != relay) {
				l.send(frame{Error: "route disabled"})
				return
			}
		}
	}
	raw.SetDeadline(time.Now().Add(6 * time.Minute))
	if e = a.incoming(l, f); e != nil {
		msg := "peer failed to apply changes"
		if errors.Is(e, denied) {
			msg = denied.Error()
		}
		l.send(frame{Error: msg})
	}
}
