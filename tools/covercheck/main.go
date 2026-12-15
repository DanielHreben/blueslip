// Command covercheck fails unless every function the unit tests measure is
// fully covered, apart from those listed in the exclusion file, each with
// its reason. It also fails on exclusions that no longer apply, so the list
// stays honest.
//
//	go run ./tools/covercheck -func <(go tool cover -func=cover.out) -exclude coverage-exclude.txt
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

const modulePrefix = "github.com/DanielHreben/blueslip/"

// gap is a function the tests don't fully cover.
type gap struct {
	file, fn, pct string
}

func main() {
	funcs := flag.String("func", "", "the output of go tool cover -func")
	exclude := flag.String("exclude", "coverage-exclude.txt", "the exclusion list")
	flag.Parse()
	if err := run(*funcs, *exclude, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "covercheck:", err)
		os.Exit(1)
	}
}

func run(funcsPath, excludePath string, out io.Writer) error {
	gaps, err := readGaps(funcsPath)
	if err != nil {
		return err
	}
	excluded, err := readExclusions(excludePath)
	if err != nil {
		return err
	}
	failed := compare(gaps, excluded, excludePath)
	slices.Sort(failed)
	if len(failed) > 0 {
		if _, err := fmt.Fprintln(out, strings.Join(failed, "\n")); err != nil {
			return fmt.Errorf("write: %w", err)
		}
		return fmt.Errorf("%d functions short of 100%% coverage or wrongly excluded", len(failed))
	}
	if _, err := fmt.Fprintln(out, "covercheck: every function is covered or excluded with a reason"); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

// compare lists the gaps not excluded, and the exclusions of functions that are fully covered.
func compare(gaps []gap, excluded map[string]bool, excludePath string) []string {
	var failed []string
	for _, g := range gaps {
		if excluded[g.file] || excluded[g.file+":"+g.fn] {
			delete(excluded, g.file+":"+g.fn)
			continue
		}
		failed = append(failed, fmt.Sprintf("%s:%s %s", g.file, g.fn, g.pct))
	}
	for e := range excluded {
		if strings.Contains(e, ":") { // a whole file may be fully covered by chance; a function means a stale entry
			failed = append(failed, e+" is excluded but fully covered: remove it from "+excludePath)
		}
	}
	return failed
}

// readGaps lists the functions under 100% in go tool cover -func's output.
func readGaps(path string) ([]gap, error) {
	f, err := os.Open(path) //nolint:gosec // G304: the file named on the command line
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close() //nolint:errcheck // read-only
	var gaps []gap
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 3 || fields[0] == "total:" || fields[2] == "100.0%" {
			continue
		}
		file, _, _ := strings.Cut(strings.TrimPrefix(fields[0], modulePrefix), ":")
		gaps = append(gaps, gap{file: file, fn: fields[1], pct: fields[2]})
	}
	return gaps, sc.Err() //nolint:wrapcheck // a read error names itself
}

// readExclusions reads "<file>[:<func>]" entries. Each must follow a
// comment giving the reason.
func readExclusions(path string) (map[string]bool, error) {
	f, err := os.Open(path) //nolint:gosec // G304: the file named on the command line
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close() //nolint:errcheck // read-only
	out := map[string]bool{}
	reason := false
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "":
			reason = false
		case strings.HasPrefix(line, "#"):
			reason = true
		case !reason:
			return nil, fmt.Errorf("%s:%d: %s has no reason: put a # comment above it", path, n, line)
		default:
			out[line] = true
		}
	}
	return out, sc.Err() //nolint:wrapcheck // a read error names itself
}
