package overlay

import "strings"

// isGameTitle recognises the game's main window, and not its launcher
// ("Total War: ROME REMASTERED Options").
func isGameTitle(title string) bool {
	t := strings.TrimSpace(strings.Trim(strings.TrimSpace(title), `"`))
	if i := strings.Index(t, `= "`); i >= 0 { // xprop prints WM_NAME(STRING) = "..."
		t = strings.Trim(t[i+3:], `"`)
	}
	return strings.Contains(t, "ROME REMASTERED") && !strings.HasSuffix(t, "Options")
}
