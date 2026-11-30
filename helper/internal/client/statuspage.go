package client

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/relay"
)

// FactionName returns a faction's display name, or its id if unknown.
func FactionName(id string) string {
	if n := relay.AutosaveNames[id]; n != "" {
		return n
	}
	return id
}

type statusView struct {
	Connected bool           `json:"connected"`
	Checked   string         `json:"checked"`
	Error     string         `json:"error"`
	Relay     string         `json:"relay"`
	Room      string         `json:"-"` // the room code is a credential: page only
	You       string         `json:"you"`
	Players   []statusPlayer `json:"players"`
	Show      bool           `json:"show"` // false while the label should stay hidden
	Headline  string         `json:"headline"`
	Detail    string         `json:"detail"`
	MyTurn    bool           `json:"myTurn"`
	Title     string         `json:"title"`
	Locked    bool           `json:"locked"` // the campaign has begun
	Seq       int            `json:"turnsSent"`
	MeReady   bool           `json:"meReady"`
}

// View is what the status page and the lobby show about the current room.
type View = statusView

// View returns the current status.
func (c *Client) View() View {
	v := view(c.Status(), time.Now())
	v.Show = c.cfg.LabelVisible == nil || c.cfg.LabelVisible()
	return v
}

type statusPlayer struct {
	Name    string `json:"name"`    // the player's own name, if they gave one
	Faction string `json:"faction"` // the faction's display name
	You     bool   `json:"you"`
	Turn    bool   `json:"turn"`
	InGame  bool   `json:"inGame"` // their helper reports the game open
	Ready   bool   `json:"ready"`  // they have said they are ready to start
}

// Label is how a player is written in a list: "Tom (Gaul)", or "Gaul".
func (p statusPlayer) Label() string {
	if p.Name == "" {
		return p.Faction
	}
	return p.Name + " (" + p.Faction + ")"
}

// PlayerLabel names the player of a faction: "Tom (Gaul)", or "Gaul".
func PlayerLabel(room relay.State, faction string) string {
	return statusPlayer{Name: room.Names[faction], Faction: FactionName(faction)}.Label()
}

// inGame reports whether a player's game is open. An older relay does not say
// (the list is absent), and then nobody is shown as away.
func inGame(room relay.State, faction string) bool {
	return room.InGame == nil || slices.Contains(room.InGame, faction)
}

func who(st Status, faction string) string { return PlayerLabel(st.Room, faction) }

// HUDText is the status as a few short lines of plain text, for an overlay
// drawn inside the game (MangoHud reads it from a file).
func HUDText(v statusView) string {
	var b strings.Builder
	b.WriteString(v.Headline + "\n")
	if v.Detail != "" {
		b.WriteString(v.Detail + "\n")
	}
	for _, p := range v.Players {
		line := p.Label()
		if p.You {
			line += " - you"
		}
		if !p.InGame {
			line += " - not in the game"
		}
		if !v.Locked && p.Ready {
			line += " - ready"
		}
		if p.Turn {
			line = "> " + line
		} else {
			line = "  " + line
		}
		b.WriteString(line + "\n")
	}
	if v.Connected {
		b.WriteString("Connected: " + strings.TrimPrefix(strings.TrimPrefix(v.Relay, "https://"), "http://") + "\n")
	} else {
		b.WriteString("NOT CONNECTED\n")
	}
	return b.String()
}

// view turns a snapshot into what the page shows. now is passed in for tests.
func view(st Status, now time.Time) statusView {
	v := statusView{
		Relay: st.Relay, Room: st.Room.Room, You: FactionName(st.Me), Error: st.LastError,
		// The helper asks the relay at least every half minute.
		Connected: st.LastError == "" && !st.LastOK.IsZero() && now.Sub(st.LastOK) < 45*time.Second,
	}
	if !st.LastOK.IsZero() {
		v.Checked = fmt.Sprintf("%d seconds ago", int(now.Sub(st.LastOK).Seconds()))
	}
	turn := st.Room.Next // empty until the first turn has been sent
	var away []string    // players whose game is not open
	var unready []string
	for _, f := range st.Room.Humans {
		in := inGame(st.Room, f)
		if !in {
			away = append(away, who(st, f))
		}
		ready := slices.Contains(st.Room.Ready, f)
		if !ready {
			unready = append(unready, who(st, f))
		}
		v.Players = append(v.Players, statusPlayer{Name: st.Room.Names[f], Faction: FactionName(f), You: f == st.Me, Turn: f == turn, InGame: in, Ready: ready})
	}
	v.Title, v.Locked, v.Seq = st.Room.Title, st.Room.Locked, st.Room.Seq
	v.MeReady = slices.Contains(st.Room.Ready, st.Me)
	switch {
	case !st.Room.Locked && len(st.Room.Humans) < 2:
		v.Headline = "Waiting for other players to join"
		v.Detail = "Give them the room code from the helper window."
	case !st.Room.Locked && st.Room.Ready != nil && len(unready) > 0: // nil: an older relay
		v.Headline = "Waiting for everyone to be ready"
		v.Detail = "Not ready yet: " + strings.Join(unready, ", ") + "."
	case !st.Room.Locked && len(away) > 0:
		v.Headline = "Waiting for everyone to open the game"
		v.Detail = "Not in the game yet: " + strings.Join(away, ", ") + ". Host: start the campaign once everyone is in."
	case !st.Room.Locked:
		v.Headline = "Everyone is in the game: ready to start"
		v.Detail = "Host: New Game, then Multiplayer Campaign. Everyone else: wait for your turn."
	case turn == st.Me:
		v.MyTurn = true
		v.Headline = "Your turn: " + FactionName(st.Me)
		v.Detail = "Load \"" + ReceivedLabel(st.Room.Name) + "\", answer No, then press End Turn."
		if st.Auto {
			v.Detail = "Play your turn, then press End Turn."
			if st.Activity != "" {
				v.Detail = st.Activity
			}
		}
	default:
		v.Headline = "Waiting for " + who(st, turn)
		v.Detail = who(st, st.Room.From) + " finished at " + st.Room.Updated.Local().Format("15:04") + ". Nothing to do until your turn."
		if st.Auto {
			v.Detail = "Turn sent. Your next turn loads by itself: do not press End Turn."
		}
		if !inGame(st.Room, turn) {
			v.Detail = who(st, turn) + " is not in the game right now. " + v.Detail
		}
	}
	return v
}

