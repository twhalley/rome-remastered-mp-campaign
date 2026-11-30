// Package client is the player's side of the save relay: it watches the game's
// saves folder, uploads the end-of-turn autosave when the player finishes, and
// downloads the save when it is this player's turn.
package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/relay"
)

// EndOfTurnAutosave returns the pattern for the autosave the game writes when
// the given faction's player presses End Turn, e.g.
// "save_Autosave   Gaul   Turn 3 End.sav". Only that player's own autosave is
// a finished turn: pressing End Turn during someone else's turn writes theirs.
// The words are the English game's; other languages need their own pattern.
func EndOfTurnAutosave(faction string) string {
	return `^save_Autosave\s+` + regexp.QuoteMeta(relay.AutosaveNames[faction]) + `\s+Turn \d+ End\.sav$`
}

// ReceivedPrefix is put on a downloaded save so it stands out in the load list.
const ReceivedPrefix = "save_MP "

// Config describes one player's helper.
type Config struct {
	Relay   string // base URL of the relay
	Room    string // room code
	Me      string // this player's faction id, e.g. "gauls"
	Name    string // this player's name, shown to the others (optional)
	Player  string // this install's private token: stops others taking the same faction
	HUDFile string // if set, a plain-text status kept up to date for an in-game overlay
	// LabelVisible, if set, says whether the on-screen label should show now.
	LabelVisible func() bool
	SavesDir     string         // the game's saves folder
	Pattern      *regexp.Regexp // which files count as an end-of-turn save
	Poll         time.Duration  // how often to look at the saves folder
	HTTP         *http.Client
	Log          func(format string, args ...any)
	// OnMyTurn is called when a save for this player has been written to disk.
	OnMyTurn func(st relay.State, path string)
	// PlayersFile, if set, is kept up to date with the room's players until the
	// campaign starts. The host sets it to the mod's players file so that a new
	// campaign begins with the human factions already chosen.
	PlayersFile string
	// GameRunning, if set, says whether this player's game is open. It is passed
	// on to the room so the others can see who is at the keyboard.
	GameRunning func() bool
	// LocalFile, if set, is the mod's file naming the faction played on this
	// machine. Writing it switches the mod to its no-questions mode; it is put
	// back as shipped when the helper stops.
	LocalFile string
	// Keys, if set together with LocalFile, lets the helper load each received
	// save and move the campaign on to this player's turn by itself.
	Keys Keys
}

// Keys presses the game's own shortcuts.
type Keys interface {
	Focused() bool  // the game is the window in front
	Load() error    // quick load (Ctrl+L)
	EndTurn() error // end turn (Shift+Enter)
}

// LocalFileName is the script fragment the mod includes on every start and load.
const LocalFileName = "mpc_local.txt"

// QuickSaveName is the save the game's quick-load shortcut opens.
const QuickSaveName = "save_Quicksave.sav"

// LocalScript returns the fragment that tells the mod which faction is played
// on this machine. An empty faction gives the file as shipped.
func LocalScript(me string) string {
	if me == "" {
		return "; Rewritten by mpc-helper while it runs. As shipped it sets nothing.\r\n"
	}
	return "; Written by mpc-helper: the faction played on this machine.\r\n" +
		"\tset_counter mpc_auto 1\r\n\tset_counter mpc_l_" + me + " 1\r\n"
}

