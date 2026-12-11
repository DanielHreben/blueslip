//go:build !darwin

package procinfo

type other struct{}

// New returns a stub on platforms without an implementation yet.
func New() Info { return other{} }

func (other) Ancestors(int) ([]Proc, error) { return nil, ErrUnsupported }
func (other) HasTTY() bool                  { return false }
