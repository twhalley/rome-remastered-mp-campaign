// Package relay is the small server that passes a campaign save from the
// player who has just finished a turn to the player who is next.
//
// It keeps one save per room, in memory, and nothing else. A room is reached
// by its code alone, so the code is long and random and should be shared only
// with the players.
package relay

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Factions lists the playable factions of the Imperial Campaign in turn order.
var Factions = []string{
	"romans_julii", "romans_brutii", "romans_scipii", "macedon", "egypt", "seleucid",
	"carthage", "parthia", "pontus", "gauls", "germans", "britons", "armenia", "dacia",
	"greek_cities", "numidia", "scythia", "spain", "thrace",
}

// AutosaveNames gives each faction's name as the English game writes it into
// autosave file names ("save_Autosave   Gaul   Turn 3 End.sav").
var AutosaveNames = map[string]string{
	"romans_julii": "The House of Julii", "romans_brutii": "The House of Brutii", "romans_scipii": "The House of Scipii",
	"macedon": "Macedon", "egypt": "Egypt", "seleucid": "The Seleucid Empire", "carthage": "Carthage",
	"parthia": "Parthia", "pontus": "Pontus", "gauls": "Gaul", "germans": "Germania", "britons": "Britannia",
	"armenia": "Armenia", "dacia": "Dacia", "greek_cities": "The Greek Cities", "numidia": "Numidia",
	"scythia": "Scythia", "spain": "Spain", "thrace": "Thrace",
}

// SortHumans returns the given factions in turn order, or an error if one is
// unknown or repeated. Empty entries are ignored.
func SortHumans(in []string) ([]string, error) {
	want := map[string]bool{}
	for _, f := range in {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if want[f] {
			return nil, errors.New("faction listed twice: " + f)
		}
		want[f] = true
	}
	var out []string
	for _, f := range Factions {
		if want[f] {
			out = append(out, f)
			delete(want, f)
		}
	}
	for f := range want {
		return nil, errors.New("unknown faction: " + f)
	}
	return out, nil
}

// NextHuman returns the human faction that plays after from.
func NextHuman(humans []string, from string) string {
	for i, f := range humans {
		if f == from {
			return humans[(i+1)%len(humans)]
		}
	}
	return ""
}

// State is what a client learns about a room.
type State struct {
	Room    string            `json:"room"`
	Humans  []string          `json:"humans"` // the players' factions, in turn order
	Names   map[string]string `json:"names"`  // faction -> the name its player chose
	Locked  bool              `json:"locked"` // true once the campaign has begun: no new players
	Seq     int               `json:"seq"`    // number of saves accepted so far
	From    string            `json:"from"`   // faction that uploaded the current save
	Next    string            `json:"next"`   // faction that should load it
	Name    string            `json:"name"`   // file name of the save on the uploader's machine
	Size    int               `json:"size"`
	SHA256  string            `json:"sha256"`
	Updated time.Time         `json:"updated"`
	// InGame lists the factions whose helper has lately reported the game open.
	InGame []string `json:"inGame"`
	// Title is the campaign's name, chosen by the host. Ready lists the factions
	// whose players have said they are ready to start.
	Title string   `json:"title"`
	Ready []string `json:"ready"`
}

type room struct {
	state   State
	save    []byte
	changed chan struct{} // closed and replaced on every accepted upload
	touched time.Time
	inGame  map[string]time.Time // faction -> when its helper last reported the game open
	owners  map[string]string    // faction -> the token of the player who took it
	ready   map[string]bool
}

// owns reports whether the request may act for a faction: the faction is free,
// was taken without a token (an older helper), or was taken with this token.
func (rm *room) owns(faction, player string) bool {
	o := rm.owners[faction]
	return o == "" || o == player
}

// presenceTTL is how long a "game is open" report counts for.
const presenceTTL = 30 * time.Second

