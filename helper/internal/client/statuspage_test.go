package client

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/relay"
)

func TestStatusViewFollowsTheRoom(t *testing.T) {
	now := time.Date(2026, 11, 29, 22, 0, 0, 0, time.UTC)
	base := Status{Relay: "http://relay", Me: "gauls", LastOK: now.Add(-5 * time.Second)}

	alone := base
	alone.Room = relay.State{Humans: []string{"gauls"}}
	if v := view(alone, now); !v.Connected || v.Headline != "Waiting for other players to join" {
		t.Fatalf("alone: %+v", v)
	}

	ready := base
	ready.Room = relay.State{Humans: []string{"gauls", "germans"}, InGame: []string{"gauls"}}
	if v := view(ready, now); v.Headline != "Waiting for everyone to open the game" || !strings.Contains(v.Detail, "yet: Germania.") || !v.Players[0].InGame {
		t.Fatalf("one away: %+v", v)
	}
	ready.Room.InGame = nil // an older relay: presence unknown, nobody marked away
	if v := view(ready, now); !strings.Contains(v.Headline, "ready to start") {
		t.Fatalf("unknown presence: %+v", v)
	}
	ready.Room.InGame = []string{"gauls", "germans"}
	if v := view(ready, now); v.Headline != "Everyone is in the game: ready to start" || len(v.Players) != 2 || !v.Players[0].You {
		t.Fatalf("ready: %+v", v)
	}

	mine := base
	mine.Room = relay.State{Humans: []string{"gauls", "germans"}, Locked: true, From: "germans", Next: "gauls", Updated: now,
		Name: "save_Autosave   Germania   Turn 3 End.sav"}
	if v := view(mine, now); !v.MyTurn || v.Headline != "Your turn: Gaul" || !v.Players[0].Turn ||
		!strings.Contains(v.Detail, `Load "MP Autosave   Germania   Turn 3 End"`) {
		t.Fatalf("my turn: %+v", v)
	}

	theirs := base
	theirs.Room = relay.State{Humans: []string{"gauls", "germans"}, Locked: true, From: "gauls", Next: "germans", Updated: now}
	theirs.Room.Names = map[string]string{"germans": "Anna"}
	v := view(theirs, now)
	if hud := HUDText(v); !strings.Contains(hud, "> Anna (Germania)") || !strings.Contains(hud, "  Gaul - you") || !strings.Contains(hud, "Connected: relay") {
		t.Fatalf("overlay text:\n%s", hud)
	}
	if v.MyTurn || v.Headline != "Waiting for Anna (Germania)" || !v.Players[1].Turn {
		t.Fatalf("their turn: %+v", v)
	}

	stale := base
	stale.LastOK = now.Add(-2 * time.Minute)
	if v := view(stale, now); v.Connected {
		t.Fatal("no contact for two minutes should show as not connected")
	}
	failing := base
	failing.LastError = "relay: connection refused"
	if v := view(failing, now); v.Connected || v.Error == "" {
		t.Fatal("a failing relay should show as not connected, with the reason")
	}
}

func TestStatusPageShowsPlayersAndSurvivesAnError(t *testing.T) {
	ctx := context.Background()
	ts, room := setup(t, "gauls", "germans")
	gaul := newPlayer(t, ts, room.Room, "gauls")
	if _, err := gaul.c.Baseline(ctx); err != nil {
		t.Fatal(err)
	}
	gaul.c.note(relay.State{}, io.ErrUnexpectedEOF) // an error must not wipe what is known
	gaul.c.note(relay.State{Room: room.Room, Humans: []string{"gauls", "germans"}, InGame: []string{"gauls", "germans"}}, nil)

	page := httptest.NewServer(gaul.c.StatusHandler())
	defer page.Close()
	resp, err := page.Client().Get(page.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	html := string(body)
	for _, want := range []string{"Connected to the relay", "Gaul", "Germania", "ready to start", room.Room} {
		if !strings.Contains(html, want) {
			t.Errorf("page is missing %q", want)
		}
	}
	js, err := page.Client().Get(page.URL + "/status.json")
	if err != nil {
		t.Fatal(err)
	}
	defer js.Body.Close()
	data, _ := io.ReadAll(js.Body)
	if !strings.Contains(string(data), `ready to start"`) || strings.Contains(string(data), room.Room) {
		t.Errorf("status.json should carry the headline and not the room code: %s", data)
	}
	if resp2, _ := page.Client().Get(page.URL + "/other"); resp2.StatusCode != 404 {
		t.Errorf("unknown path: %s", resp2.Status)
	}
}
