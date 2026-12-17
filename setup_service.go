package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"time"
)

// Prompt explicitly because installation persists across sessions. A service
// error must never fall back to overwriting an existing installation.
func (w *wizard) autostart() (bool, error) {
	if runtime.GOOS == "windows" {
		w.info("Use ferry help service for Windows service account permissions.")
		return false, nil
	}
	if loopback() {
		return false, nil
	}
	yes, e := w.confirm("Install and start the Ferry user service at login?")
	if e != nil || !yes {
		return false, e
	}
	if e = service(w.home, []string{"install"}); e != nil {
		return false, fmt.Errorf("service install failed: %w. Check ferry help service before retrying", e)
	}
	if e = service(w.home, []string{"start"}); e != nil {
		return false, fmt.Errorf("service installed but startup failed: %w. See ferry help service", e)
	}
	return true, nil
}

func (w *wizard) checkListener() error {
	var status struct {
		Listening     string
		ListenerError string `json:"listener_error"`
		WatcherError  string `json:"watcher_error"`
	}
	err := w.wait("Checking Ferry…", func() error {
		for i := 0; i < 60; i++ {
			data, code := forward(w.home, []string{"doctor"}, nil)
			if json.Unmarshal(data, &status) == nil {
				if status.ListenerError != "" {
					return errors.New(status.ListenerError)
				}
				if status.WatcherError != "" {
					return errors.New(status.WatcherError)
				}
				if status.Listening != "" && code == 0 {
					return nil
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		return errors.New("listener not ready")
	})
	if err != nil {
		return fmt.Errorf("%w. Run ferry doctor for details", err)
	}
	w.ok("Ferry is running · " + status.Listening)
	return nil
}

func (w *wizard) owner(name string) error {
	var identity struct{ Key, Name string }
	if err := w.call(&identity, "identity"); err != nil {
		return err
	}
	w.info("Owner      " + identity.Name)
	w.info("Public key " + identity.Key)
	background := w.running()
	if !background {
		var err error
		background, err = w.autostart()
		if err != nil {
			return err
		}
	}
	var done chan error
	if !background {
		a, e := openApp(w.home)
		if e != nil {
			return e
		}
		defer a.close()
		ctx, cancel := context.WithCancel(context.Background())
		done = make(chan error, 1)
		go func() { done <- a.serve(ctx, nil, true); close(done) }()
		defer func() { cancel(); <-done }()
	}
	if err := w.checkListener(); err != nil {
		return err
	}
	w.info("Run ferry init on the other device and join " + name + ".")
	if background {
		yes, e := w.confirm("Wait here for an access request? You can also return with ferry init.")
		if e != nil || !yes {
			return e
		}
	} else {
		w.info("Keep this window open. Ctrl+C stops the foreground server.")
	}
	req, e := w.pending(name)
	if e != nil {
		return e
	}
	if e = w.reviewRequest(name, req); e != nil {
		return e
	}
	if background {
		return nil
	}
	w.info("Ferry is running. Use ferry init in another terminal for more devices.")
	return <-done
}
