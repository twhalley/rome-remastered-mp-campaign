// Package overlay shows the helper's status as a small label over the game.
//
// Nothing is injected into the game. On Windows the label is a topmost,
// click-through window of the helper's own. On Linux it is a Wayland
// layer-shell window run by the desktop's QML runtime.
package overlay

import "context"

// Source supplies what the label shows.
type Source struct {
	// Text returns the label as short lines: a headline, then details.
	Text func() string
	// Highlight reports whether the headline should stand out (the player's turn).
	Highlight func() bool
	// FeedURL is the helper's status address, for overlays that fetch it themselves.
	FeedURL string
	// OnlyOverGame hides the label unless the game is the window in front.
	OnlyOverGame bool
}

// Run shows the label until ctx ends. It returns an error straight away if this
// system has no overlay.
func Run(ctx context.Context, src Source) error { return run(ctx, src) }
