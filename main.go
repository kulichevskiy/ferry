package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

var version = "dev"

type options map[string]string

func parse(args []string) ([]string, options, error) {
	var pos []string
	opts := options{}
	for i := 0; i < len(args); i++ {
		s := args[i]
		if s == "-h" {
			s = "--help"
		}
		if !strings.HasPrefix(s, "--") {
			pos = append(pos, s)
			continue
		}
		switch s {
		case "--follow", "--purge", "--keep-both", "--session", "--yes", "--fix", "--auto-start", "--relay", "--linger", "--local", "--json", "--all", "--read-only", "--read-write", "--dry-run", "--help":
			opts[s] = "true"
		case "--lines", "--input-json", "--group", "--path", "--via", "--key", "--base", "--trust", "--method", "--mode", "--target", "--days", "--rules", "--version", "--transport", "--name", "--port", "--owner", "--profile", "--require", "--timeout", "--apply-plan", "--use-file", "--confirm", "--cancel", "--output", "--input", "--peer":
			i++
			if i >= len(args) || (s == "--apply-plan" && strings.TrimSpace(args[i]) == "") || strings.HasPrefix(args[i], "--") || args[i] == "-h" {
				return nil, nil, fmt.Errorf("missing value for %s", s)
			}
			opts[s] = args[i]
		default:
			return nil, nil, fmt.Errorf("unknown option %s", s)
		}
	}
	return pos, opts, nil
}
func response(v result, code int, e error) ([]byte, int) {
	if v == nil {
		v = result{}
	}
	if e != nil {
		v["error"] = e.Error()
		if code == 0 {
			code = 1
		}
		if errors.Is(e, denied) {
			code = 6
		}
	}
	return encode(v), code
}
func showFolder(v result) {
	status := "ready"
	if v["paused"] == true {
		status = "paused"
	} else if v["role"] == "" {
		status = "pending or revoked"
	} else if v["last_error"] != "" || v["pending"] != nil {
		status = "attention"
	}
	fmt.Printf("%s  %s  ·  %v files  ·  %s  ·  %s\n", v["folder"], v["path"], v["files"], v["role"], status)
	offline, _ := v["offline"].(map[string]any)
	last, _ := v["last_contact"].(map[string]any)
	members, _ := v["members"].(map[string]any)
	inbound, _ := v["inbound_only"].([]any)
	for _, key := range slices.Sorted(maps.Keys(members)) {
		if key == v["self"] {
			continue
		}
		m, _ := members[key].(map[string]any)
		state := "waiting"
		if timestamp, ok := last[key].(float64); ok {
			state = "last sync " + time.Unix(int64(timestamp), 0).Local().Format(time.RFC3339)
		}
		if why, ok := offline[fmt.Sprint(m["Name"])]; ok {
			state = "offline · " + fmt.Sprint(why)
		}
		if slices.Contains(inbound, m["Name"]) {
			state += " (inbound only)"
		}
		fmt.Printf("  %-20s %-12s %s\n", m["Name"], m["Role"], state)
	}
	conflicts, _ := v["conflicts"].([]any)
	fmt.Printf("  %d conflicts · %v backups · %v quarantined\n", len(conflicts), v["backups"], v["quarantined"])
	if v["pending"] != nil || v["requests"] != float64(0) {
		fmt.Printf("  Check ferry deletions %s\n", v["folder"])
	}
	if v["last_error"] != "" {
		fmt.Println(" ", v["last_error"])
	}
	if warnings, ok := v["warnings"].([]any); ok && len(warnings) > 0 {
		fmt.Println("  Skipped:", warnings)
	}
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == "pipe" {
		os.Exit(pipeMain())
	}
	if len(os.Args) == 2 && os.Args[1] == "bridge" {
		os.Exit(bridgeMain())
	}
	if interactiveInit(os.Args[1:]) {
		os.Exit(startWizard(os.Getenv("FERRY_HOME")))
	}
	out, code := runCLI(os.Getenv("FERRY_HOME"), os.Args[1:])
	if len(out) == 0 { // The follow command streamed its output directly.
		os.Exit(code)
	}
	if slices.Contains(os.Args, "--json") {
		fmt.Println(string(out))
	} else {
		var v result
		if json.Unmarshal(out, &v) == nil {
			if _, ok := v["folder"]; ok && v["files"] != nil {
				showFolder(v)
			} else if groups, ok := v["folders"].(map[string]any); ok && v["device"] == nil {
				if len(groups) == 0 {
					fmt.Println("No folders. Use ferry add GROUP PATH or ferry join GROUP PATH --owner HOST.")
				}
				for _, key := range slices.Sorted(maps.Keys(groups)) {
					if item, ok := groups[key].(map[string]any); ok {
						showFolder(item)
					}
				}
			} else if v["logs"] != nil {
				var snapshot struct{ Logs []logEntry }
				if json.Unmarshal(out, &snapshot) == nil {
					for _, entry := range snapshot.Logs {
						fmt.Println(entry)
					}
				}
			} else if s, ok := v["help"]; ok {
				fmt.Println(s)
			} else if v["uninstalled"] == true {
				fmt.Println("✓ Ferry uninstalled. Synced folders kept.")
				if v["profile_removed"] == true {
					fmt.Println("✓ Local profile removed.")
				}
			} else if v["cancelled"] == true {
				fmt.Println("Uninstall cancelled. Nothing changed.")
			} else {
				for _, k := range slices.Sorted(maps.Keys(v)) {
					value := v[k]
					if s, ok := value.(string); ok {
						fmt.Printf("%s  %s\n", k, s)
					} else {
						b, _ := json.MarshalIndent(value, "", "  ")
						fmt.Printf("%s  %s\n", k, b)
					}
				}
			}
		} else {
			fmt.Println(string(out))
		}
	}
	os.Exit(code)
}
func runCLI(home string, args []string) ([]byte, int) {
	if len(args) > 0 && args[0] == "--version" {
		args = append([]string{"version"}, args[1:]...)
	}
	pos, opt, e := parse(args)
	if e != nil {
		return response(nil, 2, e)
	}
	if len(pos) == 0 || pos[0] == "help" || opt["--help"] != "" {
		return showHelp(pos)
	}
	if _, lines := opt["--lines"]; (lines || opt["--follow"] != "") && pos[0] != "logs" {
		return response(nil, 2, errors.New("--lines and --follow are only for ferry logs"))
	}
	if pos[0] != "uninstall" && opt["--purge"] != "" {
		return response(nil, 2, errors.New("--purge is only for ferry uninstall"))
	}
	if pos[0] == "version" {
		return response(result{"version": version, "protocol": protocol}, 0, nil)
	}
	if opt["--yes"] != "" && !slices.Contains([]string{"status", "discover", "sync", "test"}, pos[0]) {
		return response(nil, 2, errors.New("--yes cannot approve this action"))
	}
	if opt["--dry-run"] != "" && opt["--apply-plan"] != "" || opt["--require"] != "" && opt["--all"] != "" {
		return response(nil, 2, errors.New("incompatible options"))
	}
	if pos[0] == "uninstall" {
		return uninstallCLI(home, pos, opt)
	}
	home, e = stateHome(home)
	if e != nil {
		return response(nil, 1, e)
	}
	if pos[0] == "logs" {
		return logsCLI(home, pos[1:], opt)
	}
	if pos[0] == "doctor" && opt["--fix"] != "" {
		return repairCLI(home, opt)
	}
	if pos[0] == "start-user-service" {
		if opt["--dry-run"] != "" || opt["--apply-plan"] != "" || opt["--yes"] != "" || loopback() {
			return response(nil, 2, denied)
		}
		e = ensureService(home)
		return response(result{"running": e == nil}, 0, e)
	}
	if pos[0] == "provision" {
		return provisionCLI(home, pos[1:], opt)
	}
	if pos[0] == "service" && (opt["--dry-run"] != "" || opt["--apply-plan"] != "" || opt["--yes"] != "") {
		return response(nil, 2, errors.New("use an explicit service action"))
	}
	if _, specified := opt["--transport"]; specified && pos[0] != "init" {
		return response(nil, 2, errors.New("--transport is set at init or in config.yaml"))
	}
	if (pos[0] == "init" || pos[0] == "run") && (opt["--dry-run"] != "" || opt["--apply-plan"] != "") {
		return response(nil, 2, errors.New("unsupported plan"))
	}
	if pos[0] == "init" {
		if v, ok := opt["--transport"]; ok && v != transportSSH && v != transportTailscale {
			return response(nil, 2, errors.New("transport must be tailscale or ssh"))
		}
		port := 7417
		if v := opt["--port"]; v != "" {
			port, _ = strconv.Atoi(v)
		}
		if _, err := os.Stat(filepath.Join(home, "config.yaml")); err == nil {
			var id struct{ Name, Key string }
			b, n := runCLI(home, []string{"identity"})
			if n != 0 {
				return b, n
			}
			if json.Unmarshal(b, &id) != nil {
				return response(nil, 1, errors.New("invalid existing identity"))
			}
			if opt["--name"] != "" || opt["--transport"] != "" || opt["--port"] != "" {
				return response(nil, 2, errors.New("already initialized. Use ferry status to inspect this device"))
			}
			return response(result{"initialized": home, "existing": true, "name": id.Name, "key": id.Key}, 0, nil)
		}
		e = initHome(home, opt["--name"], port, opt["--transport"])
		if e != nil {
			return response(nil, 1, e)
		}
		return response(result{"initialized": home}, 0, nil)
	}
	if pos[0] == "service" {
		if e := service(home, pos[1:]); e != nil {
			return response(nil, 1, e)
		}
		return response(result{"service": pos[1]}, 0, nil)
	}
	for _, key := range []string{"--output", "--input"} {
		if path := opt[key]; path != "" {
			opt[key], e = filepath.Abs(expand(path))
			if e != nil {
				return response(nil, 2, e)
			}
		}
	}
	index := -1
	if len(pos) == 3 && (pos[0] == "add" || pos[0] == "join") {
		index = 2
	}
	if len(pos) == 4 && pos[0] == "recovery" && pos[1] == "import" {
		index = 3
	}
	if index >= 0 {
		if pos[index] == "" {
			return response(nil, 2, errors.New("empty path"))
		}
		pos[index], e = filepath.Abs(expand(pos[index]))
		if e != nil {
			return response(nil, 2, e)
		}
	}
	a, e := openApp(home)
	if errors.Is(e, busy) && pos[0] == "repair-root" {
		return response(nil, 5, errors.New("stop the matching Ferry service before root repair"))
	}
	if errors.Is(e, busy) && pos[0] != "run" {
		return forward(home, pos, opt)
	}
	if e != nil {
		return response(nil, 1, e)
	}
	defer a.close()
	if pos[0] == "repair-root" {
		return response(a.repairRoot(pos[1:], opt))
	}
	if pos[0] == "run" {
		return a.run()
	}
	return a.command(pos, opt)
}
func (a *app) command(pos []string, opt options) ([]byte, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out, code, e := a.plannedCommand(pos, opt)
	return response(out, code, e)
}
func (a *app) localCommand(pos []string, opt options) (result, int, error) {
	action := pos[0]
	switch action {
	case "events":
		return a.events(pos[1:])
	case "invitations":
		return a.pendingOffers(), 0, nil
	case "invite":
		return a.invite(pos[1:], opt)
	case "accept":
		if len(pos) != 2 || opt["--apply-plan"] == "" {
			return nil, 2, errors.New("accept ID --path PATH needs --dry-run then --apply-plan")
		}
		return a.acceptOffer(pos[1], opt["--path"], false)
	case "route", "device", "disconnect", "trust":
		return a.deviceCommand(pos, opt)
	case "connect":
		return a.connect(pos[1:], opt)
	case "bridge-rpc":
		return a.bridgeCommand(opt["--input-json"])
	case "test":
		return a.testPeers(pos[1:], opt)
	case "discover":
		return a.discover()
	case "sync":
		if len(pos) == 1 {
			return a.syncAll(opt)
		}
	}
	if action == "peers" || action == "doctor" {
		return a.diagnose(action == "peers")
	}
	args := pos[1:]
	if action == "join" && len(args) == 2 {
		if opt["--via"] != "" {
			return a.joinVia(args[0], args[1], opt["--via"], opt["--peer"], opt["--key"])
		}
		return a.join(args[0], args[1], opt["--owner"])
	}
	if action == "requests" {
		out := result{}
		for k, g := range a.groups {
			if g.Policy.Owner == a.key {
				out[k] = g.Requests
			}
		}
		return result{"requests": out}, 0, nil
	}
	if action == "recovery" {
		return a.recovery(args, opt)
	}
	if action == "identity" {
		return result{"name": a.cfg.Name, "key": a.key}, 0, nil
	}
	if action == "ignore" && len(args) > 0 {
		action += " " + args[0]
		args = args[1:]
	}
	if action == "status" && len(args) == 0 {
		out := result{}
		for k, g := range a.groups {
			out[k] = a.status(k, g)
		}
		return result{"folders": out}, 0, nil
	}
	if len(args) == 0 {
		return nil, 2, errors.New("group required")
	}
	name := args[0]
	g := a.groups[name]
	if action == "add" {
		if len(args) != 2 || g != nil || !portable(name) || strings.Contains(name, "/") {
			return nil, 2, errors.New("add requires a new group and path")
		}
		p, e := a.folder(args[1])
		if e != nil {
			return nil, 1, e
		}
		g = newGroup(p)
		g.Profile = opt["--profile"]
		rules, e := g.sharedRules()
		if e != nil {
			return nil, 2, e
		}
		g.Policy.Rules = rules
		_, key, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			return nil, 1, e
		}
		a.takeOwnership(&g.Policy, key)
		if e = exclusive(filepath.Join(a.home, g.Policy.ID+".recovery"), key.Seed()); e != nil {
			return nil, 1, e
		}
		a.groups[name] = g
		if e = a.refresh(name); e != nil {
			return nil, 1, e
		}
		a.notify()
		return a.status(name, g), 0, nil
	}
	if g == nil {
		return nil, 2, errors.New("unknown group")
	}
	var arg string
	if len(args) > 1 {
		arg = filepath.ToSlash(args[1])
	}
	switch action {
	case "setup-decision":
		if len(args) != 2 {
			return nil, 2, errors.New("invalid request")
		}
		return a.setupDecision(name, arg, opt)
	case "status":
		return a.status(name, g), 0, nil
	case "sync":
		return a.syncGroup(name, opt)
	case "approve", "revoke":
		return a.permissions(name, action, arg, opt)
	case "pause", "resume":
		a.disconnect(name)
		g.Paused = action == "pause"
		a.notify()
		return result{"paused": g.Paused}, 0, a.save(name)
	case "settings":
		return a.settings(name, opt)
	case "preview":
		return a.filePreview(g, arg, opt)
	case "history":
		return result{"versions": history(a, g, arg)}, 0, nil
	case "restore":
		if out := opt["--output"]; out != "" {
			if e := a.extract(g, arg, opt["--version"], out); e != nil {
				return nil, 1, e
			}
			return result{"exported": out}, 0, nil
		}
		if e := a.restore(name, arg, opt["--version"]); e != nil {
			return nil, 1, e
		}
		a.notify()
		return result{"restored": arg}, 0, nil
	case "conflicts":
		return result{"conflicts": g.conflicts()}, 0, nil
	case "resolve":
		if !g.writable(a.key) {
			return nil, 6, denied
		}
		for _, c := range g.conflicts() {
			if c.ID == arg {
				if opt["--keep-both"] != "" {
					return a.keepBoth(name, c)
				}
				use := filepath.ToSlash(opt["--use-file"])
				if !slices.Contains(c.Paths, use) {
					return nil, 2, errors.New("select a conflict path")
				}
				files, e := a.snapshot(name)
				if e != nil {
					return nil, 1, e
				}
				if files[use].Hash == "" {
					return nil, 5, errors.New("selected file missing")
				}
				for _, p := range c.Paths {
					if p != use && files[p].Hash != g.Disk[p].Hash {
						return nil, 5, errors.New("another conflict variant has changed")
					}
				}
				actual := maps.Clone(g.Disk)
				actual[use] = files[use]
				a.record(g, g.Revisions[c.Heads[0]].Path, files[use].Hash, c.File, c.Heads)
				a.notify()
				return result{"resolved": arg}, 0, a.apply(name, actual)
			}
		}
		return nil, 5, errors.New("unknown or changed conflict")
	case "trash":
		items := map[string][]revision{}
		for p := range g.KnownDeletes {
			items[p] = history(a, g, p)
		}
		return result{"deleted": items, "local_backups": g.Backups}, 0, nil
	case "deletions":
		return a.deletions(name, opt)
	case "ignore explain":
		return result{"rule": a.rule(name, arg)}, 0, nil
	case "ignore publish":
		if a.key != g.Policy.Owner {
			return nil, 6, denied
		}
		rules, e := g.sharedRules()
		if e != nil {
			return nil, 2, e
		}
		g.Policy.Rules = rules
		a.sign(&g.Policy)
		a.notify()
		return result{"published": g.Policy.Serial}, 0, a.save(name)
	}
	return nil, 2, errors.New("unknown command; see ferry help")
}
func (a *app) status(name string, g *group) result {
	var inbound []string
	{
		for key, m := range g.Policy.Members {
			if key != a.key && len(a.routes(g, key)) == 0 {
				inbound = append(inbound, m.Name)
			}
		}
		slices.Sort(inbound)
	}
	return result{"routing": g.Routing, "actual": g.Actual, "owner": g.Policy.Owner, "initial": g.Initial, "transport": a.cfg.Transport, "inbound_only": inbound, "self": a.key, "folder": name, "id": g.Policy.ID, "path": g.Path, "role": g.Policy.Members[a.key].Role, "files": len(g.Disk), "policy": g.Policy.Serial, "paused": g.Paused, "last_contact": g.Last, "conflicts": g.conflicts(), "pending": g.Pending, "backups": len(g.Backups), "warnings": g.Warnings, "offline": g.Offline, "last_error": g.LastError, "quarantined": len(g.Quarantine), "requests": len(g.Proposals), "members": g.Policy.Members}
}
