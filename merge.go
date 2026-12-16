package main

import (
	"bytes"
	"crypto/ed25519"
	"github.com/pmezard/go-difflib/difflib"
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

func (r revision) body() []byte { r.ID = ""; r.Sig = nil; return encode(r) }
func (r revision) valid() bool {
	return r.ID == hash(r.body()) && verify(r.Author, []byte(r.ID), r.Sig)
}
func (a *app) record(g *group, p, h, file string, parents []string) entry {
	if file == "" {
		file = hash(encode([]string{g.Policy.ID, p}))
	}
	slices.Sort(parents)
	r := revision{File: file, Path: p, Group: g.Policy.ID, Hash: h, Author: a.key, Time: time.Now().UnixNano(), Parents: parents}
	r.ID = hash(r.body())
	r.Sig = ed25519.Sign(a.secret, []byte(r.ID))
	for _, id := range parents {
		g.Seen[id] = r.Time
	}
	g.Revisions[r.ID] = r
	g.Seen[r.ID] = r.Time
	return entry{Hash: h, File: file, Heads: []string{r.ID}}
}
func tips(revs map[string]revision) map[string][]string {
	superseded := map[string]bool{}
	for _, r := range revs {
		for _, id := range r.Parents {
			superseded[id] = true
		}
	}
	out := map[string][]string{}
	for id, r := range revs {
		if !superseded[id] {
			out[r.File] = append(out[r.File], id)
		}
	}
	for _, ids := range out {
		slices.Sort(ids)
	}
	return out
}
func ancestors(g *group, r revision) map[string]bool {
	ids := map[string]bool{}
	todo := slices.Clone(r.Parents)
	for len(todo) > 0 {
		id := todo[0]
		todo = todo[1:]
		if _, exists := g.Revisions[id]; exists && !ids[id] {
			ids[id] = true
			todo = append(todo, g.Revisions[id].Parents...)
		}
	}
	return ids
}
func base(g *group, l, r revision) revision {
	left, right := ancestors(g, l), ancestors(g, r)
	var common []string
	for id := range left {
		if right[id] {
			common = append(common, id)
		}
	}
	for _, id := range common {
		for _, p := range g.Revisions[id].Parents {
			delete(left, p)
		}
	}
	var found revision
	for _, id := range common {
		if left[id] {
			if found.ID != "" && (found.Hash != g.Revisions[id].Hash || found.Path != g.Revisions[id].Path) {
				return revision{}
			}
			found = g.Revisions[id]
		}
	}
	return found
}

type edit struct {
	lo, hi int
	lines  []string
}

func changes(original, modified []string) []edit {
	var out []edit
	for _, op := range difflib.NewMatcher(original, modified).GetOpCodes() {
		if op.Tag != 'e' {
			out = append(out, edit{op.I1, op.I2, modified[op.J1:op.J2]})
		}
	}
	return out
}
func mergeLines(b, l, r string) (string, bool) {
	lines := strings.SplitAfter(b, "\n")
	if len(lines) > 20000 {
		return "", false
	}
	left := changes(lines, strings.SplitAfter(l, "\n"))
	right := changes(lines, strings.SplitAfter(r, "\n"))
	if strings.TrimSpace(lines[0]) == "---" && len(left) > 0 && len(right) > 0 {
		end := len(lines)
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				end = i
				break
			}
		}
		if left[0].lo <= end && right[0].lo <= end {
			return "", false
		}
	}
	edits := append(left, right...)
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].lo < edits[j].lo })
	var out strings.Builder
	pos := 0
	for i, e := range edits {
		if i > 0 {
			prev := edits[i-1]
			if e.lo == prev.lo && e.hi == prev.hi && slices.Equal(e.lines, prev.lines) {
				continue
			}
			if e.lo < pos || e.lo == prev.lo {
				return "", false
			}
		}
		out.WriteString(strings.Join(lines[pos:e.lo], ""))
		out.WriteString(strings.Join(e.lines, ""))
		pos = e.hi
	}
	out.WriteString(strings.Join(lines[pos:], ""))
	return out.String(), true
}
func (a *app) combine(g *group, ids []string) (string, string, bool) {
	l, r := g.Revisions[ids[0]], g.Revisions[ids[1]]
	b := base(g, l, r)
	if b.Hash == "" {
		return "", "", false
	}
	p := l.Path
	if l.Path != r.Path {
		if l.Path == b.Path {
			p = r.Path
		} else if r.Path != b.Path {
			return "", "", false
		}
	}
	if l.Hash == b.Hash {
		return p, r.Hash, true
	}
	if r.Hash == b.Hash || l.Hash == r.Hash {
		return p, l.Hash, true
	}
	ext := strings.ToLower(path.Ext(p))
	if ext != ".md" && ext != ".txt" {
		return "", "", false
	}
	var input []string
	for _, h := range []string{b.Hash, l.Hash, r.Hash} {
		st, e := os.Stat(a.object(h))
		if e != nil || st.Size() > 2<<20 {
			return "", "", false
		}
		data, e := os.ReadFile(a.object(h))
		if e != nil || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return "", "", false
		}
		input = append(input, string(data))
	}
	text, ok := mergeLines(input[0], input[1], input[2])
	if !ok {
		return "", "", false
	}
	h, e := a.store(strings.NewReader(text), "")
	return p, h, e == nil
}

type conflict struct {
	ID    string   `json:"id"`
	Paths []string `json:"paths"`
	Heads []string `json:"heads"`
	File  string   `json:"file"`
}

func conflictPath(p, id string) string {
	ext := path.Ext(p)
	return strings.TrimSuffix(p, ext) + ".conflict-" + id[:12] + ext
}
func (g *group) conflicts() []conflict {
	out := []conflict{}
	grouped := map[string][]string{}
	for p, e := range g.Disk {
		grouped[e.File] = append(grouped[e.File], p)
	}
	for file, ids := range tips(g.Revisions) {
		paths := grouped[file]
		if len(paths) > 1 {
			slices.Sort(paths)
			out = append(out, conflict{hash(encode(ids))[:16], paths, ids, file})
		}
	}
	return out
}
