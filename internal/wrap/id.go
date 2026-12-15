package wrap

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"io"
	"time"
)

// idBytes is how many random bytes make an id (16 hex characters).
const idBytes = 8

func newID() string { return idFrom(rand.Reader) }

// idFrom makes an id from r's bytes.
func idFrom(r io.Reader) string {
	b := make([]byte, idBytes)
	if _, err := io.ReadFull(r, b); err != nil {
		// No system randomness (it can't really happen): the clock is unique enough for a mark or log id.
		binary.BigEndian.PutUint64(b, uint64(time.Now().UnixNano()))
	}
	return hex.EncodeToString(b)
}
