package lobby

import (
	"context"
	"encoding/json"
	"html/template"
	"net"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/client"
	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/relay"
)

type factionOption struct {
	ID, Name string
	Selected bool
}

type campaignRow struct {
	Campaign
	Faction string
	When    string
}

type pageData struct {
	Token   string
	Error   string
	Auto    bool
	HaveMod bool

	// No campaign open.
	Relay, Name string
	Factions    []factionOption
	Campaigns   []campaignRow

	// A campaign is open.
	Open   bool
	View   client.View
	Room   string
	Host   bool
	MeID   string
	Free   []factionOption // factions this player could switch to
	Status string
}

func factionOptions(ids []string, selected string) []factionOption {
	out := make([]factionOption, 0, len(ids))
	for _, id := range ids {
		out = append(out, factionOption{ID: id, Name: client.FactionName(id), Selected: id == selected})
	}
	return out
}

func ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case t.IsZero():
		return ""
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d.Minutes()), "minute")
	case d < 48*time.Hour:
		return plural(int(d.Hours()), "hour")
	default:
		return plural(int(d.Hours()/24), "day")
	}
}

func plural(n int, unit string) string {
	if n != 1 {
		unit += "s"
	}
	return strconv.Itoa(n) + " " + unit + " ago"
}

func (m *Manager) data() pageData {
	m.mu.Lock()
	cur, lastErr := m.cur, m.lastErr
	m.mu.Unlock()
	d := pageData{Token: m.token, Error: lastErr, Auto: m.opt.Keys != nil && m.opt.ModDir != "", HaveMod: m.opt.ModDir != ""}
	if cur == nil {
		d.Relay, d.Name = m.opt.DefaultRelay, m.opt.DefaultName
		now := time.Now()
		for _, c := range m.Campaigns() {
			if d.Relay == "" {
				d.Relay = c.Relay
			}
			if d.Name == "" {
				d.Name = c.Name
			}
			d.Campaigns = append(d.Campaigns, campaignRow{Campaign: c, Faction: client.FactionName(c.Me), When: ago(c.Last, now)})
		}
		d.Factions = factionOptions(relay.Factions, "")
		return d
	}
	d.Open, d.View, d.Room, d.Host, d.MeID = true, cur.c.View(), cur.camp.Room, cur.camp.Host, cur.camp.Me
	if !d.View.Locked {
		taken := cur.c.Status().Room.Humans
		var free []string
		for _, f := range relay.Factions {
			if f == cur.camp.Me || !slices.Contains(taken, f) {
				free = append(free, f)
			}
		}
		d.Free = factionOptions(free, cur.camp.Me)
	}
	return d
}