// snapshot is the room's state with the list of players now in the game.
func (s *Server) snapshot(rm *room) State {
	st := rm.state
	st.InGame, st.Ready = []string{}, []string{}
	for _, f := range st.Humans {
		if rm.ready[f] {
			st.Ready = append(st.Ready, f)
		}
		if t, ok := rm.inGame[f]; ok && s.now().Sub(t) < presenceTTL {
			st.InGame = append(st.InGame, f)
		}
	}
	return st
}

// presence records ?me=FACTION&game=1 (or 0) from a player's helper.
func presence(rm *room, r *http.Request, now time.Time) {
	me := r.URL.Query().Get("me")
	if NextHuman(rm.state.Humans, me) == "" {
		return
	}
	switch r.URL.Query().Get("game") {
	case "1":
		if rm.inGame == nil {
			rm.inGame = map[string]time.Time{}
		}
		rm.inGame[me] = now
	case "0":
		delete(rm.inGame, me)
	}
}

// Options bound what the server will hold.
type Options struct {
	MaxSaveBytes int64         // largest save accepted
	MaxRooms     int           // rooms held at once
	RoomTTL      time.Duration // idle time after which a room is dropped
	WaitTimeout  time.Duration // how long a /wait request is held open
}

// DefaultOptions suit a small public relay. A campaign save is about 1 MB.
func DefaultOptions() Options {
	return Options{MaxSaveBytes: 8 << 20, MaxRooms: 500, RoomTTL: 90 * 24 * time.Hour, WaitTimeout: 25 * time.Second}
}

// Server implements http.Handler.
type Server struct {
	opt   Options
	mu    sync.Mutex
	rooms map[string]*room
	now   func() time.Time
}

// New returns a relay with the given limits.
func New(opt Options) *Server {
	return &Server{opt: opt, rooms: map[string]*room{}, now: time.Now}
}

var (
	roomRe = regexp.MustCompile(`^[A-Z2-7]{26}$`)
	// A save name as the game writes it: "save_<anything>.sav", no path parts.
	nameRe = regexp.MustCompile(`^save_[^/\\\x00-\x1f]{1,150}\.sav$`)
)

