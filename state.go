package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/flock"
	"gopkg.in/yaml.v3"
	_ "modernc.org/sqlite"
	"tailscale.com/client/local"
)

const read = "read-only"
const write = "read-write"

type result map[string]any
type config struct {
	session       string
	Transport     string            `yaml:"transport"`
	SSHConfig     string            `yaml:"ssh_config,omitempty"`
	SSHPeers      map[string]string `yaml:"ssh_peers,omitempty"`
	DeleteCount   int               `yaml:"delete_count"`
	DeletePercent int               `yaml:"delete_percent"`
	Name          string
	Port          int
	HistoryDays   int `yaml:"history_days"`
	Ignore        map[string][]string
	Allow         map[string][]string
}
type member struct{ Name, Address, Role string }
type policy struct {
	Accepted      map[string]bool
	Decisions     map[string]string
	ID, Owner     string
	Epoch, Serial uint64
	Certificate   []byte
	Members       map[string]member
	Rules         []string
	Sig           []byte
}
type request struct{ ID, Key, Name, Address string }
type revision struct {
	ID                              string `json:"id"`
	Group, File, Path, Hash, Author string
	Parents                         []string
	Time                            int64
	Sig                             []byte
}
type entry struct {
	Hash, File string
	Heads      []string
	Inode      string
}
type backup struct {
	Path, Hash string
	Time       int64
}
type deletion struct {
	ID      string
	Paths   map[string]entry
	Since   int64
	Blocked bool
}
type group struct {
	Retention  *int
	LocalRules []string
	Offers     map[string]string
	Mail       map[string]forwardedRequest
	Removals   map[string]forwardedRemoval
	Routing    routePreference
	Via        string
	Actual     map[string]string

	SSH                                          *sshRoute `json:",omitempty"`
	Profile                                      string
	Offline                                      map[string]string
	LastError                                    string
	Proposals                                    map[string]*deletion
	Quarantine                                   map[string]revision
	Path, RootID, OwnerAddress, OwnerKey, JoinID string
	Policy                                       policy
	Requests                                     map[string]request
	Rejected                                     map[string]string `json:",omitempty"`
	Revisions                                    map[string]revision
	Disk                                         map[string]entry
	Applying                                     map[string]entry
	KnownDeletes                                 map[string][]string
	Pending                                      *deletion
	Backups                                      []backup
	Seen                                         map[string]int64
	Last                                         map[string]int64
	Warnings                                     []string
	Paused, Initial                              bool
}
type app struct {
	errorsSince map[string]time.Time
	rendezvous  map[string]chan rendezvousPipe
	altAddress  string

	book deviceBook

	// Reuse the LocalAPI connection pool for status polling and inbound checks.
	tailscale local.Client
	// Only the interactive joiner holding the exclusive device lock sets these.
	reviewing               string
	progress                func(direction string, done, total int)
	listenError, watchError string
	cache                   map[string]cachedFile
	active                  map[link]string
	mu                      sync.Mutex
	home, key               string
	secret                  ed25519.PrivateKey
	cfg                     config
	db                      *sql.DB
	lock                    *flock.Flock
	groups                  map[string]*group
	address                 string
	wake                    chan struct{}
}

