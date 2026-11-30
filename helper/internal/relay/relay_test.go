package relay

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestServer(t *testing.T, opt Options) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(New(opt))
	t.Cleanup(ts.Close)
	return ts
}

func createRoom(t *testing.T, ts *httptest.Server, humans ...string) State {
	t.Helper()
	body, _ := json.Marshal(map[string][]string{"humans": humans})
	resp, err := http.Post(ts.URL+"/v1/rooms", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %s", resp.Status)
	}
	var st State
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func put(t *testing.T, url string, body []byte) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPut, url, bytes.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestSortHumansUsesTurnOrder(t *testing.T) {
	got, err := SortHumans([]string{"germans", "romans_julii", "gauls"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "romans_julii,gauls,germans" {
		t.Fatalf("got %v", got)
	}
	for _, bad := range [][]string{{"gauls", "gauls"}, {"gauls", "atlantis"}, {"gauls", "slave"}} {
		if _, err := SortHumans(bad); err == nil {
			t.Errorf("SortHumans(%v) should fail", bad)
		}
	}
}

func TestNextHumanWrapsAround(t *testing.T) {
	h := []string{"romans_julii", "gauls", "germans"}
	for from, want := range map[string]string{"romans_julii": "gauls", "gauls": "germans", "germans": "romans_julii", "egypt": ""} {
		if got := NextHuman(h, from); got != want {
			t.Errorf("NextHuman(%s) = %q, want %q", from, got, want)
		}
	}
}

func TestUploadThenDownload(t *testing.T) {
	ts := newTestServer(t, DefaultOptions())
	st := createRoom(t, ts, "gauls", "germans")
	base := ts.URL + "/v1/rooms/" + st.Room

	resp, _ := http.Get(base + "/save")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("download before any upload: %s", resp.Status)
	}
	resp.Body.Close()

	save := []byte("pretend campaign save")
	resp = put(t, base+"/save?from=gauls&name=save_Autosave%20%20%20Gaul%20%20%20Turn%201%20End.sav", save)
	var after State
	_ = json.NewDecoder(resp.Body).Decode(&after)
	resp.Body.Close()
	if after.Seq != 1 || after.Next != "germans" || after.From != "gauls" || after.Size != len(save) {
		t.Fatalf("state after upload: %+v", after)
	}

	resp, _ = http.Get(base + "/save")
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(got, save) || resp.Header.Get("X-Mpc-Sha256") != after.SHA256 {
		t.Fatalf("downloaded save does not match the upload")
	}
}

func TestUploadIsRejected(t *testing.T) {
	opt := DefaultOptions()
	opt.MaxSaveBytes = 16
	ts := newTestServer(t, opt)
	st := createRoom(t, ts, "gauls", "germans")
	base := ts.URL + "/v1/rooms/" + st.Room

	cases := map[string]struct {
		url  string
		body string
		want int
	}{
		"faction not in room": {base + "/save?from=egypt&name=save_a.sav", "x", http.StatusBadRequest},
		"path in name":        {base + "/save?from=gauls&name=save_..%2F..%2Fevil.sav", "x", http.StatusBadRequest},
		"not a save name":     {base + "/save?from=gauls&name=notes.txt", "x", http.StatusBadRequest},
		"empty":               {base + "/save?from=gauls&name=save_a.sav", "", http.StatusBadRequest},
		"too large":           {base + "/save?from=gauls&name=save_a.sav", strings.Repeat("x", 17), http.StatusRequestEntityTooLarge},
		"unknown room":        {ts.URL + "/v1/rooms/AAAAAAAAAAAAAAAAAAAAAAAAAA/save?from=gauls&name=save_a.sav", "x", http.StatusNotFound},
	}
	for name, c := range cases {
		resp := put(t, c.url, []byte(c.body))
		resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Errorf("%s: got %s, want %d", name, resp.Status, c.want)
		}
	}
}

func TestWaitReturnsWhenASaveArrives(t *testing.T) {
	ts := newTestServer(t, DefaultOptions())
	st := createRoom(t, ts, "gauls", "germans")
	base := ts.URL + "/v1/rooms/" + st.Room

	done := make(chan State, 1)
	go func() {
		resp, err := http.Get(base + "/wait?after=0")
		if err != nil {
			return
		}
		defer resp.Body.Close()
		var s State
		_ = json.NewDecoder(resp.Body).Decode(&s)
		done <- s
	}()
	time.Sleep(100 * time.Millisecond)
	put(t, base+"/save?from=germans&name=save_a.sav", []byte("x")).Body.Close()

	select {
	case s := <-done:
		if s.Seq != 1 || s.Next != "gauls" {
			t.Fatalf("wait returned %+v", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("wait did not return after an upload")
	}
}

func TestWaitTimesOutWithCurrentState(t *testing.T) {
	opt := DefaultOptions()
	opt.WaitTimeout = 50 * time.Millisecond
	ts := newTestServer(t, opt)
	st := createRoom(t, ts, "gauls", "germans")
	resp, err := http.Get(ts.URL + "/v1/rooms/" + st.Room + "/wait?after=0")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var s State
	_ = json.NewDecoder(resp.Body).Decode(&s)
	if resp.StatusCode != http.StatusOK || s.Seq != 0 {
		t.Fatalf("got %s %+v", resp.Status, s)
	}
}

func TestIdleRoomsAreDroppedAndRoomLimitHolds(t *testing.T) {
	opt := DefaultOptions()
	opt.MaxRooms = 1
	opt.RoomTTL = time.Hour
	srv := New(opt)
	clock := time.Now()
	srv.now = func() time.Time { return clock }
	ts := httptest.NewServer(srv)
	defer ts.Close()

	createRoom(t, ts, "gauls", "germans")
	body, _ := json.Marshal(map[string][]string{"humans": {"gauls", "germans"}})
	resp, _ := http.Post(ts.URL+"/v1/rooms", "application/json", bytes.NewReader(body))
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("second room with MaxRooms=1: %s", resp.Status)
	}
	clock = clock.Add(2 * time.Hour)
	createRoom(t, ts, "gauls", "germans") // the idle room has been dropped
}

func postJoin(t *testing.T, base, faction string) (*http.Response, State) {
	t.Helper()
	resp, err := http.Post(base+"/join?faction="+faction, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var st State
	_ = json.NewDecoder(resp.Body).Decode(&st)
	return resp, st
}

func TestLobbyFillsUpThenLocksOnFirstTurn(t *testing.T) {
	ts := newTestServer(t, DefaultOptions())
	st := createRoom(t, ts) // no factions: an open lobby
	base := ts.URL + "/v1/rooms/" + st.Room
	if len(st.Humans) != 0 || st.Locked {
		t.Fatalf("new lobby: %+v", st)
	}

	postJoin(t, base, "germans")
	resp := put(t, base+"/save?from=germans&name=save_a.sav", []byte("x"))
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("upload with one player: %s", resp.Status)
	}

	postJoin(t, base, "romans_julii")
	_, st = postJoin(t, base, "germans") // joining twice changes nothing
	if strings.Join(st.Humans, ",") != "romans_julii,germans" {
		t.Fatalf("humans after joins: %v", st.Humans)
	}
	if resp, _ := postJoin(t, base, "atlantis"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown faction joined: %s", resp.Status)
	}

	put(t, base+"/save?from=romans_julii&name=save_a.sav", []byte("x")).Body.Close()
	resp2, _ := http.Get(base)
	_ = json.NewDecoder(resp2.Body).Decode(&st)
	resp2.Body.Close()
	if !st.Locked || st.Next != "germans" {
		t.Fatalf("after first turn: %+v", st)
	}

	// The campaign has begun: a new faction is refused, a known one may reconnect.
	if resp, _ := postJoin(t, base, "gauls"); resp.StatusCode != http.StatusConflict {
		t.Fatalf("late joiner: %s", resp.Status)
	}
	if resp, _ := postJoin(t, base, "germans"); resp.StatusCode != http.StatusOK {
		t.Fatalf("reconnect: %s", resp.Status)
	}
}

func TestPlayerNamesAreKeptAndCleaned(t *testing.T) {
	ts := newTestServer(t, DefaultOptions())
	st := createRoom(t, ts)
	base := ts.URL + "/v1/rooms/" + st.Room

	postJoin(t, base, "gauls&name=Tom")
	_, st = postJoin(t, base, "germans&name=%20%20A%0Avery%09%20long%20name%20that%20goes%20on%20and%20on%20")
	if st.Names["gauls"] != "Tom" {
		t.Fatalf("names: %v", st.Names)
	}
	if got := st.Names["germans"]; got != "A very long name that go" || len([]rune(got)) > 24 {
		t.Fatalf("cleaned name = %q", got)
	}
	// Reconnecting without a name keeps the old one; with a name it changes.
	_, st = postJoin(t, base, "gauls")
	if st.Names["gauls"] != "Tom" {
		t.Fatalf("name lost on reconnect: %v", st.Names)
	}
	_, st = postJoin(t, base, "gauls&name=Thomas")
	if st.Names["gauls"] != "Thomas" {
		t.Fatalf("name not updated: %v", st.Names)
	}
}

func TestPresenceIsReportedAndExpires(t *testing.T) {
	srv := New(DefaultOptions())
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	srv.now = func() time.Time { return now }
	ts := httptest.NewServer(srv)
	defer ts.Close()
	room := createRoom(t, ts, "gauls", "germans")

	state := func(query string) State {
		t.Helper()
		resp, err := http.Get(ts.URL + "/v1/rooms/" + room.Room + query)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var st State
		if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	if st := state("?me=gauls&game=1"); strings.Join(st.InGame, ",") != "gauls" {
		t.Fatalf("after gauls report: %v", st.InGame)
	}
	state("?me=egypt&game=1") // not a player: ignored
	if st := state("?me=germans&game=1"); strings.Join(st.InGame, ",") != "gauls,germans" {
		t.Fatalf("both in: %v", st.InGame)
	}
	if st := state("?me=germans&game=0"); strings.Join(st.InGame, ",") != "gauls" {
		t.Fatalf("germans left: %v", st.InGame)
	}
	now = now.Add(presenceTTL + time.Second)
	if st := state(""); len(st.InGame) != 0 {
		t.Fatalf("stale report should expire: %v", st.InGame)
	}
}

func TestOnlyThePlayerWhoseTurnItIsCanUpload(t *testing.T) {
	ts := newTestServer(t, DefaultOptions())
	room := createRoom(t, ts, "gauls", "germans")
	base := ts.URL + "/v1/rooms/" + room.Room
	if resp := put(t, base+"/save?from=gauls&name=save_a.sav", []byte("one")); resp.StatusCode != http.StatusOK {
		t.Fatalf("first turn: %s", resp.Status)
	}
	// A stray End Turn on the Gaul's machine must not replace the campaign.
	if resp := put(t, base+"/save?from=gauls&name=save_a.sav", []byte("two")); resp.StatusCode != http.StatusConflict {
		t.Fatalf("out of turn: %s", resp.Status)
	}
	if resp := put(t, base+"/save?from=germans&name=save_b.sav", []byte("three")); resp.StatusCode != http.StatusOK {
		t.Fatalf("in turn: %s", resp.Status)
	}
}

func TestFactionOwnershipReadyAndLeave(t *testing.T) {
	ts := newTestServer(t, DefaultOptions())
	room := createRoom(t, ts)
	base := ts.URL + "/v1/rooms/" + room.Room
	post := func(path string) (int, State) {
		t.Helper()
		resp, err := http.Post(base+path, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var st State
		_ = json.NewDecoder(resp.Body).Decode(&st)
		return resp.StatusCode, st
	}
	if code, _ := post("/join?faction=gauls&name=Tom&player=aaa"); code != http.StatusOK {
		t.Fatalf("join: %d", code)
	}
	if code, _ := post("/join?faction=gauls&name=Eve&player=bbb"); code != http.StatusConflict {
		t.Fatalf("taking another player's faction: %d", code)
	}
	if code, _ := post("/ready?faction=gauls&player=bbb&ready=1"); code != http.StatusConflict {
		t.Fatalf("ready for another player's faction: %d", code)
	}
	if code, st := post("/ready?faction=gauls&player=aaa&ready=1"); code != http.StatusOK || strings.Join(st.Ready, ",") != "gauls" {
		t.Fatalf("ready: %d %v", code, st.Ready)
	}
	if code, st := post("/join?faction=gauls&player=aaa"); code != http.StatusOK || st.Names["gauls"] != "Tom" {
		t.Fatalf("rejoin keeps the name: %d %v", code, st.Names)
	}
	if code, st := post("/leave?faction=gauls&player=aaa"); code != http.StatusOK || len(st.Humans) != 0 || len(st.Ready) != 0 {
		t.Fatalf("leave: %d %+v", code, st)
	}
	if code, _ := post("/join?faction=gauls&player=bbb"); code != http.StatusOK {
		t.Fatalf("a freed faction can be taken: %d", code)
	}
}
