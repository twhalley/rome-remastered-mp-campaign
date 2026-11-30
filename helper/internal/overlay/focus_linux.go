//go:build linux

package overlay

import (
	"os"
	"os/exec"
	"path/filepath"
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

// GameRunning reports whether a copy of the game that uses savesDir is open.
// Each copy keeps its saves under its own data folder (XDG_DATA_HOME), which
// is how two copies on one machine are told apart.
func GameRunning(savesDir string) bool {
	procs, _ := filepath.Glob("/proc/[0-9]*/comm")
	for _, comm := range procs {
		name, err := os.ReadFile(comm)
		if err != nil || strings.TrimSpace(string(name)) != "Rome" {
			continue
		}
		env, err := os.ReadFile(filepath.Join(filepath.Dir(comm), "environ"))
		if err != nil {
			return true // someone else's process: cannot tell, assume ours
		}
		data := ""
		for _, kv := range strings.Split(string(env), "\x00") {
			if v, ok := strings.CutPrefix(kv, "XDG_DATA_HOME="); ok {
				data = v
			}
		}
		if data == "" {
			home, _ := os.UserHomeDir()
			data = filepath.Join(home, ".local/share")
		}
		if savesDir == "" || strings.HasPrefix(filepath.Clean(savesDir), filepath.Clean(data)+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
