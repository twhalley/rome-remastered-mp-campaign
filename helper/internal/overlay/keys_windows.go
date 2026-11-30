//go:build windows

package overlay

import (
	"errors"
	"time"
	"unsafe"
)

var pSendInput = user32.NewProc("SendInput")

// Hardware scan codes, which games read more reliably than virtual keys.
var scanCodes = map[gameKey]uint16{keyCtrl: 0x1D, keyShift: 0x2A, keyL: 0x26, keyEnter: 0x1C}

// keyboardInput is INPUT with a KEYBDINPUT inside, laid out for 64-bit Windows.
type keyboardInput struct {
	kind  uint32
	_     uint32
	vk    uint16
	scan  uint16
	flags uint32
	time  uint32
	_     uint32
	extra uintptr
	_     [8]byte
}

// KeysAvailable reports whether key presses can be sent on this system.
func KeysAvailable() bool { return true }

func sendKey(k gameKey, up bool) error {
	const inputKeyboard, flagKeyUp, flagScanCode = 1, 0x2, 0x8
	in := keyboardInput{kind: inputKeyboard, scan: scanCodes[k], flags: flagScanCode}
	if up {
		in.flags |= flagKeyUp
	}
	n, _, _ := pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	if n != 1 {
		return errors.New("Windows refused the key press")
	}
	return nil
}

func pressCombo(mod, key gameKey) error {
	var first error
	for _, s := range []struct {
		k  gameKey
		up bool
	}{{mod, false}, {key, false}, {key, true}, {mod, true}} {
		// Keep going after an error so that no key is left held down.
		if err := sendKey(s.k, s.up); err != nil && first == nil {
			first = err
		}
		time.Sleep(120 * time.Millisecond)
	}
	return first
}
