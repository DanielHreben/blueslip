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
	Backend  backend.Backend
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

// NewEnv builds the real Env. Failures become CfgErr, never a panic.
func NewEnv(version string) Env {
	paths := config.DefaultPaths()
	cfg, err := config.Load(paths.Config)
	var errs []error
	if err != nil {
		errs = append(errs, err)
	}
	e := Env{
		Cfg: cfg, Paths: paths, Notifier: notify.NewMacOS(), Proc: procinfo.New(),
		Now: time.Now, Stderr: os.Stderr, Getenv: os.Getenv, Version: version, PPID: os.Getppid(),
	}
	switch cfg.Notifier {
	case "none":
		e.Notifier = notify.NewNone()
	case "macos":
		home, _ := os.UserHomeDir()
		if app := filepath.Join(home, "Applications", "BlueSlip.app"); fileExists(filepath.Join(app, "Contents", "MacOS", "blueslip-notify")) {
			e.Notifier = notify.NewApp(app, paths.Log)
		}
	}
	if st, err := store.NewFiles(paths.Reasons, paths.Log); err != nil {
		errs = append(errs, err)
	} else {
		e.Store = st
	}
	if err := os.MkdirAll(paths.Marks, 0o700); err != nil {
		errs = append(errs, fmt.Errorf("can't create %s: %w", paths.Marks, err))
	}
	switch cfg.Backend {
	case "bitwarden":
		e.Backend = backend.NewBitwarden(cfg.BitwardenSocket)
	default:
		errs = append(errs, fmt.Errorf("unknown back-end %q (only bitwarden for now)", cfg.Backend))
		e.Backend = backend.NewBitwarden(cfg.BitwardenSocket)
	}
	if self, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(self); err == nil {
			self = real // LocalCommand must call "blueslip", not the ssh link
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
	e.CfgErr = errors.Join(errs...)
	return e
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
