// Package lobby is the helper's front page: host or join a campaign, pick a
// faction, say you are ready, and come back to a campaign later.
//
// It runs one campaign at a time and remembers the others in a small file.
package lobby

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/client"
	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/relay"
)

// Campaign is one room this player has hosted or joined.
type Campaign struct {
	Relay string    `json:"relay"`
	Room  string    `json:"room"`
	Me    string    `json:"me"`
	Name  string    `json:"name"`
	Title string    `json:"title,omitempty"`
	Host  bool      `json:"host,omitempty"`
	Last  time.Time `json:"last"`
	// A summary from the last time it was open, for the list.
	Players string `json:"players,omitempty"`
	State   string `json:"state,omitempty"`
}

type store struct {
	Player    string     `json:"player"` // this install's private token
	Campaigns []Campaign `json:"campaigns"`
}

// Options are fixed for the life of the helper.
type Options struct {
	StorePath    string // where campaigns are remembered
	SavesDir     string
	ModDir       string // the mod's campaign folder, or "" if not found
	HUDFile      string
	Keys         client.Keys // nil: saves are not loaded automatically
	Pattern      *regexp.Regexp
	HTTP         *http.Client
	Log          func(format string, args ...any)
	Notify       func(title, body string)
	LabelVisible func() bool
	GameRunning  func() bool
	DefaultRelay string
	DefaultName  string
}

type running struct {
	camp   Campaign
	c      *client.Client
	cancel context.CancelFunc
	done   chan struct{}
}

// Manager owns the current campaign and the list of remembered ones.
type Manager struct {
	opt   Options
	token string // guards the page's forms against other web pages

	mu      sync.Mutex
	st      store
	cur     *running
	lastErr string
}

// New loads the remembered campaigns.
func New(opt Options) (*Manager, error) {
	if opt.Log == nil {
		opt.Log = func(string, ...any) {}
	}
	if opt.Notify == nil {
		opt.Notify = func(string, string) {}
	}
	if opt.HTTP == nil {
		opt.HTTP = &http.Client{Timeout: 90 * time.Second}
	}
	m := &Manager{opt: opt, token: randomHex(16)}
	if data, err := os.ReadFile(opt.StorePath); err == nil {
		_ = json.Unmarshal(data, &m.st)
	}
	if m.st.Player == "" {
		m.st.Player = randomHex(16)
		m.save()
	}
	return m, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// save writes the store; the caller holds mu or is the constructor.
func (m *Manager) save() {
	if m.opt.StorePath == "" {
		return
	}
	if os.MkdirAll(filepath.Dir(m.opt.StorePath), 0o700) != nil {
		return
	}
	data, _ := json.MarshalIndent(m.st, "", "\t")
	tmp := m.opt.StorePath + ".part"
	// Room codes and the player token are the only credentials: keep it private.
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, m.opt.StorePath)
	}
}

// remember puts a campaign at the front of the list; the caller holds mu.
func (m *Manager) remember(c Campaign) {
	keep := []Campaign{c}
	for _, o := range m.st.Campaigns {
		if o.Room != c.Room || o.Relay != c.Relay {
			keep = append(keep, o)
		}
	}
	m.st.Campaigns = keep
	m.save()
}

// Campaigns lists the remembered campaigns, most recent first.
func (m *Manager) Campaigns() []Campaign {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := slices.Clone(m.st.Campaigns)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	return out
}

// Current returns the open campaign's client, or nil.
func (m *Manager) Current() *client.Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur == nil {
		return nil
	}
	return m.cur.c
}

// HUD is the on-screen label's text and whether it is this player's turn.
func (m *Manager) HUD() (string, bool) {
	if c := m.Current(); c != nil {
		return c.HUD()
	}
	return "No campaign open\nOpen the helper's page to host, join or resume one.\n", false
}

// Close stops the open campaign without leaving its room.
func (m *Manager) Close() {
	m.mu.Lock()
	cur := m.cur
	m.cur = nil
	if cur != nil {
		m.snapshot(cur)
	}
	m.mu.Unlock()
	if cur != nil {
		cur.cancel()
		<-cur.done
	}
}

// snapshot stores a summary of a campaign for the list; the caller holds mu.
func (m *Manager) snapshot(r *running) {
	v := r.c.View()
	var names []string
	for _, p := range v.Players {
		names = append(names, p.Label())
	}
	c := r.camp
	c.Last, c.Players, c.State = time.Now(), strings.Join(names, ", "), v.Headline
	if v.Title != "" {
		c.Title = v.Title
	}
	m.remember(c)
}

func cleanRelay(s string) (string, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if s == "" {
		return "", errors.New("enter the relay address")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("the relay address should look like http://host:8643")
	}
	return s, nil
}

func checkFaction(f string) error {
	if !slices.Contains(relay.Factions, f) {
		return errors.New("choose a faction")
	}
	return nil
}

// Host opens a new room and enters it.
func (m *Manager) Host(ctx context.Context, relayURL, title, me, name string) error {
	relayURL, err := cleanRelay(relayURL)
	if err != nil {
		return err
	}
	if err := checkFaction(me); err != nil {
		return err
	}
	st, err := client.CreateTitledRoom(ctx, m.opt.HTTP, relayURL, nil, title)
	if err != nil {
		return err
	}
	return m.Open(ctx, Campaign{Relay: relayURL, Room: st.Room, Me: me, Name: name, Title: st.Title, Host: true})
}