func encode(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
func hash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func random() string       { b := make([]byte, 16); rand.Read(b); return hex.EncodeToString(b) }
func public(key ed25519.PrivateKey) string {
	return hex.EncodeToString(key.Public().(ed25519.PublicKey))
}
func verify(key string, data, sig []byte) bool {
	k, err := hex.DecodeString(key)
	return err == nil && len(k) == ed25519.PublicKeySize && ed25519.Verify(k, data, sig)
}
func proof(id, owner string, epoch uint64) []byte {
	return encode([]any{"ferry-owner-v1", id, owner, epoch})
}
func (p policy) valid() bool {
	sig := p.Sig
	p.Sig = nil
	return p.Members[p.Owner].Role == write && verify(p.ID, proof(p.ID, p.Owner, p.Epoch), p.Certificate) && verify(p.Owner, encode(p), sig)
}
func (a *app) sign(p *policy) {
	p.Serial++
	p.Sig = nil
	p.Sig = ed25519.Sign(a.secret, encode(p))
}
func (a *app) takeOwnership(p *policy, secret ed25519.PrivateKey) {
	delete(p.Members, p.Owner)
	p.ID = public(secret)
	p.Owner = a.key
	p.Epoch++
	p.Serial = 0
	p.Members[a.key] = member{a.cfg.Name, a.advertisedAddress(), write}
	p.Certificate = ed25519.Sign(secret, proof(p.ID, a.key, p.Epoch))
	a.sign(p)
}
func newGroup(path string) *group {
	return &group{Path: path, RootID: rootIdentity(path), Policy: policy{Members: map[string]member{}}, Requests: map[string]request{}, Revisions: map[string]revision{}, Disk: map[string]entry{}, Seen: map[string]int64{}, Last: map[string]int64{}}
}
func exclusive(path string, data []byte) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	return errors.Join(e, f.Close())
}
func initHome(home, name string, port int, transport string) error {
	if st, e := os.Lstat(home); e == nil && (!st.IsDir() || st.Mode().Perm()&0077 != 0 && runtime.GOOS != "windows") {
		return errors.New("FERRY_HOME must be a private directory (0700)")
	}

	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	if name == "" {
		name, _ = os.Hostname()
	}
	if name == "" || port < 1 || port > 65535 {
		return errors.New("invalid name or port")
	}
	cfg := config{Transport: transport, DeleteCount: 20, DeletePercent: 20, Name: name, Port: port, HistoryDays: 30,
		Ignore: map[string][]string{}, Allow: map[string][]string{}}
	if err := cfg.validateTransport(); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if err = exclusive(filepath.Join(home, "device.key"), key.Seed()); err != nil {
		return fmt.Errorf("init: %w", err)
	}
	return exclusive(filepath.Join(home, "config.yaml"), data)
}

var busy = errors.New("state already in use")

