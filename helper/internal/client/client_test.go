package client

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/relay"
)

const gaulEnd = "save_Autosave   Gaul   Turn 1 End.sav"

type player struct {
	c       *Client
	dir     string
	pending map[string]fileStamp
	turns   []string // paths passed to OnMyTurn
}

func newPlayer(t *testing.T, ts *httptest.Server, room, me string) *player {
	t.Helper()
	p := &player{dir: t.TempDir(), pending: map[string]fileStamp{}}
	c, err := New(Config{Relay: ts.URL, Room: room, Me: me, SavesDir: p.dir,
		OnMyTurn: func(_ relay.State, path string) { p.turns = append(p.turns, path) }})
	if err != nil {
		t.Fatal(err)
	}
	p.c = c
	return p
}

func (p *player) write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(p.dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// settle runs the folder check twice: once to notice a file, once to see that
// it has stopped changing.
func (p *player) settle(t *testing.T) {
	t.Helper()
	for i := 0; i < 2; i++ {
		if err := p.c.CheckSaves(context.Background(), p.pending); err != nil {
			t.Fatal(err)
		}
	}
}

func setup(t *testing.T, humans ...string) (*httptest.Server, relay.State) {
	t.Helper()
	opt := relay.DefaultOptions()
	opt.WaitTimeout = 100 * time.Millisecond
	ts := httptest.NewServer(relay.New(opt))
	t.Cleanup(ts.Close)
	st, err := CreateRoom(context.Background(), ts.Client(), ts.URL, humans)
	if err != nil {
		t.Fatal(err)
	}
	return ts, st
}

func TestTurnPassesFromOnePlayerToTheNext(t *testing.T) {
	ctx := context.Background()
	ts, room := setup(t, "gauls", "germans", "romans_julii")
	gaul, german, julii := newPlayer(t, ts, room.Room, "gauls"), newPlayer(t, ts, room.Room, "germans"), newPlayer(t, ts, room.Room, "romans_julii")
	for _, p := range []*player{gaul, german, julii} {
		if _, err := p.c.Baseline(ctx); err != nil {
			t.Fatal(err)
		}
	}

	gaul.write(t, gaulEnd, "state after Gaul's turn 1")
	gaul.settle(t)

	// Germania is next and receives the save; the Julii are only told.
	if _, err := german.c.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := julii.c.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if len(german.turns) != 1 || len(julii.turns) != 0 {
		t.Fatalf("turn calls: germania %d, julii %d", len(german.turns), len(julii.turns))
	}
	want := filepath.Join(german.dir, "save_MP Autosave   Gaul   Turn 1 End.sav")
	if german.turns[0] != want {
		t.Fatalf("saved as %q, want %q", german.turns[0], want)
	}
	if data, _ := os.ReadFile(want); string(data) != "state after Gaul's turn 1" {
		t.Fatalf("received save content = %q", data)
	}

	// Germania loads it and presses End Turn for Gaul, which rewrites Gaul's
	// autosave on Germania's machine. That must not be sent on as a new turn.
	german.write(t, gaulEnd, "Gaul's turn re-ended on Germania's machine")
	german.settle(t)
	if st, _ := german.c.State(ctx); st.Seq != 1 {
		t.Fatalf("re-ended previous turn was uploaded: seq %d", st.Seq)
	}

	// Germania then plays and ends its own turn: the Julii are next.
	german.write(t, "save_Autosave   Germania   Turn 1 End.sav", "state after Germania's turn 1")
	german.settle(t)
	if _, err := julii.c.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if len(julii.turns) != 1 {
		t.Fatalf("the Julii should have been given the save, got %d calls", len(julii.turns))
	}
	if st, _ := julii.c.State(ctx); st.Seq != 2 || st.Next != "romans_julii" || st.From != "germans" {
		t.Fatalf("room state: %+v", st)
	}
}

func TestAnotherFactionsTurnEndIsNotUploaded(t *testing.T) {
	ctx := context.Background()
	ts, room := setup(t, "gauls", "germans")
	gaul := newPlayer(t, ts, room.Room, "gauls")
	if _, err := gaul.c.Baseline(ctx); err != nil {
		t.Fatal(err)
	}
	// Gaul's player stays in the game after ending their turn and presses End
	// Turn again during Germania's turn. That autosave is not Gaul's turn.
	gaul.write(t, "save_Autosave   Germania   Turn 1 End.sav", "written on Gaul's machine")
	gaul.settle(t)
	if st, _ := gaul.c.State(ctx); st.Seq != 0 {
		t.Fatalf("another faction's turn end was uploaded: %+v", st)
	}
}

func TestOldAndUnrelatedSavesAreNotUploaded(t *testing.T) {
	ctx := context.Background()
	ts, room := setup(t, "gauls", "germans")
	gaul := newPlayer(t, ts, room.Room, "gauls")

	gaul.write(t, gaulEnd, "from an earlier session") // present before the helper starts
	if _, err := gaul.c.Baseline(ctx); err != nil {
		t.Fatal(err)
	}
	gaul.write(t, "save_my manual save.sav", "manual")
	gaul.write(t, "save_Autosave   Gaul   Turn 2 Start.sav", "start of round")
	gaul.write(t, "notes.txt", "not a save")
	gaul.settle(t)

	if st, _ := gaul.c.State(ctx); st.Seq != 0 {
		t.Fatalf("something was uploaded: %+v", st)
	}
}

func TestAFileStillBeingWrittenIsNotUploadedEarly(t *testing.T) {
	ctx := context.Background()
	ts, room := setup(t, "gauls", "germans")
	gaul := newPlayer(t, ts, room.Room, "gauls")
	if _, err := gaul.c.Baseline(ctx); err != nil {
		t.Fatal(err)
	}

	gaul.write(t, gaulEnd, "half")
	if err := gaul.c.CheckSaves(ctx, gaul.pending); err != nil {
		t.Fatal(err)
	}
	gaul.write(t, gaulEnd, "half and the rest")
	if err := gaul.c.CheckSaves(ctx, gaul.pending); err != nil {
		t.Fatal(err)
	}
	if st, _ := gaul.c.State(ctx); st.Seq != 0 {
		t.Fatal("uploaded while the file was still changing")
	}
	gaul.settle(t)
	if st, _ := gaul.c.State(ctx); st.Seq != 1 || st.Size != len("half and the rest") {
		t.Fatalf("after settling: %+v", st)
	}
}

func TestLateJoinerIsRefusedOnceTheCampaignHasStarted(t *testing.T) {
	ctx := context.Background()
	ts, room := setup(t, "gauls", "germans")
	gaul := newPlayer(t, ts, room.Room, "gauls")
	if _, err := gaul.c.Baseline(ctx); err != nil {
		t.Fatal(err)
	}
	gaul.write(t, gaulEnd, "turn 1")
	gaul.settle(t) // the first turn locks the room

	egypt := newPlayer(t, ts, room.Room, "egypt")
	if _, err := egypt.c.Baseline(ctx); err == nil {
		t.Fatal("a faction outside a started campaign should be refused")
	}
}

func TestHostWritesThePlayersFileAsPlayersJoin(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ts, room := setup(t) // open lobby
	modDir := t.TempDir()
	file := filepath.Join(modDir, PlayersFileName)

	host := &player{dir: t.TempDir(), pending: map[string]fileStamp{}}
	c, err := New(Config{Relay: ts.URL, Room: room.Room, Me: "gauls", SavesDir: host.dir, PlayersFile: file})
	if err != nil {
		t.Fatal(err)
	}
	host.c = c
	if _, err := host.c.Baseline(ctx); err != nil {
		t.Fatal(err)
	}
	go host.c.Lobby(ctx, 20*time.Millisecond)

	read := func() string { b, _ := os.ReadFile(file); return string(b) }
	waitFor := func(what string, ok func(string) bool) {
		t.Helper()
		for i := 0; i < 200; i++ {
			if ok(read()) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s; file is:\n%s", what, read())
	}

	// Alone in the room: the file must not set anything up.
	waitFor("no file written for the host alone", func(s string) bool { return s != "" })
	if strings.Contains(read(), "set_counter") {
		t.Fatalf("one player should not start a campaign:\n%s", read())
	}

	german := newPlayer(t, ts, room.Room, "germans")
	if _, err := german.c.Baseline(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor("second player not written", func(s string) bool {
		return strings.Contains(s, "set_counter mpc_h_gauls 1\r\n") && strings.Contains(s, "set_counter mpc_h_germans 1\r\n") &&
			strings.Contains(s, "set_counter mpc_ready 1\r\n")
	})
	if strings.Contains(read(), "\n\t\tset") && !strings.Contains(read(), "\r\n\t\tset") {
		t.Fatal("the players file must use CRLF line ends")
	}
}

func TestASaveWaitingAtStartIsPickedUp(t *testing.T) {
	ctx := context.Background()
	ts, room := setup(t, "gauls", "germans")
	gaul := newPlayer(t, ts, room.Room, "gauls")
	if _, err := gaul.c.Baseline(ctx); err != nil {
		t.Fatal(err)
	}
	gaul.write(t, gaulEnd, "turn 1")
	gaul.settle(t)

	// Germania starts their helper only now.
	german := newPlayer(t, ts, room.Room, "germans")
	st, err := german.c.Baseline(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := german.c.Handle(ctx, st); err != nil {
		t.Fatal(err)
	}
	if len(german.turns) != 1 {
		t.Fatal("the waiting save was not picked up")
	}
}