func writeFile(path, text string) error {
	tmp := path + ".part"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Auto reports whether the helper loads saves by itself.
func (c *Client) Auto() bool { return c.cfg.LocalFile != "" && c.cfg.Keys != nil }

func (c *Client) setActivity(text string) {
	c.statusMu.Lock()
	c.activity = text
	c.statusMu.Unlock()
	c.writeHUD()
}

// autosaveSince reports whether the game has written an end-of-turn autosave
// after t: the sign that an End Turn was accepted.
func (c *Client) autosaveSince(t time.Time) bool {
	entries, _ := os.ReadDir(c.cfg.SavesDir)
	for _, e := range entries {
		n := e.Name()
		if !strings.HasPrefix(n, "save_Autosave") || !strings.HasSuffix(n, "End.sav") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().After(t) {
			return true
		}
	}
	return false
}

// AutoLoad puts a received save where quick load finds it, loads it and ends
// the previous player's turn, so the game runs on to this player's own turn.
// Keys are only pressed while the game is the window in front. every is the
// pause between attempts and limit how long to keep trying.
func (c *Client) AutoLoad(ctx context.Context, path string, every, limit time.Duration) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// The stamp is taken before the copy: the autosave that proves End Turn
	// worked can only be written after it.
	start := time.Now().Add(-time.Second)
	if err := writeFile(filepath.Join(c.cfg.SavesDir, QuickSaveName), string(data)); err != nil {
		return err
	}
	wait := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	deadline := time.Now().Add(limit)
	c.setActivity("Loading your turn. Keep the game in front.")
	told := false
	for !c.cfg.Keys.Focused() {
		if !told {
			told = true
			c.cfg.Log("Your turn is ready: bring the game to the front and it loads by itself.")
			c.setActivity("Bring the game to the front: your turn loads by itself.")
		}
		if time.Now().After(deadline) || !wait(every/4) {
			c.setActivity("")
			return errors.New("the game was not in front; load the quick save yourself (Ctrl+L), then press End Turn")
		}
	}
	if err := c.cfg.Keys.Load(); err != nil {
		c.setActivity("")
		return err
	}
	c.setActivity("Loading your turn. The other factions move first.")
	for time.Now().Before(deadline) {
		if !wait(every) {
			return ctx.Err()
		}
		if c.autosaveSince(start) {
			c.setActivity("Play your turn, then press End Turn.")
			return nil
		}
		if c.cfg.Keys.Focused() {
			if err := c.cfg.Keys.EndTurn(); err != nil {
				c.setActivity("")
				return err
			}
		}
	}
	c.setActivity("")
	return errors.New("the game did not move on; press End Turn yourself")
}

// PlayersFileName is the script fragment the mod includes at campaign start.
const PlayersFileName = "mpc_players.txt"

// PlayersScript returns the fragment that marks the given factions as human.
// It only acts on a campaign that has not been set up yet.
func PlayersScript(humans []string) string {
	var b strings.Builder
	b.WriteString("; Written by mpc-helper: the human factions for the next new Multiplayer Campaign.\r\n")
	if len(humans) < 2 {
		b.WriteString("; Fewer than two players have joined, so the game will ask instead.\r\n")
		return b.String()
	}
	b.WriteString("\tif I_CompareCounter mpc_ready = 0\r\n")
	for _, f := range humans {
		b.WriteString("\t\tset_counter mpc_h_" + f + " 1\r\n")
	}
	// Only persistent counters: the game does not let an included file see the others.
	b.WriteString("\t\tset_counter mpc_ready 1\r\n\tend_if\r\n")
	return b.String()
}

