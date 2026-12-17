package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/dustin/go-humanize"
)

type folderReport struct {
	path, rootID                          string
	files, dirs, ignored, skipped, failed int
	bytes                                 uint64
	details                               []string
}

func (s *folderReport) problem(path string, err error) {
	reason := "skipped"
	if err != nil {
		s.failed++
		reason = err.Error()
	} else {
		s.skipped++
	}
	if len(s.details) < 30 {
		s.details = append(s.details, path+" · "+reason)
	}
}

// Check the nearest existing parent before offering to create a missing root.
// Never put a probe inside a state directory or an existing shared folder.
func checkFolderPath(path, home string, roots []string) (string, error) {
	resolved := func(p string) (string, error) {
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", err
		}
		tail := ""
		for {
			_, err := os.Lstat(abs)
			if err == nil {
				parent, e := filepath.EvalSymlinks(abs)
				if e != nil {
					return "", e
				}
				return filepath.Join(parent, tail), nil
			}
			if !errors.Is(err, fs.ErrNotExist) || abs == filepath.Dir(abs) {
				return "", err
			}
			tail = filepath.Join(filepath.Base(abs), tail)
			abs = filepath.Dir(abs)
		}
	}
	if path == "~" {
		path = "~/"
	}
	abs, err := resolved(expand(path))
	if err != nil {
		return "", err
	}
	if filepath.Dir(abs) == abs {
		return "", errors.New("choose a folder below the filesystem root")
	}
	state, err := resolved(home)
	if err != nil {
		return "", err
	}
	if overlaps(abs, state) {
		return "", errors.New("choose a folder outside Ferry's private state")
	}
	for _, p := range roots {
		canonical, err := resolved(p)
		if err != nil {
			return "", err
		}
		if overlaps(abs, p) || overlaps(abs, canonical) {
			return "", errors.New("that path overlaps a folder already in Ferry")
		}
	}
	return abs, nil
}

func inspectFolder(path string) (folderReport, error) {
	g := newGroup(path)
	s := folderReport{path: path, rootID: g.RootID}
	r, err := openRoot(g)
	if err != nil {
		return s, err
	}
	defer r.Close()
	// Rules from the actual group are applied again when reviewing the first exchange.
	err = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			s.problem(p, walkErr)
			return nil
		}
		if p == "." {
			return nil
		}
		if d.IsDir() {
			s.dirs++
			return nil
		}
		if !d.Type().IsRegular() || !portable(p) {
			s.problem(p, nil)
			return nil
		}
		if match(defaults, p) != "" || fold(p) == ".ferryignore" {
			s.ignored++
			return nil
		}
		st, e := d.Info()
		if e != nil {
			s.problem(p, e)
			return nil
		}
		if !st.Mode().IsRegular() {
			s.problem(p, nil)
			return nil
		}
		s.files++
		s.bytes += uint64(st.Size())
		f, e := r.Open(p)
		if e == nil {
			var b [1]byte
			_, e = f.Read(b[:])
			if e == io.EOF {
				e = nil
			}
			e = errors.Join(e, f.Close())
		}
		if e != nil {
			s.problem(p, e)
		}
		return nil
	})
	if err != nil {
		return s, err
	}
	if s.failed != 0 {
		return s, fmt.Errorf("%d entries could not be read", s.failed)
	}
	probe := ".ferry-tmp-" + random()
	f, err := r.OpenFile(probe, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_, err = f.WriteString("ferry")
		err = errors.Join(err, f.Close(), r.Remove(probe))
	}
	if err != nil {
		return s, fmt.Errorf("cannot write and remove a test file in the folder: %w", err)
	}
	return s, nil
}

func counted(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return humanize.Comma(int64(n)) + " " + noun
}

func (w *wizard) folder(def string, roots []string) (folderReport, error) {
	rescan := false
	for {
		path := def
		var err error
		if !rescan {
			path, err = w.ask("Which folder would you like to sync? · Tab to complete", def, true)
		}
		rescan = false
		if err != nil {
			return folderReport{}, err
		}
		path, err = checkFolderPath(path, w.home, roots)
		if err != nil {
			w.warn(err.Error())
			def = ""
			continue
		}
		if _, e := os.Lstat(path); errors.Is(e, fs.ErrNotExist) {
			yes, e := w.confirm("Create " + path + "?")
			if e != nil {
				return folderReport{}, e
			}
			if !yes {
				def = ""
				continue
			}
			if e = os.MkdirAll(path, 0700); e != nil {
				w.warn(e.Error())
				continue
			}
			w.ok("Created " + path)
		}
		def = path
		var s folderReport
		err = w.wait("Scanning folder…", func() error {
			var e error
			s, e = inspectFolder(path)
			return e
		})
		if err == nil && s.files+s.dirs+s.skipped+s.ignored == 0 {
			w.ok("Folder is empty")
		} else {
			w.info(fmt.Sprintf("  %s · %s · %s", counted(s.files, "file"), counted(s.dirs, "subfolder"), humanize.Bytes(s.bytes)))
		}
		if s.ignored > 0 {
			w.info(fmt.Sprintf("  %d excluded by default. Group rules may differ.", s.ignored))
		}
		if s.skipped > 0 {
			w.warn(fmt.Sprintf("Skipping %d links, special files or unsupported names.", s.skipped))
		}
		if err != nil {
			w.warn(err.Error())
		} else {
			w.ok("Read access checked")
			w.ok("Write access · Created and removed a test file in the root")
			if s.skipped == 0 {
				return s, nil
			}
		}
		items := []string{"Show details", "Scan again", "Choose another folder", "Cancel"}
		if err == nil {
			items = append(items, "Continue with skipped entries")
		}
		for {
			idx, e := w.choose("How would you like to proceed?", items...)
			if e != nil {
				return s, e
			}
			if idx == 0 {
				w.info(path)
				if err != nil {
					w.info(err.Error())
				}
				for _, msg := range s.details {
					w.info("  " + msg)
				}
				if s.failed+s.skipped > len(s.details) {
					w.info("  Showing the first 30 issues.")
				}
				continue
			}
			switch idx {
			case 1:
				rescan = true
			case 2:
				def = ""
			case 3:
				return s, io.EOF
			case 4:
				return s, nil
			}
			break
		}

	}
}
