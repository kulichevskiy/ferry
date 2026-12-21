package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/bmatcuk/doublestar/v4"
	"golang.org/x/text/unicode/norm"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

var defaults = []string{".git/", ".env", ".env.*", ".ssh/", ".DS_Store", "Thumbs.db", "node_modules/", ".trash/", ".obsidian/workspace*.json", "*.tmp", "*.swp"}

func match(rules []string, p string) string {
	p = fold(p)
	var matched string
	for _, rule := range rules {
		rule = strings.TrimSpace(rule)
		if rule == "" || strings.HasPrefix(rule, "#") {
			continue
		}
		pat := fold(strings.TrimPrefix(rule, "!"))
		dir := strings.HasSuffix(pat, "/")
		pat = strings.TrimSuffix(pat, "/")
		base := !strings.Contains(pat, "/")
		pat = strings.TrimPrefix(pat, "/")
		part := p
		if dir {
			part = path.Dir(p)
		}
		for part != "." && part != "/" && part != "" {
			name := part
			if base {
				name = path.Base(part)
			}
			ok, _ := doublestar.Match(pat, name)
			if ok {
				matched = rule
				if strings.HasPrefix(rule, "!") {
					matched = ""
				}
				break
			}
			part = path.Dir(part)
		}
	}
	return matched
}
func (a *app) rule(name, p string) string {
	if fold(p) == ".ferryignore" || strings.HasPrefix(fold(path.Base(p)), ".ferry-tmp-") {
		return "reserved"
	}
	if r := builtIn(a.groups[name].Policy.Rules, p); r != "" && match(a.cfg.Allow[name], p) == "" {
		return r
	}
	if r := match(a.groups[name].Policy.Rules, p); r != "" {
		return r
	}
	if r := match(a.cfg.Ignore[name], p); r != "" {
		return r
	}
	return match(a.groups[name].LocalRules, p)
}