func writePlayersFile(path string, humans []string) error {
	tmp := path + ".part"
	if err := os.WriteFile(tmp, []byte(PlayersScript(humans)), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Client syncs one saves folder with one room.
type Client struct {
	cfg Config

	// mu guards the fields below: the folder watcher and the relay waiter run
	// in separate goroutines.
	mu       sync.Mutex
	seen     map[string]fileStamp // autosaves already handled, by name
	received map[string]bool      // names of saves downloaded from the relay
	hashes   map[string]bool      // content already uploaded or downloaded
	lastSeq  int

	// What the status page shows; guarded by statusMu.
	statusMu sync.Mutex
	room     relay.State
	lastOK   time.Time
	lastErr  string
	lastHUD  string
	activity string // what the helper is doing for this player's turn, if anything
}

// Status is a snapshot of the helper's view of the room.
type Status struct {
	Relay     string
	Room      relay.State
	Me        string
	LastOK    time.Time // last successful contact with the relay
	LastError string    // empty while the relay is answering
	Auto      bool      // the helper loads saves by itself
	Activity  string    // what it is doing about this player's turn right now
}

// Status returns what the helper currently knows.
func (c *Client) Status() Status {
	c.statusMu.Lock()
	defer c.statusMu.Unlock()
	return Status{Relay: c.cfg.Relay, Room: c.room, Me: c.cfg.Me, LastOK: c.lastOK, LastError: c.lastErr,
		Auto: c.Auto(), Activity: c.activity}
}

// note records the outcome of a relay request for the status page.
func (c *Client) record(st relay.State, err error) {
	c.statusMu.Lock()
	defer c.statusMu.Unlock()
	if err != nil {
		c.lastErr = err.Error()
		return
	}
	c.room, c.lastOK, c.lastErr = st, time.Now(), ""
}

// note records a relay result and refreshes the overlay text.
func (c *Client) note(st relay.State, err error) {
	c.record(st, err)
	c.writeHUD()
}

// writeHUD refreshes the overlay text file if its content has changed.
func (c *Client) writeHUD() {
	if c.cfg.HUDFile == "" {
		return
	}
	text := HUDText(view(c.Status(), time.Now()))
	c.statusMu.Lock()
	same := text == c.lastHUD
	c.lastHUD = text
	c.statusMu.Unlock()
	if same {
		return
	}
	tmp := c.cfg.HUDFile + ".part"
	if os.WriteFile(tmp, []byte(text), 0o644) == nil {
		_ = os.Rename(tmp, c.cfg.HUDFile)
	}
}

type fileStamp struct {
	size  int64
	mtime time.Time
}

// New checks the configuration and returns a client.
func New(cfg Config) (*Client, error) {
	if cfg.Pattern == nil {
		if relay.AutosaveNames[cfg.Me] == "" {
			return nil, fmt.Errorf("unknown faction: %s", cfg.Me)
		}
		cfg.Pattern = regexp.MustCompile(EndOfTurnAutosave(cfg.Me))
	}
	if cfg.Poll == 0 {
		cfg.Poll = time.Second
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 90 * time.Second}
	}
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	if st, err := os.Stat(cfg.SavesDir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("saves folder not found: %s", cfg.SavesDir)
	}
	cfg.Relay = strings.TrimRight(cfg.Relay, "/")
	return &Client{cfg: cfg, seen: map[string]fileStamp{}, received: map[string]bool{}, hashes: map[string]bool{}}, nil
}

// CreateRoom asks the relay for a new room for the given human factions.
func CreateRoom(ctx context.Context, hc *http.Client, relayURL string, humans []string) (relay.State, error) {
	return CreateTitledRoom(ctx, hc, relayURL, humans, "")
}

// CreateTitledRoom is CreateRoom with a name for the campaign.
func CreateTitledRoom(ctx context.Context, hc *http.Client, relayURL string, humans []string, title string) (relay.State, error) {
	body, _ := json.Marshal(map[string]any{"humans": humans, "title": title})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(relayURL, "/")+"/v1/rooms", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return doState(hc, req)
}

func doState(hc *http.Client, req *http.Request) (relay.State, error) {
	var st relay.State
	resp, err := hc.Do(req)
	if err != nil {
		return st, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return st, errors.New("relay: " + e.Error)
	}
	return st, json.Unmarshal(data, &st)
}

func (c *Client) roomURL(suffix string) string {
	return c.cfg.Relay + "/v1/rooms/" + url.PathEscape(c.cfg.Room) + suffix
}

// State fetches the room's current state.
func (c *Client) State(ctx context.Context) (relay.State, error) {
	suffix := ""
	if c.cfg.GameRunning != nil {
		game := "0"
		if c.cfg.GameRunning() {
			game = "1"
		}
		suffix = "?" + url.Values{"me": {c.cfg.Me}, "game": {game}}.Encode()
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.roomURL(suffix), nil)
	st, err := doState(c.cfg.HTTP, req)
	c.note(st, err)
	return st, err
}

// Join registers this player's faction with the room. It is refused only if
// the campaign has already started without that faction.
func (c *Client) Join(ctx context.Context) (relay.State, error) {
	q := url.Values{"faction": {c.cfg.Me}}
	if c.cfg.Name != "" {
		q.Set("name", c.cfg.Name)
	}
	if c.cfg.Player != "" {
		q.Set("player", c.cfg.Player)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.roomURL("/join?"+q.Encode()), nil)
	st, err := doState(c.cfg.HTTP, req)
	c.note(st, err)
	return st, err
}

func (c *Client) post(ctx context.Context, path string, q url.Values) (relay.State, error) {
	q.Set("faction", c.cfg.Me)
	if c.cfg.Player != "" {
		q.Set("player", c.cfg.Player)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.roomURL(path+"?"+q.Encode()), nil)
	st, err := doState(c.cfg.HTTP, req)
	c.note(st, err)
	return st, err
}

// SetReady tells the room whether this player is ready to start.
func (c *Client) SetReady(ctx context.Context, ready bool) (relay.State, error) {
	v := "0"
	if ready {
		v = "1"
	}
	return c.post(ctx, "/ready", url.Values{"ready": {v}})
}

// Leave gives this player's faction back, in a room that has not started.
func (c *Client) Leave(ctx context.Context) (relay.State, error) {
	return c.post(ctx, "/leave", url.Values{})
}

// Me is the faction this client plays.
func (c *Client) Me() string { return c.cfg.Me }

// Baseline joins the room and records the autosaves already in the folder so
// that old ones are not uploaded.
func (c *Client) Baseline(ctx context.Context) (relay.State, error) {
	st, err := c.Join(ctx)
	if err != nil {
		return st, err
	}
	for name, stamp := range c.scan() {
		c.seen[name] = stamp
	}
	return st, nil
}

// Lobby keeps the players file in step with the room until the campaign
// starts. It returns when the room locks or the context ends.
func (c *Client) Lobby(ctx context.Context, every time.Duration) {
	last := "\x00"
	for ctx.Err() == nil {
		st, err := c.State(ctx)
		if err == nil {
			if now := strings.Join(st.Humans, ", "); now != last {
				last = now
				if err := writePlayersFile(c.cfg.PlayersFile, st.Humans); err != nil {
					c.cfg.Log("could not write %s: %v", c.cfg.PlayersFile, err)
				} else {
					c.cfg.Log("players in the room: %s", now)
				}
			}
			if st.Locked {
				return
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
}

func (c *Client) scan() map[string]fileStamp {
	out := map[string]fileStamp{}
	entries, err := os.ReadDir(c.cfg.SavesDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !c.cfg.Pattern.MatchString(e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil {
			out[e.Name()] = fileStamp{info.Size(), info.ModTime()}
		}
	}
	return out
}

// CheckSaves looks for an end-of-turn autosave written since the last look and
// uploads it. A file is only taken once it has stopped changing, so pending
// holds what was seen on the previous call.
func (c *Client) CheckSaves(ctx context.Context, pending map[string]fileStamp) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.scan()
	for name, stamp := range now {
		if c.seen[name] == stamp {
			continue
		}
		if pending[name] != stamp { // new or still being written: look again next time
			pending[name] = stamp
			continue
		}
		delete(pending, name)
		c.seen[name] = stamp

		// The next player re-ends the previous player's turn after loading the
		// save, which rewrites that same autosave. It is not their own turn end.
		if c.received[name] {
			c.cfg.Log("ignoring %s: it is the save you were sent", name)
			continue
		}
		data, err := os.ReadFile(filepath.Join(c.cfg.SavesDir, name))
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		h := hex.EncodeToString(sum[:])
		if c.hashes[h] {
			continue
		}
		st, err := c.upload(ctx, name, data)
		if err != nil {
			delete(c.seen, name) // try again on the next look
			return err
		}
		c.hashes[h] = true
		c.lastSeq = st.Seq
		c.cfg.Log("turn sent (%s, %d KB). Next to play: %s", name, len(data)/1024, PlayerLabel(st, st.Next))
	}
	return nil
}

func (c *Client) upload(ctx context.Context, name string, data []byte) (relay.State, error) {
	q := url.Values{"from": {c.cfg.Me}, "name": {name}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPut, c.roomURL("/save?"+q.Encode()), bytes.NewReader(data))
	st, err := doState(c.cfg.HTTP, req)
	c.note(st, err)
	return st, err
}

// Wait blocks until the room has a newer save (or the relay's timeout passes)
// and handles it. It returns the state it saw.
func (c *Client) Wait(ctx context.Context) (relay.State, error) {
	c.mu.Lock()
	after := c.lastSeq
	c.mu.Unlock()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.roomURL(fmt.Sprintf("/wait?after=%d", after)), nil)
	st, err := doState(c.cfg.HTTP, req)
	if ctx.Err() == nil {
		c.note(st, err)
	}
	if err != nil {
		return st, err
	}
	return st, c.Handle(ctx, st)
}

// Handle acts on a room state: if it holds a save this client has not seen and
// this player is next, the save is downloaded into the saves folder.
func (c *Client) Handle(ctx context.Context, st relay.State) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if st.Seq <= c.lastSeq {
		return nil
	}
	if st.From == c.cfg.Me {
		c.lastSeq = st.Seq
		return nil
	}
	if st.Next != c.cfg.Me {
		c.lastSeq = st.Seq
		c.cfg.Log("%s finished their turn. Waiting for %s.", PlayerLabel(st, st.From), PlayerLabel(st, st.Next))
		return nil
	}
	path, err := c.download(ctx, st)
	if err != nil {
		return err
	}
	c.lastSeq = st.Seq
	if c.cfg.OnMyTurn != nil {
		c.cfg.OnMyTurn(st, path)
	}
	if c.Auto() {
		go func() {
			if err := c.AutoLoad(ctx, path, 3*time.Second, 10*time.Minute); err != nil && ctx.Err() == nil {
				c.cfg.Log("automatic load: %v", err)
			}
		}()
	}
	return nil
}

func (c *Client) download(ctx context.Context, st relay.State) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.roomURL("/save"), nil)
	resp, err := c.cfg.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("relay: could not download the save: " + resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	h := hex.EncodeToString(sum[:])
	if got := resp.Header.Get("X-Mpc-Sha256"); got != "" && got != h {
		return "", errors.New("the downloaded save is damaged (checksum mismatch)")
	}

	// The name comes from another player's machine: keep only its last element.
	base := filepath.Base(strings.ReplaceAll(st.Name, `\`, "/"))
	if !strings.HasPrefix(base, "save_") || !strings.HasSuffix(base, ".sav") {
		return "", errors.New("the relay sent a file that is not named like a save")
	}
	out := filepath.Join(c.cfg.SavesDir, ReceivedPrefix+strings.TrimPrefix(base, "save_"))
	tmp := out + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, out); err != nil {
		return "", err
	}
	c.hashes[h] = true
	c.received[base] = true
	return out, nil
}

// Run syncs until the context ends.
func (c *Client) Run(ctx context.Context) error {
	st, err := c.Baseline(ctx)
	if err != nil {
		return err
	}
	// A save may already be waiting for this player.
	if err := c.Handle(ctx, st); err != nil {
		c.cfg.Log("error: %v", err)
	}

	if c.cfg.PlayersFile != "" {
		go c.Lobby(ctx, 2*time.Second)
	}
	if c.cfg.LocalFile != "" {
		if err := writeFile(c.cfg.LocalFile, LocalScript(c.cfg.Me)); err != nil {
			return err
		}
		// Without the helper the game must ask its questions again.
		defer func() { _ = writeFile(c.cfg.LocalFile, LocalScript("")) }()
	}

	if c.cfg.GameRunning != nil {
		// Tell the room whether the game is open, and learn who else is in.
		go func() {
			for ctx.Err() == nil {
				_, _ = c.State(ctx)
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
				}
			}
		}()
	}

	errs := make(chan error, 1)
	go func() {
		for ctx.Err() == nil {
			if _, err := c.Wait(ctx); err != nil && ctx.Err() == nil {
				c.cfg.Log("relay: %v (retrying)", err)
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
				}
			}
		}
		errs <- ctx.Err()
	}()

	pending := map[string]fileStamp{}
	tick := time.NewTicker(c.cfg.Poll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return <-errs
		case <-tick.C:
			if err := c.CheckSaves(ctx, pending); err != nil && ctx.Err() == nil {
				c.cfg.Log("upload: %v (will retry)", err)
			}
		}
	}
}
