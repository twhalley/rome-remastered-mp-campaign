// mpc-helper passes the campaign save between players automatically.
//
//	mpc-helper host -relay URL -humans gauls,germans,romans_julii -me gauls
//	mpc-helper join -relay URL -room CODE -me germans
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/client"
	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/relay"
)

// defaultSavesDir guesses where the game keeps campaign saves. Only the Linux
// path has been checked against a real install.
func defaultSavesDir() string {
	const tail = "Total War ROME REMASTERED/VFS/Local/Rome/saves"
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(os.Getenv("LOCALAPPDATA"), "Feral Interactive", filepath.FromSlash(tail))
	case "darwin":
		return filepath.Join(home, "Library/Application Support/Feral Interactive", tail)
	default:
		return filepath.Join(home, ".local/share/feral-interactive", tail)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `mpc-helper passes the campaign save between players.

  mpc-helper host -relay URL -humans FACTION,FACTION,... -me FACTION
  mpc-helper join -relay URL -room CODE -me FACTION

Factions: `+strings.Join(relay.Factions, ", ")+`

Leave it running while you play. When you press End Turn it sends your
end-of-turn autosave to the next player; when it is your turn it puts the save
in your saves folder and tells you its name.
`)
	os.Exit(2)
}

func notify(title, body string) {
	fmt.Print("\a")
	if path, err := exec.LookPath("notify-send"); err == nil {
		_ = exec.Command(path, "--app-name=Rome MP campaign", title, body).Start()
	}
}

func main() {
	if len(os.Args) < 2 || (os.Args[1] != "host" && os.Args[1] != "join") {
		usage()
	}
	mode := os.Args[1]
	fs := flag.NewFlagSet(mode, flag.ExitOnError)
	relayURL := fs.String("relay", "", "relay address, e.g. https://relay.example")
	room := fs.String("room", "", "room code (join)")
	humans := fs.String("humans", "", "comma-separated human factions (host)")
	me := fs.String("me", "", "your faction")
	saves := fs.String("saves", defaultSavesDir(), "the game's saves folder")
	pattern := fs.String("autosave-regex", "", "file names that count as your end-of-turn autosave (default: the English name of your faction's)")
	_ = fs.Parse(os.Args[2:])
	if *relayURL == "" || *me == "" {
		usage()
	}
	var re *regexp.Regexp // nil: the client works it out from the faction
	if *pattern != "" {
		var err error
		if re, err = regexp.Compile(*pattern); err != nil {
			fmt.Fprintln(os.Stderr, "bad -autosave-regex:", err)
			os.Exit(2)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	hc := &http.Client{Timeout: 90 * time.Second}

	if mode == "host" {
		list, err := relay.SortHumans(strings.Split(*humans, ","))
		if err != nil {
			fmt.Fprintln(os.Stderr, "-humans:", err)
			os.Exit(2)
		}
		st, err := client.CreateRoom(ctx, hc, *relayURL, list)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		*room = st.Room
		fmt.Printf("Room created. Give the other players this code:\n\n    %s\n\n", st.Room)
		fmt.Printf("They run: mpc-helper join -relay %s -room %s -me THEIR_FACTION\n\n", *relayURL, st.Room)
	} else if *room == "" {
		usage()
	}

	logf := func(format string, args ...any) {
		fmt.Printf(time.Now().Format("15:04:05")+"  "+format+"\n", args...)
	}
	c, err := client.New(client.Config{
		Relay: *relayURL, Room: *room, Me: *me, SavesDir: *saves, Pattern: re, HTTP: hc, Log: logf,
		OnMyTurn: func(st relay.State, path string) {
			name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "save_"), ".sav")
			logf("YOUR TURN. %s has finished.", st.From)
			logf("In the game: Load Game (the pause menu has it too), choose \"%s\", answer No, then press End Turn.", name)
			notify("Your turn", st.From+" has finished. Load \""+name+"\" and press End Turn.")
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	logf("Playing %s. Watching %s", *me, *saves)
	if err := c.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