// Join enters an existing room.
func (m *Manager) Join(ctx context.Context, relayURL, room, me, name string) error {
	relayURL, err := cleanRelay(relayURL)
	if err != nil {
		return err
	}
	if err := checkFaction(me); err != nil {
		return err
	}
	room = strings.ToUpper(strings.TrimSpace(room))
	if room == "" {
		return errors.New("enter the room code the host gave you")
	}
	return m.Open(ctx, Campaign{Relay: relayURL, Room: room, Me: me, Name: name})
}

// Open closes whatever is open and starts syncing the given campaign. It
// returns an error, and opens nothing, if the room refuses this player.
func (m *Manager) Open(ctx context.Context, camp Campaign) error {
	m.Close()
	cfg := client.Config{
		Relay: camp.Relay, Room: camp.Room, Me: camp.Me, Name: camp.Name, Player: m.st.Player,
		HUDFile: m.opt.HUDFile, SavesDir: m.opt.SavesDir, Pattern: m.opt.Pattern, HTTP: m.opt.HTTP, Log: m.opt.Log,
		LabelVisible: m.opt.LabelVisible, GameRunning: m.opt.GameRunning,
	}
	if m.opt.ModDir != "" {
		if camp.Host {
			cfg.PlayersFile = filepath.Join(m.opt.ModDir, client.PlayersFileName)
		}
		if m.opt.Keys != nil {
			cfg.LocalFile, cfg.Keys = filepath.Join(m.opt.ModDir, client.LocalFileName), m.opt.Keys
		}
	}
	auto := cfg.Keys != nil
	cfg.OnMyTurn = func(st relay.State, path string) {
		from := client.PlayerLabel(st, st.From)
		m.opt.Log("YOUR TURN. %s has finished.", from)
		if auto {
			m.opt.Log("Loading it for you: keep the game in front. (By hand: Ctrl+L, then End Turn.)")
			m.opt.Notify("Your turn", from+" has finished. Your turn loads by itself when the game is in front.")
			return
		}
		name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "save_"), ".sav")
		m.opt.Log("In the game: Load Game (the pause menu has it too), choose \"%s\", answer No, then press End Turn.", name)
		m.opt.Notify("Your turn", from+" has finished. Load \""+name+"\", answer No and press End Turn.")
	}
	c, err := client.New(cfg)
	if err != nil {
		return err
	}
	// Join now, so a refusal (room gone, faction taken) is reported on the page.
	st, err := c.Join(ctx)
	if err != nil {
		return err
	}
	if st.Title != "" {
		camp.Title = st.Title
	}
	camp.Last = time.Now()
	runCtx, cancel := context.WithCancel(context.Background())
	r := &running{camp: camp, c: c, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		if err := c.Run(runCtx); err != nil && runCtx.Err() == nil {
			m.opt.Log("campaign stopped: %v", err)
			m.mu.Lock()
			if m.cur == r {
				m.cur, m.lastErr = nil, err.Error()
			}
			m.mu.Unlock()
		}
	}()
	m.mu.Lock()
	m.cur = r
	m.remember(camp)
	m.mu.Unlock()
	m.opt.Log("Campaign open: room %s as %s.", camp.Room, client.FactionName(camp.Me))
	return nil
}

// ChangeFaction swaps this player's faction in a room that has not started.
func (m *Manager) ChangeFaction(ctx context.Context, to string) error {
	if err := checkFaction(to); err != nil {
		return err
	}
	m.mu.Lock()
	cur := m.cur
	m.mu.Unlock()
	if cur == nil {
		return errors.New("no campaign is open")
	}
	if cur.c.View().Locked {
		return errors.New("the campaign has started; factions are fixed")
	}
	if to == cur.camp.Me {
		return nil
	}
	old := cur.camp
	if _, err := cur.c.Leave(ctx); err != nil {
		return err
	}
	next := old
	next.Me = to
	if err := m.Open(ctx, next); err != nil {
		// Take the old faction back rather than end up outside the room.
		if back := m.Open(ctx, old); back != nil {
			return errors.New(err.Error() + "; and could not rejoin as before: " + back.Error())
		}
		return err
	}
	return nil
}

// Forget removes a campaign from the list.
func (m *Manager) Forget(room string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var keep []Campaign
	for _, c := range m.st.Campaigns {
		if c.Room != room {
			keep = append(keep, c)
		}
	}
	m.st.Campaigns = keep
	m.save()
}

func (m *Manager) find(room string) (Campaign, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.st.Campaigns {
		if c.Room == room {
			return c, true
		}
	}
	return Campaign{}, false
}

// ResumeLatest opens the most recently used campaign, if there is one.
func (m *Manager) ResumeLatest(ctx context.Context) (bool, error) {
	all := m.Campaigns()
	if len(all) == 0 {
		return false, nil
	}
	return true, m.Open(ctx, all[0])
}

func (m *Manager) tokenOK(got string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(m.token)) == 1
}
