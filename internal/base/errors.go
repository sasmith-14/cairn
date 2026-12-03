package base

import (
	"errors"
	"fmt"
)

// ErrCorruption is returned (wrapped) whenever stored data fails validation:
// a bad checksum, an impossible length, an unknown record type. Test for it
// with errors.Is. Cairn never returns corrupt data as if it were valid.
var ErrCorruption = errors.New("cairn: corruption")

// CorruptionErrorf returns an error that wraps ErrCorruption with details.
func CorruptionErrorf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrCorruption, fmt.Sprintf(format, args...))
}
