package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxLogSize = 1 << 20

// Old activity logs only have an exit code. Never infer a historical
// cause from the group's current LastError or Offline map.
var codeReasons = [...]string{
	"synced", "storage_or_transfer_error", "invalid_arguments", "no_peer_exchange",
	"required_peer_unavailable", "attention", "access_denied",
}

// Use only fixed categories. Error strings can include private paths,
// SSH targets, or data supplied by a peer.
func syncReason(out result, code int, err error) string {
	switch {
	case errors.Is(err, errDeviceChanged):
		return "root_device_changed"
	case errors.Is(err, errRootChanged):
		return "root_identity_changed"
	case errors.Is(err, errRootUnavailable):
		return "root_unavailable"
	case errors.Is(err, os.ErrPermission):
		return "permission_denied"
	case out["errors"] != nil:
		return "transfer_failed"
	case out["status"] == "inbound only":
		return "inbound_only"
	case out["status"] == "awaiting approval":
		return "awaiting_approval"
	case out["plan"] != nil:
		return "review_plan"
	}
	if code == 5 {
		if conflicts, _ := out["conflicts"].([]conflict); len(conflicts) > 0 {
			return "conflict"
		}
		if pending, _ := out["pending"].(*deletion); pending != nil {
			return "deletion_pending"
		}
		if count, _ := out["quarantined"].(int); count > 0 {
			return "quarantined"
		}
	}
	if offline, _ := out["offline"].(map[string]string); len(offline) > 0 {
		switch code {
		case 0:
			return "synced_with_offline_peers"
		case 3, 4:
			for _, msg := range offline {
				if strings.Contains(msg, sshHandshakeFailure) {
					return "ssh_tunnel_or_handshake_failed"
				}
			}
			if code == 3 {
				return "peers_offline"
			}
		}
	}
	return codeReasons[code]
}

func (a *app) logEvent(group string, code int, reason string) {
	path := filepath.Join(a.home, "activity.log")
	if s, e := os.Lstat(path); e == nil {
		if !s.Mode().IsRegular() || (s.Size() > maxLogSize && os.Rename(path, path+".1") != nil) {
			return
		}
	}
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if e != nil {
		return
	}
	defer f.Close()
	extra := ""
	if a.listenError != "" {
		extra += " listener_error"
	}
	if a.watchError != "" {
		extra += " watcher_error"
	}
	fmt.Fprintf(f, "%s group=%s code=%d backups=%d reason=%s%s\n",
		time.Now().UTC().Format(time.RFC3339), hash([]byte(group))[:8], code, len(a.groups[group].Backups), reason, extra)
}
