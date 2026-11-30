//go:build linux

package overlay

import (
	"os/exec"
	"strings"
)

// GameFocused reports whether the game is the window in front. The game is an
// X11 program, so the X tools can name the active window even on Wayland; when
// a native Wayland window is in front they report none. If neither tool is
// installed the answer is always yes, so the label still shows.
func GameFocused() bool {
	if path, err := exec.LookPath("xdotool"); err == nil {
		out, err := exec.Command(path, "getactivewindow", "getwindowname").Output()
		return err == nil && isGameTitle(string(out))
	}
	if path, err := exec.LookPath("xprop"); err == nil {
		out, err := exec.Command(path, "-root", "_NET_ACTIVE_WINDOW").Output()
		if err != nil {
			return false
		}
		i := strings.LastIndex(string(out), "0x")
		if i < 0 {
			return false
		}
		id := strings.TrimSpace(string(out)[i:])
		if id == "0x0" {
			return false
		}
		name, err := exec.Command(path, "-id", id, "WM_NAME").Output()
		return err == nil && isGameTitle(string(name))
	}
	return true
}
