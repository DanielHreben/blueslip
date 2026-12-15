package wrap

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"time"
)

// idBytes is how many random bytes make an id (16 hex characters).
const idBytes = 8

func newID() string {
	b := make([]byte, idBytes)
	if _, err := rand.Read(b); err != nil {
		// No system randomness (it can't really happen): the clock is unique enough for a mark or log id.
		binary.BigEndian.PutUint64(b, uint64(time.Now().UnixNano()))
	}
	return hex.EncodeToString(b)
}
