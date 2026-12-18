//go:build !windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

const brewFormula = "kulichevskiy/tap/ferry"

func brewRack(bin string) string { return filepath.Dir(filepath.Dir(filepath.Dir(bin))) }

// Only the executable that was invoked may be removed. Never unlink a package
// manager's binary directly, or treat a path in a service file as an executable.
func removalMethod(bin string) (string, []string, error) {
	if filepath.Base(bin) != "ferry" {
		return "", nil, errors.New("run the installed ferry binary to uninstall")
	}
	keg := filepath.Dir(filepath.Dir(bin))
	rack := brewRack(bin)
	cellar := filepath.Dir(rack)
	if filepath.Base(cellar) == "Cellar" && filepath.Base(rack) == "ferry" && filepath.Base(filepath.Dir(bin)) == "bin" {
		var receipt struct{ Source struct{ Tap string } }
		b, e := os.ReadFile(filepath.Join(keg, "INSTALL_RECEIPT.json"))
		if e != nil || json.Unmarshal(b, &receipt) != nil || receipt.Source.Tap != "kulichevskiy/tap" {
			return "", nil, errors.New("cannot verify Homebrew installation. Check brew info " + brewFormula)
		}
		brew := filepath.Join(filepath.Dir(cellar), "bin", "brew")
		if _, e = exec.LookPath(brew); e != nil {
			return "", nil, e
		}
		return "homebrew", []string{brew, "uninstall", "--formula", brewFormula}, nil
	}
	if strings.Contains(bin, "/Cellar/") || strings.Contains(bin, "/Caskroom/") {
		return "", nil, errors.New("unrecognized Homebrew installation")
	}
	if runtime.GOOS == "linux" && bin == "/usr/bin/ferry" {
		b, e := exec.Command("/usr/bin/dpkg-query", "-S", bin).Output()
		if e != nil || strings.TrimSpace(string(b)) != "ferry: "+bin {
			return "", nil, errors.New("cannot verify the Debian package for /usr/bin/ferry")
		}
		cmd := []string{"/usr/bin/dpkg", "--remove", "ferry"}
		if os.Geteuid() != 0 {
			cmd = append([]string{"/usr/bin/sudo"}, cmd...)
		}
		return "deb", cmd, nil
	}
	if strings.HasPrefix(bin, "/usr/bin/") || strings.HasPrefix(bin, "/bin/") {
		return "", nil, errors.New("use the system package manager for this executable")
	}
	return "standalone", nil, nil
}

type removalPlan struct {
	Binary              string   `json:"binary"`
	Method              string   `json:"method"`
	Command             []string `json:"command,omitempty"`
	Service             string   `json:"service,omitempty"`
	Profile             string   `json:"profile"`
	Purge               bool     `json:"purge"`
	RecoveryKeys        int      `json:"recovery_keys"`
	ForwardKeys         int      `json:"forwarding_keys"`
	Plan                string   `json:"plan"`
	binaryID, serviceID string
	state               profileRemoval
}

// Parse only values that round trip through Ferry's own service renderer.
// A different profile or a custom definition must never be silently removed.
func (p *removalPlan) findService(user, requested string) error {
	file, _, _, e := renderService(user, "", "", "uninstall")
	if e != nil {
		return e
	}
	st, e := os.Lstat(file)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	mismatch := errors.New("unrecognized or mismatched service. Check " + file + " and FERRY_HOME before uninstalling")
	if !st.Mode().IsRegular() || st.Size() > 64<<10 {
		return mismatch
	}
	b, e := os.ReadFile(file)
	if e != nil {
		return e
	}
	field := func(prefix, suffix string) string {
		_, tail, _ := strings.Cut(string(b), prefix)
		v, _, _ := strings.Cut(tail, suffix)
		if runtime.GOOS == "darwin" {
			return html.UnescapeString(v)
		}
		v, err := strconv.Unquote(v)
		if err != nil {
			return ""
		}
		return strings.ReplaceAll(v, "%%", "%")
	}
	var home, bin string
	if runtime.GOOS == "darwin" {
		home = field("<key>FERRY_HOME</key><string>", "</string>")
		bin = field("<key>ProgramArguments</key><array><string>", "</string>")
	} else {
		home = strings.TrimPrefix(field("\nEnvironment=", "\n"), "FERRY_HOME=")
		bin = strings.ReplaceAll(field("\nExecStart=", " run\n"), "$$", "$")
	}
	_, expected, _, e := renderService(user, home, bin, "uninstall")
	if e != nil || string(b) != expected || !filepath.IsAbs(home) || !filepath.IsAbs(bin) {
		return mismatch
	}
	if requested != "" && filepath.Clean(home) != p.Profile {
		return mismatch
	}
	if bin != p.Binary {
		resolved, err := filepath.EvalSymlinks(bin)
		if err != nil || resolved != p.Binary {
			// Older Homebrew services can still reference a previous versioned keg.
			if p.Method != "homebrew" || brewRack(bin) != brewRack(p.Binary) || filepath.Base(bin) != "ferry" || filepath.Base(filepath.Dir(bin)) != "bin" {
				return mismatch
			}
		}
	}
	p.Profile, p.Service, p.serviceID = home, file, hash(b)
	return nil
}

