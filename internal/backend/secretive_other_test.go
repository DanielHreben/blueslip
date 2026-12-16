//go:build !darwin

package backend

import (
	"strings"
	"testing"
)

func TestSecretiveHasNoDefaultSocketHere(t *testing.T) {
	if _, err := Open("secretive", "", "/home/me"); err == nil || !strings.Contains(err.Error(), "only on macOS") {
		t.Fatalf("got %v", err)
	}
}
