//go:build linux

package overlay

import (
	"errors"
	"os/exec"
	"time"
)

var xNames = map[gameKey]string{keyCtrl: "Control_L", keyShift: "Shift_L", keyL: "l", keyEnter: "Return"}

// KeysAvailable reports whether key presses can be sent on this system.
func KeysAvailable() bool {
	_, err := exec.LookPath("xdotool")
	return err == nil
}

// pressCombo holds mod and taps key. The game ignores instant presses, so each
// step is held briefly.
func pressCombo(mod, key gameKey) error {
	path, err := exec.LookPath("xdotool")
	if err != nil {
		return errors.New("xdotool is not installed")
	}
	steps := [][]string{{"keydown", xNames[mod]}, {"keydown", xNames[key]}, {"keyup", xNames[key]}, {"keyup", xNames[mod]}}
	var first error
	for _, s := range steps {
		// Keep going after an error so that no key is left held down.
		if err := exec.Command(path, s...).Run(); err != nil && first == nil {
			first = err
		}
		time.Sleep(150 * time.Millisecond)
	}
	return first
}