func planRemoval(requested, bin string, purge bool) (removalPlan, error) {
	var p removalPlan
	user, e := os.UserHomeDir()
	if e != nil {
		return p, e
	}
	p.Profile, e = stateHome(requested)
	if e != nil {
		return p, e
	}
	p.Profile, e = filepath.Abs(p.Profile)
	if e != nil {
		return p, e
	}
	p.Binary, e = filepath.EvalSymlinks(bin)
	if e != nil {
		return p, e
	}
	p.binaryID = fileIdentity(p.Binary)
	if p.binaryID == "" {
		return p, errors.New("cannot identify the installed executable")
	}
	p.Method, p.Command, e = removalMethod(p.Binary)
	if e != nil {
		return p, e
	}
	if e = p.findService(user, requested); e != nil {
		return p, e
	}
	p.Purge = purge
	p.state, e = inspectProfile(p.Profile, purge)
	if e != nil {
		return p, e
	}
	p.RecoveryKeys = p.state.recovery
	p.ForwardKeys = p.state.forward
	p.Plan = hash(encode([]any{version, p, p.binaryID, p.serviceID, p.state.id, p.state.stamp}))
	return p, nil
}

func (p removalPlan) apply() error {
	if p.Service != "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		file, _, cmd, err := renderService(user, p.Profile, p.Binary, "uninstall")
		if err != nil {
			return err
		}
		b, err := os.ReadFile(file)
		if file != p.Service || err != nil || hash(b) != p.serviceID {
			return errors.New("service changed. Review again")
		}
		if err = runServiceCommand(file, "uninstall", cmd); err != nil {
			return err
		}
	}
	if p.state.id != "" {
		if fileIdentity(p.Profile) != p.state.id {
			return errors.New("profile changed. Review again")
		}
		lockPath := filepath.Join(p.Profile, "lock")
		if st, e := os.Lstat(lockPath); e == nil {
			if !st.Mode().IsRegular() {
				return errors.New("invalid device lock")
			}
			lock := flock.New(lockPath)
			for i := 0; ; i++ {
				ok, err := lock.TryLock()
				if err != nil {
					return err
				}
				if ok {
					break
				}
				if p.Service == "" || i == 50 {
					return errors.New("stop ferry run before uninstalling")
				}
				time.Sleep(100 * time.Millisecond)
			}
			defer lock.Unlock()
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
		if p.Purge {
			now, e := inspectProfile(p.Profile, true)
			if e != nil {
				return e
			}
			if now.stamp != p.state.stamp || now.id != p.state.id {
				return errors.New("profile changed while stopping. Review again")
			}
		}
	}
	if fileIdentity(p.Binary) != p.binaryID {
		return errors.New("executable changed. Review again")
	}
	if len(p.Command) > 0 {
		cmd := exec.Command(p.Command[0], p.Command[1:]...)
		cmd.Env = append(os.Environ(), "HOMEBREW_NO_AUTOREMOVE=1", "HOMEBREW_NO_AUTO_UPDATE=1")
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
		if e := cmd.Run(); e != nil {
			return fmt.Errorf("package removal failed. Profile kept. %w", e)
		}
		if _, e := os.Lstat(p.Binary); !errors.Is(e, os.ErrNotExist) {
			return errors.New("package manager left the executable in place. Profile kept")
		}
	} else if e := os.Remove(p.Binary); e != nil {
		return e
	}
	if p.Purge && p.state.id != "" {
		if err := p.state.remove(p.Profile); err != nil {
			return fmt.Errorf("binary removed. Profile cleanup incomplete. %w", err)
		}
	}
	return nil
}

