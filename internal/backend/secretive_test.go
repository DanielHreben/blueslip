package backend

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// keyringAgent serves an agent holding one generated key per comment, on a socket
// in its own folder, which stands in for Secretive's container. It returns the
// socket and the keys' fingerprints.
func keyringAgent(t *testing.T, comments ...string) ringAgent {
	t.Helper()
	ring := agent.NewKeyring()
	fps := make([]string, 0, len(comments))
	for _, c := range comments {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		if addErr := ring.Add(agent.AddedKey{PrivateKey: priv, Comment: c}); addErr != nil {
			t.Fatal(addErr)
		}
		signer, err := ssh.NewSignerFromKey(priv)
		if err != nil {
			t.Fatal(err)
		}
		fps = append(fps, ssh.FingerprintSHA256(signer.PublicKey()))
	}
	sock := listen(t, func(c net.Conn) {
		_ = agent.ServeAgent(ring, c) //nolint:errcheck // the test's client hangs up when done
	})
	return ringAgent{sock: sock, fps: fps}
}

// ringAgent is a served keyring: its socket and its keys' fingerprints, in order.
type ringAgent struct {
	sock string
	fps  []string
}

// attribution is a Secretive key's Key Attribution, the comment in its public key.
const attribution = "alice@laptop"

func secretiveAt(sock string) Backend { return secretiveKind().New(sock) }

func TestSecretiveNameFromACopyOutside(t *testing.T) {
	sock := keyringAgent(t).sock
	key := newPub(t)
	copied := filepath.Join(t.TempDir(), "work.pub")
	writePub(t, copied, key, attribution)
	got, ok := secretiveAt(sock).KeyName(t.Context(), []string{copied})
	if !ok || got != (Key{Name: "work", Fingerprint: ssh.FingerprintSHA256(key)}) {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestSecretiveNameInsideTheContainer(t *testing.T) {
	sock := keyringAgent(t).sock
	key := newPub(t)
	inside := filepath.Join(filepath.Dir(sock), "PublicKeys", "abc123.pub")
	writePub(t, inside, key, attribution)
	got, ok := secretiveAt(sock).KeyName(t.Context(), []string{inside})
	if !ok || got != (Key{Name: attribution, Fingerprint: ssh.FingerprintSHA256(key)}) {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestSecretiveNameInsideTheContainerWithoutComment(t *testing.T) {
	sock := keyringAgent(t).sock
	key := newPub(t)
	inside := filepath.Join(filepath.Dir(sock), "PublicKeys", "abc123.pub")
	writePub(t, inside, key, "")
	got, _ := secretiveAt(sock).KeyName(t.Context(), []string{inside})
	if got != (Key{Name: secretiveFallbackName, Fingerprint: ssh.FingerprintSHA256(key)}) {
		t.Fatalf("got %+v", got)
	}
}

// git writes a key:: signing key to a temporary file whose name means nothing.
func TestSecretiveNameOfGitsTemporaryKeyFile(t *testing.T) {
	sock := keyringAgent(t).sock
	key := newPub(t)
	tmp := filepath.Join(t.TempDir(), ".git_signing_key_tmp2thGyC")
	writePub(t, tmp, key, attribution)
	got, _ := secretiveAt(sock).KeyName(t.Context(), []string{tmp, tmp + ".pub"})
	if got != (Key{Name: attribution, Fingerprint: ssh.FingerprintSHA256(key)}) {
		t.Fatalf("with a comment: got %+v", got)
	}
	writePub(t, tmp, key, "")
	got, _ = secretiveAt(sock).KeyName(t.Context(), []string{tmp, tmp + ".pub"})
	if got != (Key{Name: secretiveFallbackName, Fingerprint: ssh.FingerprintSHA256(key)}) {
		t.Fatalf("without one: got %+v", got)
	}
}

func TestSecretiveNameFallsToTheAgent(t *testing.T) {
	ra := keyringAgent(t, attribution)
	sock, fps := ra.sock, ra.fps
	missing := filepath.Join(t.TempDir(), "id_ecdsa.pub")
	got, ok := secretiveAt(sock).KeyName(t.Context(), []string{missing})
	if !ok || got != (Key{Name: attribution, Fingerprint: fps[0]}) {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestSecretiveNameWithSeveralKeys(t *testing.T) {
	sock := keyringAgent(t, attribution, "alice@desktop").sock
	got, ok := secretiveAt(sock).KeyName(t.Context(), []string{"/nonexistent.pub"})
	if !ok || got != (Key{Name: secretiveFallbackName}) {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestSecretiveNameWithNoKeys(t *testing.T) {
	sock := keyringAgent(t).sock
	if got, _ := secretiveAt(sock).KeyName(t.Context(), nil); got != (Key{Name: secretiveFallbackName}) {
		t.Fatalf("got %+v", got)
	}
}

func TestSecretiveNameOfAKeyWithoutAttribution(t *testing.T) {
	ra := keyringAgent(t, "")
	sock, fps := ra.sock, ra.fps
	got, _ := secretiveAt(sock).KeyName(t.Context(), nil)
	if got != (Key{Name: secretiveFallbackName, Fingerprint: fps[0]}) {
		t.Fatalf("got %+v", got)
	}
}

func TestSecretiveNameWhenAgentIsDown(t *testing.T) {
	start := time.Now()
	got, ok := secretiveAt("/nonexistent/socket.ssh").KeyName(t.Context(), []string{"/nonexistent.pub"})
	if !ok || got != (Key{Name: "a Secretive key"}) {
		t.Fatalf("got %+v, %v", got, ok)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}

func TestKindsIncludeSecretive(t *testing.T) {
	if got := Names(); !slices.Equal(got, []string{"bitwarden", "secretive"}) {
		t.Fatalf("names %v", got)
	}
	b := secretiveAt("/s.sock")
	if b.Name() != "secretive" || b.Socket() != "/s.sock" {
		t.Errorf("got %s at %s", b.Name(), b.Socket())
	}
}

// A socket path that links into the container, as an owner may set up in ~/.ssh, still
// finds the container: a copy beside the link is the owner's and goes by its file name.
func TestSecretiveNameWithALinkedSocket(t *testing.T) {
	sock := keyringAgent(t).sock
	sshDir := t.TempDir()
	link := filepath.Join(sshDir, "secretive.sock")
	if err := os.Symlink(sock, link); err != nil {
		t.Fatal(err)
	}
	key := newPub(t)
	copied := filepath.Join(sshDir, "work.pub")
	writePub(t, copied, key, attribution)
	got, _ := secretiveAt(link).KeyName(t.Context(), []string{copied})
	if got != (Key{Name: "work", Fingerprint: ssh.FingerprintSHA256(key)}) {
		t.Fatalf("got %+v", got)
	}
}
