// Package wrap is the two wrappers: ssh and git's SSH signing.
package wrap

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/DanielHreben/blueslip/internal/backend"
	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/notify"
	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/runner"
	"github.com/DanielHreben/blueslip/internal/store"
)

// Env is everything a wrapper needs; tests swap in fakes.
type Env struct {
	Cfg      config.Config
	CfgErr   error // a setup fault found while building the Env
	Paths    config.Paths
	Store    store.Store
	Backends []backend.Backend // the guarded key agents
	Notifier notify.Notifier
	Proc     procinfo.Info
	Now      func() time.Time
	Stderr   io.Writer
	Getenv   func(string) string
	Version  string
	Self     string       // this binary's path
	Wd       string       // the working folder
	PPID     int          // the caller's pid
	Stdio    runner.Stdio // for the real program
	Env      []string     // the real program's environment (nil: this process's)
}

// noneValue is the config and ssh word for "no agent", "no notifier" and "no control path".
const noneValue = "none"

// marksDirPerm is the mode of the folder holding mark files.
const marksDirPerm os.FileMode = 0o700

// NewEnv builds the real Env. Failures become CfgErr, never a panic.
func NewEnv(version string) Env {
	paths := config.DefaultPaths()
	var errs []error
	keep := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	cfg, cfgErr := config.Load(paths.Config)
	keep(cfgErr)
	e := Env{
		Cfg: cfg, Paths: paths, Notifier: notifierFor(cfg.Notifier, paths.Log), Proc: procinfo.New(),
		Now: time.Now, Stderr: os.Stderr, Getenv: os.Getenv, Version: version, PPID: os.Getppid(),
	}
	st, storeErr := store.NewFiles(paths.Reasons, paths.Log)
	keep(storeErr)
	if storeErr == nil {
		e.Store = st
	}
	if mkErr := os.MkdirAll(paths.Marks, marksDirPerm); mkErr != nil {
		keep(fmt.Errorf("can't create %s: %w", paths.Marks, mkErr))
	}
	backends, backendErr := openBackends(cfg.KeyAgents)
	keep(backendErr)
	e.Backends = backends
	errs = append(errs, e.locate()...)
	e.CfgErr = errors.Join(errs...)
	return e
}

// openBackends opens the configured key agents, returning the ones it could open.
func openBackends(agents []config.KeyAgent) ([]backend.Backend, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("can't find the home folder: %w", err)
	}
	var (
		out  []backend.Backend
		errs []error
	)
	for _, a := range agents {
		b, err := backend.Open(a.Backend, a.Socket, home)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, b)
	}
	return out, errors.Join(errs...)
}

// guardedAgent is the guarded key agent at socket, or nil.
func (e *Env) guardedAgent(socket string) backend.Backend {
	for _, b := range e.Backends {
		if b.Owns(socket) {
			return b
		}
	}
	return nil
}

// notifierFor picks the notifier the config names: the BlueSlip app's if it's
// installed, else the plain macOS one.
func notifierFor(name, logPath string) notify.Notifier {
	switch name {
	case noneValue:
		return notify.NewNone()
	case "macos":
		home, err := os.UserHomeDir()
		if err != nil {
			return notify.NewMacOS()
		}
		app := filepath.Join(home, "Applications", "BlueSlip.app")
		if fileExists(filepath.Join(app, "Contents", "MacOS", "blueslip-notify")) {
			return notify.NewApp(app, logPath)
		}
		return notify.NewMacOS()
	default:
		return notify.NewMacOS()
	}
}

// locate fills in this binary's path and the working folder, returning what went wrong.
func (e *Env) locate() []error {
	var errs []error
	if self, err := os.Executable(); err == nil {
		if resolved, evalErr := filepath.EvalSymlinks(self); evalErr == nil {
			self = resolved // LocalCommand must call "blueslip", not the ssh link
		}
		e.Self = self
	} else {
		errs = append(errs, err)
	}
	if wd, err := os.Getwd(); err == nil {
		e.Wd = wd
	} else {
		errs = append(errs, err)
	}
	return errs
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