func uninstallCLI(home string, pos []string, opt options) ([]byte, int) {
	if len(pos) != 1 {
		return response(nil, 2, errors.New("see ferry uninstall --help"))
	}
	for flag := range opt {
		switch flag {
		case "--json", "--dry-run", "--apply-plan", "--purge":
		default:
			return response(nil, 2, fmt.Errorf("unsupported uninstall flag %s", flag))
		}
	}
	bin, e := os.Executable()
	if e != nil {
		return response(nil, 1, e)
	}
	var w *wizard
	if opt["--json"] == "" && interactiveTerminal() {
		w = &wizard{out: os.Stdout, line: terminalLine}
	}
	return runRemoval(home, bin, opt, w)
}

func (p removalPlan) preview() result {
	r := result{
		"method": p.Method, "binary": p.Binary, "profile": p.Profile,
		"purge": p.Purge, "synced_folders": "kept", "plan": p.Plan,
	}
	if len(p.Command) > 0 {
		r["command"] = p.Command
	}
	if p.Service != "" {
		r["service"] = p.Service
	}
	if p.Purge {
		r["recovery_keys"], r["forwarding_keys"] = p.RecoveryKeys, p.ForwardKeys
	}
	return r
}

func (w *wizard) confirmRemoval(p removalPlan, home, bin string) (string, bool, error) {
	w.info("Remove Ferry from this computer")
	w.info("  Binary   " + p.Binary + " · " + p.Method)
	if len(p.Command) > 0 {
		w.info("  Command  " + strings.Join(p.Command, " "))
		w.warn("Removing a shared package affects every user. Only your profile is selected.")
	}
	if p.Service != "" {
		w.info("  Service  " + p.Service)
	}
	w.info("Synced folders and other devices will stay untouched.")
	if p.state.id != "" {
		w.info("  Profile  " + p.Profile)
		if !p.Purge {
			erase, e := w.confirm("Also erase this profile, including local history and keys?")
			if e != nil {
				return "", false, e
			}
			if erase {
				next, e := planRemoval(home, bin, true)
				if e != nil {
					return "", false, e
				}
				if p.binaryID != next.binaryID || p.serviceID != next.serviceID || p.Profile != next.Profile || p.state.id != next.state.id {
					return "", false, errors.New("installation changed. Review again")
				}
				p = next
			}
		}
		if p.Purge {
			w.warn(fmt.Sprintf("You will lose this device identity, local history, %d owner recovery keys and %d SSH forwarding keys. Back them up first. Remote grants remain.", p.RecoveryKeys, p.ForwardKeys))
			answer, err := w.line("Type DELETE to erase this profile and uninstall Ferry › ", false)
			if err != nil || answer != "DELETE" {
				return "", false, err
			}
			return p.Plan, true, nil
		}
		w.info("Keeping this profile for a future installation.")
	}
	yes, err := w.confirm("Uninstall Ferry?")
	if err != nil || !yes {
		return "", false, err
	}
	return p.Plan, p.Purge, nil
}

func runRemoval(home, bin string, opt options, w *wizard) ([]byte, int) {
	purge := opt["--purge"] != ""
	p, e := planRemoval(home, bin, purge)
	if e != nil {
		return response(nil, 1, e)
	}
	if opt["--dry-run"] != "" {
		return response(p.preview(), 0, nil)
	}
	approved := opt["--apply-plan"]
	if approved == "" {
		if w == nil || opt["--json"] != "" {
			return response(p.preview(), 5, errors.New("review --dry-run then use --apply-plan ID"))
		}
		approved, purge, e = w.confirmRemoval(p, home, bin)
		if e != nil {
			return response(nil, 1, e)
		}
		if approved == "" {
			return response(result{"cancelled": true}, 0, nil)
		}
		p, e = planRemoval(home, bin, purge)
		if e != nil {
			return response(nil, 1, e)
		}
	}
	if approved != p.Plan {
		return response(nil, 5, errors.New("uninstall plan changed. Review again"))
	}
	if e = p.apply(); e != nil {
		if _, err := os.Lstat(p.Service); p.Service != "" && errors.Is(err, os.ErrNotExist) {
			e = fmt.Errorf("service removed. Check the profile at %s before retrying. %w", display(p.Profile), e)
		}
		return response(nil, 1, e)
	}
	return response(result{"uninstalled": true, "profile_removed": purge && p.state.id != "", "synced_folders": "kept"}, 0, nil)
}
