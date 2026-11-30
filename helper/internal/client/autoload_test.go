package client

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeKeys stands in for the game: the third End Turn "works" and the game
// writes its end-of-turn autosave.
type fakeKeys struct {
	mu       sync.Mutex
	dir      string
	focused  bool
	loads    int
	endTurns int
}

func (k *fakeKeys) Focused() bool { k.mu.Lock(); defer k.mu.Unlock(); return k.focused }
func (k *fakeKeys) Load() error   { k.mu.Lock(); defer k.mu.Unlock(); k.loads++; return nil }
func (k *fakeKeys) EndTurn() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.endTurns++
	if k.endTurns == 3 {
		return os.WriteFile(filepath.Join(k.dir, "save_Autosave   Gaul   Turn 1 End.sav"), []byte("x"), 0o644)
	}
	return nil
}

func TestAutoLoadLoadsAndEndsTheTurnOnce(t *testing.T) {
	dir, mod := t.TempDir(), t.TempDir()
	keys := &fakeKeys{dir: dir}
	c, err := New(Config{Relay: "http://unused", Room: "R", Me: "germans", SavesDir: dir,
		LocalFile: filepath.Join(mod, LocalFileName), Keys: keys})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Auto() {
		t.Fatal("auto should be on with a local file and keys")
	}
	got := filepath.Join(dir, "save_MP Autosave   Gaul   Turn 1 End.sav")
	if err := os.WriteFile(got, []byte("campaign"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The game comes to the front a moment later: nothing is pressed before.
	go func() {
		time.Sleep(30 * time.Millisecond)
		keys.mu.Lock()
		keys.focused = true
		keys.mu.Unlock()
	}()
	if err := c.AutoLoad(context.Background(), got, 20*time.Millisecond, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	quick, _ := os.ReadFile(filepath.Join(dir, QuickSaveName))
	if string(quick) != "campaign" {
		t.Errorf("quick save holds %q", quick)
	}
	if keys.loads != 1 || keys.endTurns != 3 {
		t.Errorf("loads %d, end turns %d: want 1 and 3 (none after the autosave appears)", keys.loads, keys.endTurns)
	}
	if st := c.Status(); !st.Auto || st.Activity != "Play your turn, then press End Turn." {
		t.Errorf("status after loading: %+v", st)
	}
}

func TestAutoLoadGivesUpWithoutPressingWhenTheGameIsNotInFront(t *testing.T) {
	dir := t.TempDir()
	keys := &fakeKeys{dir: dir}
	c, _ := New(Config{Relay: "http://unused", Room: "R", Me: "germans", SavesDir: dir,
		LocalFile: filepath.Join(t.TempDir(), LocalFileName), Keys: keys})
	got := filepath.Join(dir, "save_MP x.sav")
	_ = os.WriteFile(got, []byte("campaign"), 0o644)
	if err := c.AutoLoad(context.Background(), got, 20*time.Millisecond, 100*time.Millisecond); err == nil {
		t.Fatal("want an error when the game never comes to the front")
	}
	if keys.loads != 0 || keys.endTurns != 0 {
		t.Errorf("keys were pressed with the game not in front: %d, %d", keys.loads, keys.endTurns)
	}
}

func TestLocalScriptNamesTheFaction(t *testing.T) {
	s := LocalScript("gauls")
	if !strings.Contains(s, "set_counter mpc_auto 1\r\n") || !strings.Contains(s, "set_counter mpc_l_gauls 1\r\n") {
		t.Errorf("got %q", s)
	}
	if strings.Contains(LocalScript(""), "set_counter") {
		t.Error("the shipped file must set nothing")
	}
}