var statusTmpl = template.Must(template.New("status").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta http-equiv="refresh" content="3">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Headline}}</title>
<style>
:root{--bg:#f6f1e7;--fg:#2b2118;--dim:#6b5d4d;--line:#d8cdb8;--ok:#2f6b3a;--bad:#9a2b22;--turn:#8a1c1c}
@media (prefers-color-scheme: dark){:root{--bg:#1c1814;--fg:#ece3d2;--dim:#a89a86;--line:#3a322a;--ok:#7fc08a;--bad:#e2867d;--turn:#e0a070}}
body{background:var(--bg);color:var(--fg);font:16px/1.5 system-ui,sans-serif;margin:0;padding:16px;max-width:34rem}
h1{font-size:1.4rem;margin:.2rem 0}
p{margin:.3rem 0;color:var(--dim)}
.conn{font-weight:600}.ok{color:var(--ok)}.bad{color:var(--bad)}
table{border-collapse:collapse;width:100%;margin-top:1rem}
td{padding:.35rem .2rem;border-top:1px solid var(--line)}
td:last-child{text-align:right;color:var(--dim)}
.turn td:first-child{color:var(--turn);font-weight:600}
dl{display:grid;grid-template-columns:auto 1fr;gap:.2rem .8rem;margin-top:1rem;color:var(--dim);font-size:.9rem}
dd{margin:0;overflow-wrap:anywhere}
</style></head><body>
<p class="conn {{if .Connected}}ok{{else}}bad{{end}}">{{if .Connected}}Connected to the relay{{else}}Not connected{{end}}{{if .Error}}: {{.Error}}{{end}}</p>
<h1>{{.Headline}}</h1>
<p>{{.Detail}}</p>
<table>{{range .Players}}<tr{{if .Turn}} class="turn"{{end}}><td>{{.Label}}{{if not .InGame}} <small>(not in the game)</small>{{end}}</td><td>{{if .Turn}}to play{{end}}{{if and .Turn .You}}, {{end}}{{if .You}}you{{end}}</td></tr>{{end}}</table>
<dl><dt>Relay</dt><dd>{{.Relay}}</dd><dt>Room</dt><dd>{{.Room}}</dd><dt>You</dt><dd>{{.You}}</dd>{{if .Checked}}<dt>Checked</dt><dd>{{.Checked}}</dd>{{end}}</dl>
</body></html>`))

// ReceivedLabel is how a save sent by another player appears in the game's load
// list, given its file name on their machine.
func ReceivedLabel(name string) string {
	base := strings.TrimSuffix(strings.TrimPrefix(name, "save_"), ".sav")
	return strings.TrimSuffix(strings.TrimPrefix(ReceivedPrefix, "save_"), " ") + " " + base
}

// HUD returns the status as short plain lines and whether it is this player's
// turn, for an on-screen label.
func (c *Client) HUD() (text string, myTurn bool) {
	v := view(c.Status(), time.Now())
	return HUDText(v), v.MyTurn
}

// StatusHandler serves a small page showing the connection, the players and
// whose turn it is, and the same facts as JSON. It is meant for the player's
// own machine only.
func (c *Client) StatusHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := view(c.Status(), time.Now())
		v.Show = c.cfg.LabelVisible == nil || c.cfg.LabelVisible()
		w.Header().Set("Cache-Control", "no-store")
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = statusTmpl.Execute(w, v)
		case "/status.json": // for the on-screen overlay; leaves the room code out
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		default:
			http.NotFound(w, r)
		}
	})
}
