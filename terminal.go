package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/term"
)

func interactiveInit(args []string) bool {
	return (len(args) == 0 || len(args) == 1 && args[0] == "init") && interactiveTerminal()
}

func interactiveTerminal() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func stateHome(home string) (string, error) {
	if home != "" {
		return home, nil
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ".ferry"), nil
}

// Keep control codes and bidirectional overrides from paths, hosts and peer labels
// out of terminal output. Only our rendering functions can emit escape sequences.
func display(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "\\u%04x", r)
		}
	}
	return b.String()
}

type wizard struct {
	session        bool
	home           string
	out            io.Writer
	line           func(string, bool) (string, error)
	choose         func(string, ...string) (int, error)
	color, animate bool
}

func startWizard(home string) int {
	path, err := stateHome(home)
	if err == nil {
		_, plain := os.LookupEnv("NO_COLOR")
		w := &wizard{home: path, out: os.Stdout, color: !plain && os.Getenv("TERM") != "dumb", animate: true}
		w.line = terminalLine
		w.choose = w.menu
		err = w.dashboard()
		if errors.Is(err, io.EOF) {
			fmt.Println("\nSetup stopped. Run ferry init to continue.")
			return 130
		}
		if err != nil {
			w.message("31", "✗", err.Error())
			return 1
		}
		return 0
	}
	fmt.Fprintln(os.Stderr, display(err.Error()))
	return 1
}

func (w *wizard) paint(color, s string) string {
	if !w.color {
		return s
	}
	return "\x1b[" + color + "m" + s + "\x1b[0m"
}
func (w *wizard) message(color, mark, s string) {
	fmt.Fprintln(w.out, w.paint(color, mark), display(s))
}
func (w *wizard) ok(s string)   { w.message("32", "✓", s) }
func (w *wizard) warn(s string) { w.message("33", "⚠", s) }
func (w *wizard) info(s string) { fmt.Fprintln(w.out, display(s)) }

func terminalLine(prompt string, folder bool) (string, error) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	defer term.Restore(fd, state)
	t := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{os.Stdin, os.Stdout}, prompt)
	if width, height, err := term.GetSize(int(os.Stdout.Fd())); err == nil && width > 0 {
		t.SetSize(width, height)
	}
	if folder {
		t.AutoCompleteCallback = completeFolder
	}
	return t.ReadLine()
}

func completeFolder(s string, pos int, key rune) (string, int, bool) {
	if key != '\t' || pos != len(s) {
		return "", 0, false
	}
	if s == "~" {
		s = "~/"
	}
	dir, base := filepath.Split(s)
	entries, err := os.ReadDir(filepath.Clean(expand(dir)))
	if err != nil {
		return "", 0, false
	}
	var prefix string
	n := 0
	for _, d := range entries {
		name := d.Name()
		if !d.IsDir() || !strings.HasPrefix(name, base) || display(name) != name || (base == "" && strings.HasPrefix(name, ".")) {
			continue
		}
		n++
		if n == 1 {
			prefix = name
			continue
		}
		for !strings.HasPrefix(name, prefix) {
			_, size := utf8.DecodeLastRuneInString(prefix)
			prefix = prefix[:len(prefix)-size]
		}
	}
	if n == 0 {
		return "", 0, false
	}
	if n == 1 {
		prefix += string(filepath.Separator)
	}
	next := dir + prefix
	return next, len(next), true
}

func (w *wizard) ask(label, def string, folder bool) (string, error) {
	if def != "" {
		label += " (" + def + ")"
	}
	for {
		s, e := w.line(w.paint("36", "?")+" "+display(label)+" › ", folder)
		if e != nil {
			return "", e
		}
		if s == "" {
			s = def
		}
		if strings.TrimSpace(s) != "" && s == strings.TrimSpace(s) && display(s) == s {
			return s, nil
		}
		w.warn("Enter a value without control characters or surrounding spaces.")
	}
}
func (w *wizard) confirm(question string) (bool, error) {
	for {
		s, e := w.line(w.paint("36", "?")+" "+display(question)+" [y/N] ", false)
		if e != nil {
			return false, e
		}
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "yes", "y":
			return true, nil
		case "no", "n", "":
			return false, nil
		}
		w.warn("Type y or n.")
	}
}

func (w *wizard) menu(title string, items ...string) (int, error) {
	fmt.Fprintln(w.out, w.paint("36", "?"), display(title), w.paint("2", "↑/↓ · Enter"))
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return 0, err
	}
	defer term.Restore(fd, state)
	selected := 0
	var buf [1]byte
	for {
		for i, s := range items {
			mark := " "
			if i == selected {
				mark = w.paint("36", "❯")
			}
			fmt.Fprintf(w.out, "\r\x1b[2K  %s %d  %s\r\n", mark, i+1, display(s))
		}
		if _, err := io.ReadFull(os.Stdin, buf[:]); err != nil {
			return 0, err
		}
		switch c := buf[0]; c {
		case 3, 4:
			return 0, io.EOF
		case '\r', '\n':
			fmt.Fprintf(w.out, "\x1b[%dA\r\x1b[J  %s %s\r\n", len(items), w.paint("36", "›"), display(items[selected]))
			return selected, nil
		case 'k':
			selected = (selected + len(items) - 1) % len(items)
		case 'j':
			selected = (selected + 1) % len(items)
		case 27:
			var arrow [2]byte
			if _, err := io.ReadFull(os.Stdin, arrow[:]); err != nil {
				return 0, err
			}
			switch string(arrow[:]) {
			case "[A", "OA":
				selected = (selected + len(items) - 1) % len(items)
			case "[B", "OB":
				selected = (selected + 1) % len(items)
			}
		default:
			if c >= '1' && int(c-'1') < len(items) {
				selected = int(c - '1')
			}
		}
		fmt.Fprintf(w.out, "\x1b[%dA", len(items))
	}
}

// Draw only while work is in flight. The operation never writes to the UI.
func (w *wizard) wait(label string, work func() error) error {
	return w.animateWork(func() string { return label }, work)
}
func (w *wizard) animateWork(label func() string, work func() error) error {
	if !w.animate {
		w.info(label())
		return work()
	}
	finished := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		tick := time.NewTicker(90 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			fmt.Fprintf(w.out, "\r\x1b[2K%s %s", w.paint("36", string(frames[i%len(frames)])), display(label()))
			select {
			case <-finished:
				fmt.Fprint(w.out, "\r\x1b[2K")
				return
			case <-tick.C:
			}
		}
	}()
	err := work()
	close(finished)
	<-stopped
	return err
}
