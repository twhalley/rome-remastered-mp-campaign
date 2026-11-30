package lobby

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/relay"
)

// quickRelay answers long polls quickly so that closing the test server is fast.
func quickRelay() relay.Options {
	opt := relay.DefaultOptions()
	opt.WaitTimeout = 100 * time.Millisecond
	return opt
}

type player struct {
	m    *Manager
	page *httptest.Server
}

func newPlayer(t *testing.T, relayURL string) *player {
	t.Helper()
	m, err := New(Options{StorePath: filepath.Join(t.TempDir(), "campaigns.json"), SavesDir: t.TempDir(), DefaultRelay: relayURL})
	if err != nil {
		t.Fatal(err)
	}
	p := &player{m: m, page: httptest.NewServer(m.Handler())}
	t.Cleanup(func() { p.page.Close(); m.Close() })
	return p
}

// post submits a form as the page would and returns the page that follows.
func (p *player) post(t *testing.T, path string, form url.Values) string {
	t.Helper()
	form.Set("token", p.m.token)
	resp, err := p.page.Client().PostForm(p.page.URL+path, form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: %s: %s", path, resp.Status, body)
	}
	return string(body)
}

func TestLobbyHostJoinReadyAndResume(t *testing.T) {
	rs := httptest.NewServer(relay.New(quickRelay()))
	defer rs.Close()
	host, guest := newPlayer(t, rs.URL), newPlayer(t, rs.URL)

	page := host.post(t, "/host", url.Values{"relay": {rs.URL}, "title": {"Friday"}, "faction": {"romans_julii"}, "name": {"Tom"}})
	room := host.m.data().Room
	if room == "" || !strings.Contains(page, room) || !strings.Contains(page, "Friday") || !strings.Contains(page, "You are the host") {
		t.Fatalf("host page lacks the room, title or host note:\n%s", page)
	}

	// The guest cannot take the host's faction, and is told why.
	page = guest.post(t, "/join", url.Values{"relay": {rs.URL}, "room": {room}, "faction": {"romans_julii"}, "name": {"Anna"}})
	if !strings.Contains(page, "already taken") || guest.m.Current() != nil {
		t.Fatalf("taking a taken faction should fail on the lobby page:\n%s", page)
	}
	page = guest.post(t, "/join", url.Values{"relay": {rs.URL}, "room": {strings.ToLower(room)}, "faction": {"gauls"}, "name": {"Anna"}})
	if !strings.Contains(page, "Anna (Gaul)") || !strings.Contains(page, "Tom (The House of Julii)") {
		t.Fatalf("guest page lacks the players:\n%s", page)
	}

	// Switching faction frees the old one and offers only free ones.
	page = guest.post(t, "/faction", url.Values{"faction": {"germans"}})
	if !strings.Contains(page, "Anna (Germania)") || strings.Contains(page, "Anna (Gaul)") {
		t.Fatalf("faction change not shown:\n%s", page)
	}
	if strings.Contains(page, `<option value="romans_julii"`) {
		t.Error("the host's faction should not be offered to the guest")
	}

	page = guest.post(t, "/ready", url.Values{"ready": {"1"}})
	if !strings.Contains(page, "Not ready yet: Tom (The House of Julii).") {
		t.Fatalf("ready state not shown:\n%s", page)
	}
	host.post(t, "/ready", url.Values{"ready": {"1"}})
	if v := host.m.Current().View(); len(v.Players) != 2 || !v.Players[0].Ready || !v.Players[1].Ready || !v.MeReady {
		t.Fatalf("both should be ready: %+v", v)
	}

	// Back to the list: the campaign is remembered and can be resumed.
	page = guest.post(t, "/close", url.Values{})
	if guest.m.Current() != nil || !strings.Contains(page, "Friday") || !strings.Contains(page, "as Germania") {
		t.Fatalf("campaign list after closing:\n%s", page)
	}
	page = guest.post(t, "/resume", url.Values{"room": {room}})
	if guest.m.Current() == nil || !strings.Contains(page, "Anna (Germania)") {
		t.Fatalf("resume failed:\n%s", page)
	}

	// A second helper with the same file carries on where this one stopped.
	again, err := New(Options{StorePath: guest.m.opt.StorePath, SavesDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	guest.m.Close()
	defer again.Close()
	if found, err := again.ResumeLatest(t.Context()); !found || err != nil || again.Current().Me() != "germans" {
		t.Fatalf("ResumeLatest: found %v, err %v", found, err)
	}
}

func TestLobbyRefusesFormsFromOtherPages(t *testing.T) {
	rs := httptest.NewServer(relay.New(quickRelay()))
	defer rs.Close()
	p := newPlayer(t, rs.URL)
	form := url.Values{"relay": {rs.URL}, "faction": {"gauls"}}

	resp, err := p.page.Client().PostForm(p.page.URL+"/host", form) // no token
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("no token: %s", resp.Status)
	}

	form.Set("token", p.m.token)
	req, _ := http.NewRequest(http.MethodPost, p.page.URL+"/host", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://evil.example")
	resp, err = p.page.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || p.m.Current() != nil {
		t.Errorf("foreign origin: %s", resp.Status)
	}

	// The status feed never carries the room code or the form token.
	p.post(t, "/host", url.Values{"relay": {rs.URL}, "faction": {"gauls"}})
	js, _ := p.page.Client().Get(p.page.URL + "/status.json")
	body, _ := io.ReadAll(js.Body)
	js.Body.Close()
	if strings.Contains(string(body), p.m.data().Room) || strings.Contains(string(body), p.m.token) {
		t.Errorf("status.json leaks: %s", body)
	}
}
