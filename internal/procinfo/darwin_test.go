//go:build darwin

package procinfo

import (
	"os"
	"testing"
)

func TestAncestorsSelf(t *testing.T) {
	anc, err := New().Ancestors(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if len(anc) < 2 {
		t.Fatalf("too few ancestors: %+v", anc)
	}
	if anc[0].PID != os.Getpid() || anc[0].Name == "" {
		t.Errorf("first = %+v", anc[0])
	}
	if anc[len(anc)-1].PID != 1 {
		t.Errorf("last = %+v, want pid 1", anc[len(anc)-1])
	}
	if len(anc[0].Args) == 0 {
		t.Errorf("no args for self")
	}
}
