//go:build linux

package overlay

import (
	"context"
	_ "embed"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

//go:embed mpc-overlay.qml
var qml []byte

// run starts the desktop's QML runtime with the embedded label. It needs a
// Wayland desktop with layer shell (KDE Plasma 6, Sway, Hyprland) and the
// layer-shell-qt QML module.
func run(ctx context.Context, src Source) error {
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("the on-screen label needs a Wayland desktop")
	}
	bin := ""
	for _, name := range []string{"qml6", "qml"} {
		if p, err := exec.LookPath(name); err == nil {
			bin = p
			break
		}
	}
	if bin == "" {
		return errors.New("the on-screen label needs the Qt 6 QML runtime (qml6)")
	}
	dir, err := os.MkdirTemp("", "mpc-overlay-")
	if err != nil {
		return err
	}
	file := filepath.Join(dir, "mpc-overlay.qml")
	if err := os.WriteFile(file, qml, 0o600); err != nil {
		os.RemoveAll(dir)
		return err
	}
	cmd := exec.CommandContext(ctx, bin, file, "--", src.FeedURL)
	cmd.Env = append(os.Environ(), "QT_QPA_PLATFORM=wayland")
	// Take the label down with the helper, however the helper ends.
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	if err := cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return err
	}
	go func() {
		_ = cmd.Wait()
		os.RemoveAll(dir)
	}()
	return nil
}
