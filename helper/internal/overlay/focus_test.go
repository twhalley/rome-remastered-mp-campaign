package overlay

import "testing"

func TestIsGameTitle(t *testing.T) {
	for title, want := range map[string]bool{
		"Total War: ROME REMASTERED\n":                       true,
		"WM_NAME(STRING) = \"Total War: ROME REMASTERED\"\n": true,
		"Total War: ROME REMASTERED Options":                 false,
		"claude — Konsole":                                   false,
		"":                                                   false,
	} {
		if got := isGameTitle(title); got != want {
			t.Errorf("isGameTitle(%q) = %v, want %v", title, got, want)
		}
	}
}
