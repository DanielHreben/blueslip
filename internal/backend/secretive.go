package backend

import (
	"context"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

const (
	secretiveName = "secretive"
	// secretiveFallbackName names a Secretive key when nothing tells which one it is (decision 0046).
	secretiveFallbackName = "a Secretive key"
)

// secretiveKind is Secretive's agent, which keeps keys in the Secure Enclave and speaks
// the standard protocol (decision 0044).
func secretiveKind() Kind {
	return Kind{
		Name:          secretiveName,
		DefaultSocket: secretiveSocket,
		New:           func(socket string) Backend { return secretive{standard{name: secretiveName, socket: socket}} },
	}
}

// secretive names keys its own way: the comment in a Secretive public key is the key's
// attribution, not the name its owner gave it, which never leaves Secretive.
type secretive struct{ standard }

// KeyName tries, in order (decision 0046): a readable file outside Secretive's container,
// by its file name, since its owner named the copy; a readable file inside it, by its
// comment, since the file name there is an id; the agent, when it holds exactly one key;
// and last, "a Secretive key". It always names the key.
func (s secretive) KeyName(ctx context.Context, files []string) (Key, bool) {
	container := canon(filepath.Dir(s.socket)) + string(filepath.Separator)
	for _, f := range files {
		pub, comment, ok := readPub(f)
		if !ok {
			continue
		}
		name := baseName(f)
		if strings.HasPrefix(canon(f), container) && comment != "" {
			name = comment
		}
		return Key{Name: name, Fingerprint: ssh.FingerprintSHA256(pub)}, true
	}
	return s.fromAgent(ctx), true
}

// fromAgent names the agent's only key by its attribution. With several keys, nothing
// tells which one ssh will offer.
func (s secretive) fromAgent(ctx context.Context) Key {
	keys, err := s.list(ctx)
	if err != nil || len(keys) != 1 {
		return Key{Name: secretiveFallbackName}
	}
	k := Key{Name: keys[0].Comment, Fingerprint: ssh.FingerprintSHA256(keys[0])}
	if k.Name == "" {
		k.Name = secretiveFallbackName
	}
	return k
}
