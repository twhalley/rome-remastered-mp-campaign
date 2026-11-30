package overlay

// GameKeys presses the game's own shortcuts. The game must be the window in
// front: the keys go to whatever has the keyboard.
type GameKeys struct{}

// Focused reports whether the game is the window in front.
func (GameKeys) Focused() bool { return GameFocused() }

// Load presses quick load (Ctrl+L).
func (GameKeys) Load() error { return pressCombo(keyCtrl, keyL) }

// EndTurn presses end turn (Shift+Enter).
func (GameKeys) EndTurn() error { return pressCombo(keyShift, keyEnter) }

type gameKey int

const (
	keyCtrl gameKey = iota
	keyShift
	keyL
	keyEnter
)