// localRequest reports whether a request came from a page served by this
// helper: right token, and no foreign Origin.
func (m *Manager) localRequest(r *http.Request) bool {
	if !m.tokenOK(r.PostFormValue("token")) {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
		return false
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

func (m *Manager) setErr(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.lastErr = err.Error()
	} else {
		m.lastErr = ""
	}
}

// Handler serves the lobby page, its actions and the status feed. It is meant
// for the player's own machine only.
func (m *Manager) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodGet {
			switch r.URL.Path {
			case "/":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; form-action 'self'")
				_ = pageTmpl.Execute(w, m.data())
			case "/status.json": // for the on-screen label; leaves the room code out
				w.Header().Set("Content-Type", "application/json")
				if c := m.Current(); c != nil {
					_ = json.NewEncoder(w).Encode(c.View())
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"connected": false, "show": m.opt.LabelVisible == nil || m.opt.LabelVisible(),
					"headline": "No campaign open", "detail": "Open the helper's page to host, join or resume one.",
					"players": []any{}, "relay": "", "error": "",
				})
			default:
				http.NotFound(w, r)
			}
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if !m.localRequest(r) {
			http.Error(w, "this page has expired; reload it", http.StatusForbidden)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		f := r.PostFormValue
		var err error
		switch r.URL.Path {
		case "/host":
			err = m.Host(ctx, f("relay"), f("title"), f("faction"), f("name"))
		case "/join":
			err = m.Join(ctx, f("relay"), f("room"), f("faction"), f("name"))
		case "/resume":
			if c, ok := m.find(f("room")); ok {
				err = m.Open(ctx, c)
			}
		case "/forget":
			m.Forget(f("room"))
		case "/faction":
			err = m.ChangeFaction(ctx, f("faction"))
		case "/ready":
			if c := m.Current(); c != nil {
				_, err = c.SetReady(ctx, f("ready") == "1")
			}
		case "/close":
			m.Close()
		case "/leave":
			if c := m.Current(); c != nil {
				if _, err = c.Leave(ctx); err == nil {
					room := m.data().Room
					m.Close()
					m.Forget(room)
				}
			}
		default:
			http.NotFound(w, r)
			return
		}
		m.setErr(err)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
}

var pageTmpl = template.Must(template.New("lobby").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{if .Open}}{{.View.Headline}}{{else}}Multiplayer Campaign{{end}}</title>
<style>
:root{--bg:#f6f1e7;--card:#fffaf0;--fg:#2b2118;--dim:#6b5d4d;--line:#d8cdb8;--ok:#2f6b3a;--bad:#9a2b22;--turn:#8a1c1c;--btn:#8a1c1c;--btnfg:#fff}
@media (prefers-color-scheme: dark){:root{--bg:#1c1814;--card:#26201a;--fg:#ece3d2;--dim:#a89a86;--line:#3a322a;--ok:#7fc08a;--bad:#e2867d;--turn:#e0a070;--btn:#b5522f;--btnfg:#fff}}
*{box-sizing:border-box}
body{background:var(--bg);color:var(--fg);font:16px/1.5 system-ui,sans-serif;margin:0;padding:16px}
main{max-width:40rem;margin:0 auto}
h1{font-size:1.5rem;margin:.2rem 0 .1rem}
h2{font-size:1.05rem;margin:0 0 .6rem}
p{margin:.3rem 0;color:var(--dim)}
section{background:var(--card);border:1px solid var(--line);border-radius:8px;padding:14px 16px;margin:14px 0}
label{display:block;font-size:.85rem;color:var(--dim);margin:.5rem 0 .15rem}
input,select{width:100%;font:inherit;padding:.45rem .5rem;border:1px solid var(--line);border-radius:6px;background:var(--bg);color:var(--fg)}
button{font:inherit;padding:.45rem .9rem;border:0;border-radius:6px;background:var(--btn);color:var(--btnfg);cursor:pointer;margin-top:.7rem}
button.quiet{background:transparent;color:var(--dim);border:1px solid var(--line)}
.row{display:flex;gap:.6rem;flex-wrap:wrap;align-items:end}
.row>*{flex:1 1 9rem}
.row>form{flex:0 0 auto}
.err{color:var(--bad);font-weight:600}
.conn{font-weight:600}.ok{color:var(--ok)}.bad{color:var(--bad)}
table{border-collapse:collapse;width:100%}
td{padding:.4rem .2rem;border-top:1px solid var(--line);vertical-align:middle}
td.r{text-align:right;color:var(--dim);white-space:nowrap}
tr.turn td:first-child{color:var(--turn);font-weight:600}
.code{font:600 1.05rem ui-monospace,monospace;overflow-wrap:anywhere;user-select:all}
small{color:var(--dim)}
form.inline{display:inline}
</style></head><body><main>
{{if .Error}}<p class="err">{{.Error}}</p>{{end}}

{{if .Open}}
<p class="conn {{if .View.Connected}}ok{{else}}bad{{end}}">{{if .View.Connected}}Connected to the relay{{else}}Not connected{{end}}{{if .View.Error}}: {{.View.Error}}{{end}}</p>
<h1>{{.View.Headline}}</h1>
<p>{{.View.Detail}}</p>

<section>
<h2>{{if .View.Title}}{{.View.Title}}{{else}}Campaign{{end}}{{if not .View.Locked}} <small>(lobby)</small>{{end}}</h2>
<table>{{range .View.Players}}<tr{{if .Turn}} class="turn"{{end}}><td>{{.Label}}{{if .You}} <small>(you)</small>{{end}}</td>
<td class="r">{{if $.View.Locked}}{{if .Turn}}to play{{end}}{{else}}{{if .Ready}}ready{{else}}not ready{{end}}{{end}}{{if not .InGame}} · not in the game{{end}}</td></tr>{{end}}</table>
</section>

{{if not .View.Locked}}
<section>
<h2>Room code</h2>
<p class="code">{{.Room}}</p>
<p>Give the other players this code and the relay address ({{.View.Relay}}).</p>
</section>

<section>
<h2>Your place</h2>
<div class="row">
<form method="post" action="/faction" style="flex:1 1 14rem">
<input type="hidden" name="token" value="{{.Token}}">
<label for="fac">Faction</label>
<select id="fac" name="faction">{{range .Free}}<option value="{{.ID}}"{{if .Selected}} selected{{end}}>{{.Name}}</option>{{end}}</select>
<button class="quiet">Change faction</button>
</form>
<form method="post" action="/ready">
<input type="hidden" name="token" value="{{.Token}}">
<input type="hidden" name="ready" value="{{if .View.MeReady}}0{{else}}1{{end}}">
<button>{{if .View.MeReady}}Not ready after all{{else}}I am ready{{end}}</button>
</form>
</div>
{{if .Host}}<p>You are the host. Wait until everyone is listed above as ready and in the game, and only then choose <b>New Game</b>, then <b>Multiplayer Campaign</b>. The game reads this list once, when the campaign starts; started earlier, it asks who is playing instead.{{if not .HaveMod}} <span class="err">The mod folder was not found, so the game will ask who is playing instead.</span>{{end}}</p>
{{else}}<p>When everyone is ready the host starts the campaign. Wait at the game's main menu. When this page says it is your turn, choose <b>Load Game</b> and load <b>Quicksave</b>; the helper does the rest.</p>{{end}}
</section>
{{else}}
<section>
<h2>How to play</h2>
{{if .Auto}}<p>Leave the game open and in front. Each turn loads by itself; play, then press End Turn. Press End Turn once only. If you are at the main menu when your turn arrives, choose <b>Load Game</b> and load <b>Quicksave</b>.</p>
{{else}}<p>When it is your turn, load the save named above, answer No, then press End Turn.</p>{{end}}
</section>
{{end}}

<div class="row">
<form method="post" action="/close"><input type="hidden" name="token" value="{{.Token}}"><button class="quiet">Back to my campaigns</button></form>
{{if not .View.Locked}}<form method="post" action="/leave"><input type="hidden" name="token" value="{{.Token}}"><button class="quiet">Leave this room</button></form>{{end}}
</div>
<script>setInterval(function(){var a=document.activeElement;if(!a||a.tagName!=="SELECT")location.reload()},3000)</script>

{{else}}
<h1>Multiplayer Campaign</h1>
<p>Host a new campaign, join a friend's, or carry on with one of yours.</p>

{{if .Campaigns}}<section>
<h2>Your campaigns</h2>
<table>{{range .Campaigns}}<tr><td><b>{{if .Title}}{{.Title}}{{else}}Campaign{{end}}</b> as {{.Faction}}{{if .Host}} <small>(host)</small>{{end}}<br>
<small>{{if .Players}}{{.Players}}{{end}}{{if .State}} · {{.State}}{{end}}{{if .When}} · {{.When}}{{end}}</small></td>
<td class="r"><form class="inline" method="post" action="/resume"><input type="hidden" name="token" value="{{$.Token}}"><input type="hidden" name="room" value="{{.Room}}"><button>Resume</button></form>
<form class="inline" method="post" action="/forget"><input type="hidden" name="token" value="{{$.Token}}"><input type="hidden" name="room" value="{{.Room}}"><button class="quiet" title="Remove from this list">Forget</button></form></td></tr>{{end}}</table>
</section>{{end}}

<section>
<h2>Host a new campaign</h2>
<form method="post" action="/host">
<input type="hidden" name="token" value="{{.Token}}">
<div class="row">
<div><label for="h-title">Campaign name</label><input id="h-title" name="title" maxlength="24" placeholder="Friday campaign"></div>
<div><label for="h-name">Your name</label><input id="h-name" name="name" maxlength="24" value="{{.Name}}"></div>
</div>
<div class="row">
<div><label for="h-fac">Your faction</label><select id="h-fac" name="faction">{{range .Factions}}<option value="{{.ID}}">{{.Name}}</option>{{end}}</select></div>
<div><label for="h-relay">Relay address</label><input id="h-relay" name="relay" value="{{.Relay}}" placeholder="http://host:8643"></div>
</div>
<button>Open a room</button>
</form>
</section>

<section>
<h2>Join a campaign</h2>
<form method="post" action="/join">
<input type="hidden" name="token" value="{{.Token}}">
<label for="j-room">Room code from the host</label><input id="j-room" name="room" autocomplete="off">
<div class="row">
<div><label for="j-name">Your name</label><input id="j-name" name="name" maxlength="24" value="{{.Name}}"></div>
<div><label for="j-fac">Your faction</label><select id="j-fac" name="faction">{{range .Factions}}<option value="{{.ID}}">{{.Name}}</option>{{end}}</select></div>
</div>
<label for="j-relay">Relay address</label><input id="j-relay" name="relay" value="{{.Relay}}" placeholder="http://host:8643">
<button>Join</button>
</form>
</section>
{{end}}
</main></body></html>`))