func newCode() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// prune drops idle rooms. Callers hold s.mu.
func (s *Server) prune() {
	cut := s.now().Add(-s.opt.RoomTTL)
	for code, r := range s.rooms {
		if r.touched.Before(cut) {
			delete(s.rooms, code)
		}
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 2 || parts[0] != "v1" || parts[1] != "rooms" {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	switch {
	case len(parts) == 2 && r.Method == http.MethodPost:
		s.create(w, r)
	case len(parts) == 3 && r.Method == http.MethodGet:
		s.get(w, r, parts[2])
	case len(parts) == 4 && parts[3] == "join" && r.Method == http.MethodPost:
		s.join(w, r, parts[2])
	case len(parts) == 4 && parts[3] == "ready" && r.Method == http.MethodPost:
		s.setReady(w, r, parts[2])
	case len(parts) == 4 && parts[3] == "leave" && r.Method == http.MethodPost:
		s.leave(w, r, parts[2])
	case len(parts) == 4 && parts[3] == "wait" && r.Method == http.MethodGet:
		s.wait(w, r, parts[2])
	case len(parts) == 4 && parts[3] == "save" && r.Method == http.MethodPut:
		s.put(w, r, parts[2])
	case len(parts) == 4 && parts[3] == "save" && r.Method == http.MethodGet:
		s.download(w, parts[2])
	default:
		fail(w, http.StatusNotFound, "not found")
	}
}

// create opens a room. With no factions given it starts as an empty lobby that
// players join; the list of humans is whoever has joined when the first turn
// is uploaded.
func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Humans []string `json:"humans"`
		Title  string   `json:"title"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil && err != io.EOF {
		fail(w, http.StatusBadRequest, "bad request body")
		return
	}
	humans, err := SortHumans(req.Humans)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	code, err := newCode()
	if err != nil {
		fail(w, http.StatusInternalServerError, "could not create a room code")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune()
	if len(s.rooms) >= s.opt.MaxRooms {
		fail(w, http.StatusServiceUnavailable, "the relay is full; try again later")
		return
	}
	if humans == nil {
		humans = []string{}
	}
	rm := &room{state: State{Room: code, Humans: humans, Names: map[string]string{}, Title: CleanName(req.Title)},
		changed: make(chan struct{}), touched: s.now(), owners: map[string]string{}, ready: map[string]bool{}}
	s.rooms[code] = rm
	writeJSON(w, http.StatusCreated, s.snapshot(rm))
}

// join adds a faction to a room that has not started. Joining again with a
// faction already in the room is always allowed, so a helper can reconnect.
func (s *Server) join(w http.ResponseWriter, r *http.Request, code string) {
	faction := r.URL.Query().Get("faction")
	name := CleanName(r.URL.Query().Get("name"))
	player := r.URL.Query().Get("player")
	s.mu.Lock()
	defer s.mu.Unlock()
	rm := s.find(w, code)
	if rm == nil {
		return
	}
	if len(player) > 64 || !rm.owns(faction, player) {
		fail(w, http.StatusConflict, "another player has already taken that faction")
		return
	}
	if NextHuman(rm.state.Humans, faction) != "" {
		if player != "" {
			rm.owners[faction] = player
		}
		if name != "" {
			rm.state.Names[faction] = name
		}
		writeJSON(w, http.StatusOK, s.snapshot(rm))
		return
	}
	if rm.state.Locked {
		fail(w, http.StatusConflict, "the campaign has already started; that faction is not one of its players")
		return
	}
	humans, err := SortHumans(append(append([]string{}, rm.state.Humans...), faction))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	rm.state.Humans = humans
	if player != "" {
		rm.owners[faction] = player
	}
	if name != "" {
		rm.state.Names[faction] = name
	}
	writeJSON(w, http.StatusOK, s.snapshot(rm))
}

// setReady records whether a player is ready to start.
func (s *Server) setReady(w http.ResponseWriter, r *http.Request, code string) {
	q := r.URL.Query()
	faction := q.Get("faction")
	s.mu.Lock()
	defer s.mu.Unlock()
	rm := s.find(w, code)
	if rm == nil {
		return
	}
	if NextHuman(rm.state.Humans, faction) == "" || !rm.owns(faction, q.Get("player")) {
		fail(w, http.StatusConflict, "that faction is not yours in this room")
		return
	}
	rm.ready[faction] = q.Get("ready") == "1"
	writeJSON(w, http.StatusOK, s.snapshot(rm))
}

// leave frees a faction in a room whose campaign has not started.
func (s *Server) leave(w http.ResponseWriter, r *http.Request, code string) {
	q := r.URL.Query()
	faction := q.Get("faction")
	s.mu.Lock()
	defer s.mu.Unlock()
	rm := s.find(w, code)
	if rm == nil {
		return
	}
	if rm.state.Locked {
		fail(w, http.StatusConflict, "the campaign has already started")
		return
	}
	if !rm.owns(faction, q.Get("player")) {
		fail(w, http.StatusConflict, "that faction is not yours in this room")
		return
	}
	var keep []string
	for _, f := range rm.state.Humans {
		if f != faction {
			keep = append(keep, f)
		}
	}
	if keep == nil {
		keep = []string{}
	}
	rm.state.Humans = keep
	delete(rm.state.Names, faction)
	delete(rm.owners, faction)
	delete(rm.ready, faction)
	delete(rm.inGame, faction)
	writeJSON(w, http.StatusOK, s.snapshot(rm))
}

// CleanName makes a player's chosen name safe to store and show: printable
// characters only, single spaces, at most 24 characters.
func CleanName(in string) string {
	var out []rune
	space := false
	for _, r := range strings.TrimSpace(in) {
		switch {
		case unicode.IsSpace(r):
			space = true
		case unicode.IsPrint(r):
			if space && len(out) > 0 {
				out = append(out, ' ')
			}
			space = false
			out = append(out, r)
		}
		if len(out) >= 24 {
			break
		}
	}
	if len(out) > 24 {
		out = out[:24]
	}
	return string(out)
}

// find returns the room, or writes the error. Callers hold s.mu.
func (s *Server) find(w http.ResponseWriter, code string) *room {
	if !roomRe.MatchString(code) {
		fail(w, http.StatusNotFound, "no such room")
		return nil
	}
	rm := s.rooms[code]
	if rm == nil {
		fail(w, http.StatusNotFound, "no such room")
		return nil
	}
	rm.touched = s.now()
	return rm
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rm := s.find(w, code); rm != nil {
		presence(rm, r, s.now())
		writeJSON(w, http.StatusOK, s.snapshot(rm))
	}
}

// wait answers as soon as the room holds a save newer than ?after=, or with the
// current state when the timeout passes.
func (s *Server) wait(w http.ResponseWriter, r *http.Request, code string) {
	after, _ := strconv.Atoi(r.URL.Query().Get("after"))
	s.mu.Lock()
	rm := s.find(w, code)
	if rm == nil {
		s.mu.Unlock()
		return
	}
	if rm.state.Seq > after {
		st := s.snapshot(rm)
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, st)
		return
	}
	ch := rm.changed
	s.mu.Unlock()

	select {
	case <-ch:
	case <-time.After(s.opt.WaitTimeout):
	case <-r.Context().Done():
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if rm := s.find(w, code); rm != nil {
		writeJSON(w, http.StatusOK, s.snapshot(rm))
	}
}

func (s *Server) put(w http.ResponseWriter, r *http.Request, code string) {
	from, name := r.URL.Query().Get("from"), r.URL.Query().Get("name")
	if !nameRe.MatchString(name) {
		fail(w, http.StatusBadRequest, "bad save name")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.opt.MaxSaveBytes))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "save is too large")
		return
	}
	if len(body) == 0 {
		fail(w, http.StatusBadRequest, "empty save")
		return
	}
	sum := sha256.Sum256(body)

	s.mu.Lock()
	defer s.mu.Unlock()
	rm := s.find(w, code)
	if rm == nil {
		return
	}
	next := NextHuman(rm.state.Humans, from)
	if next == "" {
		fail(w, http.StatusBadRequest, "that faction is not a human player in this room")
		return
	}
	// After the first turn only the player whose turn it is may send one, so a
	// stray End Turn on another machine cannot replace the campaign.
	if rm.state.Seq > 0 && from != rm.state.Next {
		fail(w, http.StatusConflict, "it is not that faction's turn")
		return
	}
	if len(rm.state.Humans) < 2 {
		fail(w, http.StatusConflict, "nobody else has joined this room yet")
		return
	}
	rm.state.Locked = true
	rm.save = body
	rm.state.Seq++
	rm.state.From, rm.state.Next, rm.state.Name = from, next, name
	rm.state.Size, rm.state.SHA256, rm.state.Updated = len(body), hex.EncodeToString(sum[:]), s.now().UTC()
	close(rm.changed)
	rm.changed = make(chan struct{})
	writeJSON(w, http.StatusOK, s.snapshot(rm))
}

func (s *Server) download(w http.ResponseWriter, code string) {
	s.mu.Lock()
	rm := s.find(w, code)
	if rm == nil {
		s.mu.Unlock()
		return
	}
	if rm.save == nil {
		s.mu.Unlock()
		fail(w, http.StatusNotFound, "no save has been uploaded yet")
		return
	}
	body, st := rm.save, rm.state
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Mpc-Seq", strconv.Itoa(st.Seq))
	w.Header().Set("X-Mpc-Sha256", st.SHA256)
	_, _ = w.Write(body)
}