func openApp(home string) (*app, error) {
	b, e := os.ReadFile(filepath.Join(home, "config.yaml"))
	if e != nil {
		return nil, fmt.Errorf("run ferry init first: %w", e)
	}
	a := &app{home: home, groups: map[string]*group{}, wake: make(chan struct{}, 1)}
	if e = yaml.Unmarshal(b, &a.cfg); e != nil {
		return nil, e
	}
	if e = a.cfg.validateTransport(); e != nil {
		return nil, e
	}
	if a.cfg.DeleteCount < 1 || a.cfg.DeletePercent < 1 || a.cfg.DeletePercent > 100 || a.cfg.HistoryDays < 1 || a.cfg.Port < 1 || a.cfg.Port > 65535 {
		return nil, errors.New("invalid history_days or port")
	}
	seed, e := os.ReadFile(filepath.Join(home, "device.key"))
	if e != nil || len(seed) != 32 {
		return nil, errors.New("invalid device key")
	}
	a.secret = ed25519.NewKeyFromSeed(seed)
	a.key = public(a.secret)
	a.lock = flock.New(filepath.Join(home, "lock"))
	if ok, e := a.lock.TryLock(); e != nil {
		return nil, e
	} else if !ok {
		return nil, busy
	}
	if e = a.load(); e != nil {
		a.close()
		return nil, e
	}
	return a, nil
}
func (a *app) close() {
	if a.db != nil {
		a.db.Close()
	}
	a.lock.Unlock()
}
func (a *app) load() error {
	if err := os.MkdirAll(filepath.Join(a.home, "objects"), 0700); err != nil {
		return err
	}
	db, e := sql.Open("sqlite", filepath.Join(a.home, "state.db"))
	if e != nil {
		return e
	}
	a.db = db
	db.SetMaxOpenConns(1)
	_, e = db.Exec("PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL; CREATE TABLE IF NOT EXISTS folders(name TEXT PRIMARY KEY, state BLOB NOT NULL);")
	if e != nil {
		return e
	}
	e = a.loadBook()
	migrateDevices := e == sql.ErrNoRows
	if e != nil && !migrateDevices {
		return e
	}
	rows, e := db.Query("SELECT name,state FROM folders")
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var b []byte
		var g group
		if e = rows.Scan(&name, &b); e != nil {
			return e
		}
		if e = json.Unmarshal(b, &g); e != nil {
			return e
		}
		a.groups[name] = &g
	}
	if e = rows.Err(); e != nil || !migrateDevices {
		return e
	}
	if e = rows.Close(); e != nil {
		return e
	}
	// Older installations already pinned these members through signed policies.
	// Import once, so future explicit disconnects or route choices stay in force.
	for _, name := range slices.Sorted(maps.Keys(a.groups)) {
		g := a.groups[name]
		if g.Policy.Members[a.key].Role != "" && g.Policy.valid() {
			a.remember(g)
		}
	}
	return a.saveBook()
}
func (a *app) save(name string) error {
	g := a.groups[name]
	// A crash or Ctrl+C before integration must leave a paused join, including
	// for old daemons that normally accept an empty first sync automatically.
	if name != "" && name == a.reviewing && g.Initial {
		pending := *g
		pending.Paused = true
		g = &pending
	}
	_, e := a.db.Exec("INSERT OR REPLACE INTO folders(name,state) VALUES (?,?)", name, encode(g))
	return e
}
func (a *app) notify() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}
func (a *app) object(id string) string { return filepath.Join(a.home, "objects", id) }
func (a *app) has(id string) bool {
	if id == "" {
		return false
	}
	s, e := os.Stat(a.object(id))
	return e == nil && s.Mode().IsRegular()
}
func (a *app) store(r io.Reader, want string) (string, error) {
	f, e := os.CreateTemp(filepath.Join(a.home, "objects"), ".in-")
	if e != nil {
		return "", e
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	_, e = io.Copy(io.MultiWriter(f, h), r)
	id := hex.EncodeToString(h.Sum(nil))
	if e == nil && want != "" && id != want {
		e = errors.New("content checksum mismatch")
	}
	if e == nil && !a.has(id) {
		e = f.Sync()
	}
	if e = errors.Join(e, f.Close()); e != nil {
		return "", e
	}
	if !a.has(id) {
		e = os.Rename(f.Name(), a.object(id))
	}
	return id, e
}
func (a *app) cutoff() int64 { return time.Now().AddDate(0, 0, -a.cfg.HistoryDays).UnixNano() }
func expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		h, _ := os.UserHomeDir()
		return filepath.Join(h, p[2:])
	}
	return p
}
func overlaps(a, b string) bool {
	contains := func(base, other string) bool {
		rel, err := filepath.Rel(fold(base), fold(other))
		return err == nil && filepath.IsLocal(rel)
	}
	return contains(a, b) || contains(b, a)
}
func (a *app) folder(p string) (string, error) {
	path, e := filepath.Abs(expand(p))
	if e != nil {
		return "", e
	}
	if p == "" || filepath.Dir(path) == path {
		return "", errors.New("folder path required")
	}
	if e = os.MkdirAll(path, 0700); e != nil {
		return "", e
	}
	path, e = filepath.EvalSymlinks(path)
	if e != nil {
		return "", e
	}
	home, e := filepath.EvalSymlinks(a.home)
	if e != nil {
		return "", e
	}
	if overlaps(path, home) {
		return "", errors.New("folder overlaps Ferry state")
	}
	for _, g := range a.groups {
		if overlaps(path, g.Path) {
			return "", errors.New("overlapping groups")
		}
	}
	return path, nil
}
