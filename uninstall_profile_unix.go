//go:build !windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

type profileRemoval struct {
	id, stamp         string
	recovery, forward int
	files             []string
}

var ferryPrivateFile = regexp.MustCompile(`^([a-f0-9]{64}\.recovery|ssh-[a-f0-9]{32}(\.pub)?)$`)

// No recursive deletion. Refuse an unfamiliar profile before stopping a service.
// Bind approval to the profile identity and keys, not SQLite's transient WALs.
func inspectProfile(dir string, purge bool) (profileRemoval, error) {
	var p profileRemoval
	st, e := os.Lstat(dir)
	if errors.Is(e, os.ErrNotExist) {
		return p, nil
	}
	if e != nil {
		return p, e
	}
	if !st.IsDir() || fileIdentity(dir) == "" {
		return p, errors.New("expected a local Ferry profile directory")
	}
	p.id = fileIdentity(dir)
	if !purge {
		return p, nil
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return p, e
	}
	user, e := os.Stat(home)
	if e != nil || os.SameFile(st, user) || filepath.Dir(dir) == dir || st.Mode().Perm()&0077 != 0 {
		return p, errors.New("only a dedicated private Ferry profile can be purged")
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return p, e
	}
	defer root.Close()
	var keys []string
	var configFound, deviceFound, draftFound bool
	e = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		if path == "objects" && d.IsDir() {
			p.files = append(p.files, path)
			return nil
		}
		unexpected := fmt.Errorf("unrecognized profile entry %q. Preserve it or move it outside the profile before purging", path)
		if path == "control.sock" && d.Type()&os.ModeSocket != 0 {
			p.files = append(p.files, path)
			return nil
		}
		if !d.Type().IsRegular() {
			return unexpected
		}
		switch path {
		case "activity.log", "activity.log.1", "state.db", "state.db-wal", "state.db-shm", "state.db-journal", "lock", "connection.json":
		default:
			if strings.HasPrefix(path, "objects/") && validHash(strings.TrimPrefix(path, "objects/")) {
				break
			}
			if path != "config.yaml" && path != "device.key" && path != "setup.json" && !ferryPrivateFile.MatchString(path) {
				return unexpected
			}
			info, e := d.Info()
			if e != nil || info.Size() > 4<<20 {
				return unexpected
			}
			b, e := root.ReadFile(path)
			if e != nil {
				return e
			}
			switch path {
			case "config.yaml":
				var c config
				if yaml.Unmarshal(b, &c) != nil || c.Name == "" || c.Port < 1 {
					return unexpected
				}
				configFound = true
			case "device.key":
				if len(b) != 32 {
					return unexpected
				}
				deviceFound = true
			case "setup.json":
				var draft setupDraft
				if json.Unmarshal(b, &draft) != nil || draft.Device == "" || draft.Folder == "" {
					return unexpected
				}
				draftFound = true
			default:
				if strings.HasSuffix(path, ".recovery") {
					p.recovery++
				} else if !strings.HasSuffix(path, ".pub") {
					p.forward++
				}
			}
			keys = append(keys, path, hash(b))
		}
		p.files = append(p.files, path)
		return nil
	})
	if e != nil {
		return p, e
	}
	if !(configFound && deviceFound) && !(draftFound && len(p.files) == 1) {
		return p, errors.New("profile has no matching Ferry configuration and device key. Review its contents manually")
	}
	p.stamp = hash(encode(keys))
	return p, nil
}

func (p profileRemoval) remove(dir string) error {
	current, e := inspectProfile(dir, true)
	if e != nil {
		return e
	}
	if current.id != p.id || current.stamp != p.stamp {
		return errors.New("profile changed. Files kept")
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return e
	}
	defer root.Close()
	if fileIdentity(dir) != p.id {
		return errors.New("directory changed")
	}
	// Remove only recognized local state. Unknown files, even if they appeared
	// since the last scan, prevent the final rmdir and are never followed.
	last := []string{"objects", "config.yaml", "device.key", "lock"}
	for _, file := range current.files {
		if slices.Contains(last, file) {
			continue
		}
		if e = root.Remove(filepath.FromSlash(file)); e != nil {
			return e
		}
	}
	for _, file := range last {
		if !slices.Contains(current.files, file) {
			continue
		}
		if e = root.Remove(file); e != nil {
			return e
		}
	}
	if fileIdentity(dir) != p.id {
		return errors.New("profile directory changed")
	}
	return os.Remove(dir)
}
