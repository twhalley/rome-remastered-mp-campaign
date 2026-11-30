//go:build !windows && !linux

package overlay

import "errors"

// KeysAvailable reports whether key presses can be sent on this system.
func KeysAvailable() bool { return false }

func pressCombo(gameKey, gameKey) error {
	return errors.New("sending keys is not available on this system")
}
