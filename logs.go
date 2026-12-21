package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type logEntry struct {
	Time          time.Time `json:"time"`
	Group         string    `json:"group"`
	Code          int       `json:"code"`
	Backups       int       `json:"backups"`
	Reason        string    `json:"reason"`
	ListenerError bool      `json:"listener_error,omitempty"`
	WatcherError  bool      `json:"watcher_error,omitempty"`
}

var logLine = regexp.MustCompile(`^(\S+) group=([0-9a-f]{8}) code=([0-6]) backups=([0-9]+)(?: reason=([a-z_]+))?( listener_error)?( watcher_error)?$`)

func parseLogLine(line []byte) (logEntry, bool) {
	m := logLine.FindSubmatch(line)
	if m == nil {
		return logEntry{}, false
	}
	t, err := time.Parse(time.RFC3339, string(m[1]))
	if err != nil {
		return logEntry{}, false
	}
	backups, err := strconv.Atoi(string(m[4]))
	if err != nil {
		return logEntry{}, false
	}
	code := int(m[3][0] - '0')
	reason := string(m[5])
	if reason == "" {
		reason = codeReasons[code]
	}
	return logEntry{t, string(m[2]), code, backups, reason, m[6] != nil, m[7] != nil}, true
}

func (e logEntry) String() string {
	label := strings.ReplaceAll(e.Reason, "_", " ")
	if e.ListenerError {
		label += " · listener error"
	}
	if e.WatcherError {
		label += " · watcher error"
	}
	return fmt.Sprintf("%s  %s  %s  (code=%d backups=%d)", e.Time.Local().Format(time.RFC3339), e.Group, label, e.Code, e.Backups)
}

// Track the file identity and byte offset, never the timestamp. Retries
// may produce several identical lines in one second.
type logReader struct {
	path, group string
	file        os.FileInfo
	offset      int64
}

func openLog(path string) (*os.File, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("expected a regular activity log")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if !os.SameFile(info, st) {
		// Rotation between Lstat and Open. The next poll will pick up the
		// new file. Never read a replacement we haven't checked.
		f.Close()
		return nil, nil, os.ErrNotExist
	}
	return f, st, nil
}

func (r *logReader) read(f *os.File, info os.FileInfo, entries *[]logEntry) error {
	if r.file == nil || !os.SameFile(r.file, info) || info.Size() < r.offset {
		r.offset = 0
	}
	r.file = info
	if info.Size() == r.offset {
		return nil
	}
	// The writer rotates at 1 MiB. Bound reads even for a damaged file.
	if info.Size()-r.offset > maxLogSize+1024 {
		return errors.New("activity log exceeds rotation limit")
	}
	data, err := io.ReadAll(io.NewSectionReader(f, r.offset, info.Size()-r.offset))
	if err != nil {
		return err
	}
	for {
		line, rest, ok := bytes.Cut(data, []byte{'\n'})
		if !ok {
			return nil // A partial line will be read again on the next poll.
		}
		r.offset += int64(len(line) + 1)
		data = rest
		if entry, valid := parseLogLine(line); valid && (r.group == "" || r.group == entry.Group) {
			*entries = append(*entries, entry)
		}
	}
}

func (r *logReader) poll() ([]logEntry, error) {
	entries := []logEntry{}
	current, st, err := openLog(r.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if current != nil {
		defer current.Close()
	}
	// Drain any writes to the previous file before switching. Never
	// hold a handle between polls, so the daemon can rotate on Windows.
	if r.file == nil || current == nil || !os.SameFile(r.file, st) {
		old, info, err := openLog(r.path + ".1")
		if err == nil {
			defer old.Close()
			if r.file == nil || os.SameFile(r.file, info) {
				if err = r.read(old, info, &entries); err != nil {
					return nil, err
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if current == nil {
		return entries, nil
	}
	err = r.read(current, st, &entries)
	return entries, err
}

func (r *logReader) follow(ctx context.Context, w io.Writer, initial []logEntry, asJSON bool) error {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	enc := json.NewEncoder(w)
	entries := initial
	for {
		for _, e := range entries {
			if asJSON {
				if err := enc.Encode(e); err != nil {
					return err
				}
			} else if _, err := fmt.Fprintln(w, e); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			var err error
			entries, err = r.poll()
			if err != nil {
				return err
			}
		}
	}
}

func logsCLI(home string, args []string, opt options) ([]byte, int) {
	for flag := range opt {
		if flag != "--follow" && flag != "--lines" && flag != "--json" {
			return response(nil, 2, fmt.Errorf("unsupported logs option %s", flag))
		}
	}
	r := logReader{path: filepath.Join(home, "activity.log")}
	if len(args) > 1 || len(args) == 1 && (!portable(args[0]) || strings.Contains(args[0], "/")) {
		return response(nil, 2, errors.New("expected logs [GROUP]"))
	}
	if len(args) == 1 {
		r.group = hash([]byte(args[0]))[:8]
	}
	n := 30
	if value, ok := opt["--lines"]; ok {
		var err error
		n, err = strconv.Atoi(value)
		if err != nil || n < 0 {
			return response(nil, 2, errors.New("--lines requires a nonnegative integer"))
		}
	}
	entries, err := r.poll()
	if err != nil {
		return response(nil, 1, err)
	}
	if len(entries) > n {
		entries = entries[len(entries)-n:]
	}
	if opt["--follow"] == "" {
		return response(result{"logs": entries}, 0, nil)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err = r.follow(ctx, os.Stdout, entries, opt["--json"] != ""); err != nil {
		return response(nil, 1, err)
	}
	return nil, 0
}
