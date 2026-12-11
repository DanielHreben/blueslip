package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// buildBinary builds cmd/blueslip into a temp dir and returns its path.
func buildBinary(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Dir(filepath.Dir(file))
	out := filepath.Join(t.TempDir(), "blueslip")
	cmd := exec.Command("go", "build", "-o", out, "./cmd/blueslip")
	cmd.Dir = root
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("build: %v", err)
	}
	return out
}

func TestMainBuilds(t *testing.T) {
	bin := buildBinary(t)
	if _, err := os.Stat(bin); err != nil {
		t.Fatal(err)
	}
}

func TestNotifierBuilds(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	cmd := exec.Command("go", "build", "-o", filepath.Join(t.TempDir(), "blueslip-notify"), "./cmd/blueslip-notify")
	cmd.Dir = filepath.Dir(filepath.Dir(file))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
}
