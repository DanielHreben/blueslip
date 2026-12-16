package backend

import (
	"cmp"
	"context"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

const (
	secretiveName = "secretive"
	// secretiveFallbackName names a Secretive key when nothing tells which one it is (decision 0046).
	secretiveFallbackName = "a Secretive key"
	// gitTempKeyPrefix starts the name of the file git writes a key:: signing key to.
	gitTempKeyPrefix = ".git_signing_key_tmp"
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

// KeyName tries, in order (decision 0046): a readable file its owner named, by that
// file name, since they named the copy after the key; a readable file they didn't name
// (inside Secretive's container, where the name is an id, or git's temporary file for a
// key:: signing key) by its comment; the agent, when it holds exactly one key; and last,
// "a Secretive key". It always names the key.
func (s secretive) KeyName(ctx context.Context, files []string) (Key, bool) {
	container := filepath.Dir(canon(s.socket)) + string(filepath.Separator) // the link's target's folder
	for _, f := range files {
		pub, comment, ok := readPub(f)
		if !ok {
			continue
		}
		k := Key{Name: baseName(f), Fingerprint: ssh.FingerprintSHA256(pub)}
		if strings.HasPrefix(canon(f), container) || strings.HasPrefix(filepath.Base(f), gitTempKeyPrefix) {
			k.Name = cmp.Or(comment, secretiveFallbackName)
		}
		return k, true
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
	return Key{Name: cmp.Or(keys[0].Comment, secretiveFallbackName), Fingerprint: ssh.FingerprintSHA256(keys[0])}
}
