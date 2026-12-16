// Package wrap is the two wrappers: ssh and git's SSH signing.
package wrap

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	Self     string       // this binary's resolved path
	Invoked  string       // the path it was run by, unresolved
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
		Cfg: cfg, Paths: paths, Proc: procinfo.New(),
		Now: time.Now, Stderr: os.Stderr, Getenv: os.Getenv, Version: version, PPID: os.Getppid(),
	}
	errs = append(errs, e.locate(os.Executable, os.Getwd)...)
	st, storeErr := store.Open(store.Default, store.Options{Reasons: paths.Reasons, Log: paths.Log})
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
	n, notifyErr := openNotifier(cfg.Notifier, e.notifyOptions())
	keep(notifyErr)
	e.Notifier = n
	e.CfgErr = errors.Join(errs...)
	return e
}

// notifyOptions tells notifiers about this install. A notice shows the log by
// running blueslip through the link install made, when it leads here, so it
// keeps working after an upgrade moves the binary.
func (e *Env) notifyOptions() notify.Options {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "/"
	}
	blueslip := e.Self
	if link := filepath.Join(home, ".local", "bin", "blueslip"); sameFile(link, e.Self) {
		blueslip = link
	}
	return notify.Options{Home: home, Self: e.Self, Blueslip: blueslip, Version: e.Version}
}

// openNotifier opens the named notifier, or none when it can't.
func openNotifier(name string, o notify.Options) (notify.Notifier, error) {
	n, err := notify.Open(name, o)
	if err != nil {
		return notify.None{}, err //nolint:wrapcheck // the error already names the notifier, and it joins CfgErr as it is
	}
	return n, nil
}

func sameFile(a, b string) bool {
	fa, err1 := os.Stat(a) //nolint:gosec // G703: only compares two of the owner's own paths
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// locate fills in this binary's path (from executable) and the working folder
// (from getwd), returning what went wrong.
func (e *Env) locate(executable, getwd func() (string, error)) []error {
	var errs []error
	if self, err := executable(); err == nil {
		if resolved, evalErr := filepath.EvalSymlinks(self); evalErr == nil {
			self = resolved // LocalCommand must call "blueslip", not the ssh link
		}
		e.Self = self
		e.Invoked = invokedPath(os.Args[0], self)
	} else {
		errs = append(errs, err)
	}
	if wd, err := getwd(); err == nil {
		e.Wd = wd
	} else {
		errs = append(errs, err)
	}
	return errs
}

// openBackends opens the configured key agents, returning the ones it could open.
// With no list, it's every supported agent at its default socket (decision 0045).
func openBackends(agents []config.KeyAgent) ([]backend.Backend, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("can't find the home folder: %w", err)
	}
	if agents == nil {
		return backend.OpenDefaults(home), nil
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

// invokedPath is the path the owner ran this binary by, before links are
// followed: arg0 itself when it names a path, else where PATH finds it. When
// neither leads here, it's self.
func invokedPath(arg0, self string) string {
	p := arg0
	if !strings.Contains(arg0, "/") {
		found, err := exec.LookPath(arg0)
		if err != nil {
			return self
		}
		p = found
	}
	if abs, err := filepath.Abs(p); err == nil && sameFile(abs, self) {
		return abs
	}
	return self
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
