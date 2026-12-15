package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// buildBinary builds cmd/blueslip into a temp dir and returns its path.
func buildBinary(t *testing.T) string {
	t.Helper()
	root := repoRoot(t)
	out := filepath.Join(t.TempDir(), "blueslip")
	//nolint:gosec // out is a temp path made by this test
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", out, "./cmd/blueslip")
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
	out := filepath.Join(t.TempDir(), "blueslip-notify")
	//nolint:gosec // out is a temp path made by this test
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", out, "./cmd/blueslip-notify")
	cmd.Dir = repoRoot(t)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, msg)
	}
}
