package client

import (
	"fmt"
	"html/template"
	"net/http"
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
	Connected bool
	Checked   string
	Error     string
	Relay     string
	Room      string
	You       string
	Players   []statusPlayer
	Headline  string
	Detail    string
	MyTurn    bool
}

type statusPlayer struct {
	Name string
	You  bool
	Turn bool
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
	for _, f := range st.Room.Humans {
		v.Players = append(v.Players, statusPlayer{Name: FactionName(f), You: f == st.Me, Turn: f == turn})
	}
	switch {
	case !st.Room.Locked && len(st.Room.Humans) < 2:
		v.Headline = "Waiting for other players to join"
		v.Detail = "Give them the room code."
	case !st.Room.Locked:
		v.Headline = "Ready to start"
		v.Detail = "The host can start a new Multiplayer Campaign. The first player to end a turn fixes the list of players."
	case turn == st.Me:
		v.MyTurn = true
		v.Headline = "Your turn: " + FactionName(st.Me)
		v.Detail = FactionName(st.Room.From) + " finished at " + st.Room.Updated.Local().Format("15:04") + ". Load the save the helper named, answer No, then press End Turn."
	default:
		v.Headline = "Waiting for " + FactionName(turn)
		v.Detail = FactionName(st.Room.From) + " finished at " + st.Room.Updated.Local().Format("15:04") + "."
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
<table>{{range .Players}}<tr{{if .Turn}} class="turn"{{end}}><td>{{.Name}}</td><td>{{if .Turn}}to play{{end}}{{if and .Turn .You}}, {{end}}{{if .You}}you{{end}}</td></tr>{{end}}</table>
<dl><dt>Relay</dt><dd>{{.Relay}}</dd><dt>Room</dt><dd>{{.Room}}</dd><dt>You</dt><dd>{{.You}}</dd>{{if .Checked}}<dt>Checked</dt><dd>{{.Checked}}</dd>{{end}}</dl>
</body></html>`))

// StatusHandler serves a small page showing the connection, the players and
// whose turn it is. It is meant for the player's own machine only.
func (c *Client) StatusHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = statusTmpl.Execute(w, view(c.Status(), time.Now()))
	})
}
