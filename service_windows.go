package main

import (
	"context"
	"errors"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"os"
	"path/filepath"
)

const serviceName = "Ferry"

type windowsHandler struct{ home string }

func (h windowsHandler) Execute(_ []string, in <-chan svc.ChangeRequest, out chan<- svc.Status) (bool, uint32) {
	out <- svc.Status{State: svc.StartPending}
	a, e := openApp(h.home)
	if e != nil {
		return false, 1
	}
	defer a.close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.serve(ctx, nil, true) }()
	out <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case c := <-in:
			switch c.Cmd {
			case svc.Interrogate:
				out <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				out <- svc.Status{State: svc.StopPending}
				cancel()
			}
		case err := <-done:
			if err != nil {
				return false, 3
			}
			return false, 0
		}
	}
}
func service(home string, argv []string) error {
	if len(argv) == 2 && argv[0] == "dispatch" {
		return svc.Run(serviceName, windowsHandler{argv[1]})
	}
	if len(argv) != 1 {
		return errors.New("service install | start | stop | uninstall")
	}
	m, e := mgr.Connect()
	if e != nil {
		return e
	}
	defer m.Disconnect()
	if argv[0] == "install" {
		bin, e := os.Executable()
		if e != nil {
			return e
		}
		full, e := filepath.Abs(home)
		if e != nil {
			return e
		}
		s, e := m.CreateService(serviceName, bin, mgr.Config{DisplayName: "Ferry folder sync", StartType: mgr.StartAutomatic, DelayedAutoStart: true, ServiceStartName: `NT SERVICE\Ferry`}, "service", "dispatch", full)
		if e != nil {
			return e
		}
		return s.Close()
	}
	s, e := m.OpenService(serviceName)
	if e != nil {
		return e
	}
	defer s.Close()
	switch argv[0] {
	case "start":
		return s.Start()
	case "stop":
		_, e = s.Control(svc.Stop)
		return e
	case "uninstall":
		return s.Delete()
	}
	return errors.New("unknown operation")
}

// Windows services use a separate account and require manual ACL setup.
func (w *wizard) offerService() (bool, error) {
	w.info("Use ferry help service for Windows service account permissions.")
	return false, nil
}

func ensureService(home string) error {
	return errors.New("use ferry help service for Windows service account setup")
}
