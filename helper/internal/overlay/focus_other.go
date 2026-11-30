//go:build !windows && !linux

package overlay

// GameFocused is not known on this system.
func GameFocused() bool { return true }

// GameRunning is not known on this system.
func GameRunning(string) bool { return true }
