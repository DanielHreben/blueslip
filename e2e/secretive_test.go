package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/DanielHreben/blueslip/internal/testagent"
)

// The test agent's public key file sits next to its socket, as a Secretive key's file
// sits in Secretive's container: it goes by its comment, the key's attribution.
func TestE2ESignWithSecretiveKeyInItsContainer(t *testing.T) {
	w := setupAs(t, testagent.Approve, "mode = \"enforce\"\n", "secretive")
	w.putReason(t)
	if res := w.sign(t); res.code != 0 {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	m := w.lastLog(t)
	if m["outcome"] != "approved" || m["backend"] != "secretive" || m["key"] != "test-key" {
		t.Errorf("log %v", m)
	}
}

// A copy in ~/.ssh goes by the name its owner gave the file.
func TestE2ESignWithSecretiveKeyCopied(t *testing.T) {
	w := setupAs(t, testagent.Approve, "mode = \"enforce\"\n", "secretive")
	pub, err := os.ReadFile(w.agent.PubFile)
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(w.home, ".ssh", "work.pub")
	mustMkdirAll(t, filepath.Dir(copied))
	mustWriteFile(t, copied, pub)
	w.putReason(t)
	if res := w.signWith(t, copied); res.code != 0 {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	if m := w.lastLog(t); m["key"] != "work" || m["fingerprint"] == "" {
		t.Errorf("log %v", m)
	}
}