var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])([.]|$)`)

func portable(p string) bool {
	if !fs.ValidPath(p) || p == "." || !utf8.ValidString(p) || strings.ContainsAny(p, "\\:*?\"<>|") {
		return false
	}
	for _, piece := range strings.Split(p, "/") {
		if reserved.MatchString(piece) || strings.TrimRight(piece, ". ") != piece || strings.IndexFunc(piece, func(r rune) bool { return r < 32 }) >= 0 {
			return false
		}
	}
	return true
}
func fold(p string) string { return strings.ToLower(norm.NFC.String(p)) }

var (
	errRootUnavailable = errors.New("folder root unavailable; synchronization paused")
	errRootChanged     = errors.New("folder identity changed; synchronization paused")
	errDeviceChanged   = errors.New("folder device number changed; verify the mount before syncing")
)

// Keep the legacy device:inode identity for filesystems without a UUID.
// Once a UUID is pinned, an unavailable UUID must fail closed.
func inspectRoot(path string) (*os.Root, string, string, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, "", "", errRootUnavailable
	}
	id := fileIdentity(path)
	if id == "" {
		return nil, "", "", errRootUnavailable
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, "", "", err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(st, opened) || id != fileIdentity(path) {
		root.Close()
		return nil, "", "", errRootChanged
	}
	return root, id, volumeIdentity(root), nil
}

func rootIdentity(path string) string {
	root, legacy, stable, err := inspectRoot(path)
	if err != nil {
		return ""
	}
	root.Close()
	if stable != "" {
		return stable
	}
	return legacy
}

func deviceChanged(saved, current string) bool {
	_, oldInode, _ := strings.Cut(saved, ":")
	_, inode, _ := strings.Cut(current, ":")
	return saved != current && inode != "" && inode == oldInode && !strings.Contains(inode, ":")
}

func openRoot(g *group) (*os.Root, error) {
	if g.RootID == "" {
		return nil, errRootUnavailable
	}
	root, legacy, stable, err := inspectRoot(g.Path)
	if err != nil {
		return nil, err
	}
	if g.RootID == stable || g.RootID == legacy {
		// Upgrade a verified legacy pin on the next normal group save.
		if stable != "" {
			g.RootID = stable
		}
		return root, nil
	}
	root.Close()
	if deviceChanged(g.RootID, legacy) {
		return nil, errDeviceChanged
	}
	return nil, errRootChanged
}
func readRules(g *group) ([]string, error) {
	r, e := openRoot(g)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	st, e := r.Lstat(".ferryignore")
	if errors.Is(e, fs.ErrNotExist) {
		return nil, nil
	}
	if e != nil || !st.Mode().IsRegular() {
		return nil, errors.New("invalid .ferryignore")
	}
	b, e := r.ReadFile(".ferryignore")
	if e != nil {
		return nil, e
	}
	list := strings.Split(string(b), "\n")
	for _, s := range list {
		if !doublestar.ValidatePattern(strings.TrimSpace(s)) {
			return nil, fmt.Errorf("invalid ignore rule %q", s)
		}
	}
	return list, nil
}
func digest(r io.Reader) (string, error) {
	h := sha256.New()
	_, e := io.Copy(h, r)
	return hex.EncodeToString(h.Sum(nil)), e
}
func onDisk(r *os.Root, p string) (string, error) {
	st, e := r.Lstat(p)
	if errors.Is(e, fs.ErrNotExist) {
		return "", nil
	}
	if e != nil {
		return "", e
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("not a file: %s", p)
	}
	f, e := r.Open(p)
	if e != nil {
		return "", e
	}
	defer f.Close()
	return digest(f)
}

type cachedFile struct {
	info fs.FileInfo
	hash string
}

func (a *app) snapshot(name string) (map[string]entry, error) { return a.readSnapshot(name, true) }
func (a *app) readSnapshot(name string, store bool) (map[string]entry, error) {
	g := a.groups[name]
	r, e := openRoot(g)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	if a.cache == nil {
		a.cache = map[string]cachedFile{}
	}
	files := map[string]entry{}
	names := map[string]string{}
	g.Warnings = nil
	err := fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == "." {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if a.rule(name, p) != "" {
			return nil
		}
		if !d.Type().IsRegular() || !portable(p) {
			g.Warnings = append(g.Warnings, p)
			if _, known := g.Disk[p]; known {
				return fmt.Errorf("unsafe replacement: %s", p)
			}
			return nil
		}
		if other := names[fold(p)]; other != "" {
			return fmt.Errorf("filename collision: %s, %s", other, p)
		}
		names[fold(p)] = p
		full := filepath.Join(g.Path, p)
		info, e := d.Info()
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("changed type: %s", p)
		}
		prev := a.cache[full]
		if prev.info != nil && os.SameFile(info, prev.info) && info.Size() == prev.info.Size() && info.ModTime() == prev.info.ModTime() && a.has(prev.hash) {
			files[p] = entry{Hash: prev.hash, Inode: fileIdentity(full)}
			return nil
		}
		h, e := onDisk(r, p)
		if e != nil {
			return e
		}
		if h == "" {
			return errors.New("file disappeared during scan")
		}
		if store && !a.has(h) {
			f, e := r.Open(p)
			if e != nil {
				return e
			}
			_, e = a.store(f, h)
			f.Close()
			if e != nil {
				return e
			}
		}
		a.cache[full] = cachedFile{info, h}
		files[p] = entry{Hash: h, Inode: fileIdentity(full)}
		return nil
	})
	return files, err
}

// Check every existing parent as well as confining all operations to the opened root.
func safeParents(r *os.Root, p string) error {
	if !portable(p) {
		return fmt.Errorf("unsafe path %q", p)
	}
	for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
		st, e := r.Lstat(dir)
		if errors.Is(e, fs.ErrNotExist) {
			continue
		}
		if e != nil {
			return e
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe directory %s", dir)
		}
	}
	return nil
}
func (a *app) replace(r *os.Root, p, before, after string) error {
	if e := safeParents(r, p); e != nil {
		return e
	}
	if e := r.MkdirAll(path.Dir(p), 0700); e != nil {
		return e
	}
	tmp := path.Join(path.Dir(p), ".ferry-tmp-"+random())
	if after != "" {
		in, e := os.Open(a.object(after))
		if e != nil {
			return e
		}
		defer in.Close()
		f, e := r.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		defer r.Remove(tmp)
		h, e := digest(io.TeeReader(in, f))
		if e == nil && h != after {
			e = errors.New("invalid stored content")
		}
		if e == nil {
			e = f.Sync()
		}
		if e = errors.Join(e, f.Close()); e != nil {
			return e
		}
	}
	current, e := onDisk(r, p)
	if e != nil {
		return e
	}
	if current == after {
		return nil
	}
	if current != before {
		return fmt.Errorf("concurrent edit: %s; retry sync", p)
	}
	if after == "" {
		return r.Remove(p)
	}
	return r.Rename(tmp, p)
}
