// mpc-helper passes the campaign save between players automatically.
//
//	mpc-helper host -relay URL -me gauls     open a room and wait for players
//	mpc-helper join -relay URL -room CODE -me germans
//	mpc-helper                               carry on with the last room
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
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
	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/overlay"
	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/relay"
)

// gameDir guesses the game's user-data folder. Only the Linux path has been
// checked against a real install.
func gameDir() string {
	const name = "Total War ROME REMASTERED"
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(os.Getenv("LOCALAPPDATA"), "Feral Interactive", name)
	case "darwin":
		return filepath.Join(home, "Library/Application Support/Feral Interactive", name)
	default:
		return filepath.Join(home, ".local/share/feral-interactive", name)
	}
}

// session is what the helper remembers between runs.
type session struct {
	Relay string `json:"relay"`
	Room  string `json:"room"`
	Me    string `json:"me"`
	Name  string `json:"name"`
	Saves string `json:"saves"`
	// ModDir is set for the host: the mod's campaign folder, where the list of
	// players is written until the campaign starts.
	ModDir string `json:"modDir,omitempty"`
	Host   bool   `json:"host,omitempty"`
}

func sessionPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "mpc-helper", "session.json")
}

func loadSession() (session, bool) {
	var s session
	data, err := os.ReadFile(sessionPath())
	if err != nil || json.Unmarshal(data, &s) != nil || s.Room == "" {
		return s, false
	}
	return s, true
}

func saveSession(s session) {
	path := sessionPath()
	if path == "" {
		return
	}
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	data, _ := json.MarshalIndent(s, "", "\t")
	// The room code is the only credential, so keep the file private.
	_ = os.WriteFile(path, data, 0o600)
}

func usage() {
	fmt.Fprint(os.Stderr, `mpc-helper passes the campaign save between players.

  mpc-helper host -relay URL -me FACTION -name NAME              open a room
  mpc-helper join -relay URL -room CODE -me FACTION -name NAME   join one
  mpc-helper                                          carry on with your last room

Factions: `+strings.Join(relay.Factions, ", ")+`

The host starts first and gives the others the room code. Once everyone has
joined, the host starts a new Multiplayer Campaign: the game already knows who
is playing. Leave the helper running while you play. When you press End Turn it
sends your turn to the next player; when it is your turn it puts the save in
your saves folder and tells you its name. A status page in your browser shows
the connection, the players and whose turn it is.
`)
	os.Exit(2)
}

func notify(title, body string) {
	fmt.Print("\a")
	if path, err := exec.LookPath("notify-send"); err == nil {
		_ = exec.Command(path, "--app-name=Rome MP campaign", title, body).Start()
	}
}

func fatal(args ...any) {
	fmt.Fprintln(os.Stderr, args...)
	os.Exit(1)
}

func main() {
	mode := "resume"
	args := os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		mode, args = args[0], args[1:]
	}
	if mode != "host" && mode != "join" && mode != "resume" {
		usage()
	}

	fs := flag.NewFlagSet(mode, flag.ExitOnError)
	relayURL := fs.String("relay", "", "relay address, e.g. https://relay.example")
	room := fs.String("room", "", "room code (join)")
	me := fs.String("me", "", "your faction")
	name := fs.String("name", "", "your name, shown to the other players")
	hudFile := fs.String("hud-file", "", "keep a plain-text status in this file, for an in-game overlay such as MangoHud")
	saves := fs.String("saves", "", "the game's saves folder (default: found from the game's usual location)")
	modDir := fs.String("mod-campaign-dir", "", "the mod's campaign folder, where the host's player list is written")
	showOverlay := fs.Bool("overlay", false, "show a small label over the game: connection, players, whose turn")
	overlayAlways := fs.Bool("overlay-always", false, "keep the label on screen even when the game is not the window in front")
	status := fs.String("status", "127.0.0.1:8644", "address of the local status page, or \"off\"")
	auto := fs.Bool("auto", true, "load each received save and move on to your turn by pressing the game's shortcuts for you")
	pattern := fs.String("autosave-regex", "", "file names that count as your end-of-turn autosave (default: the English name of your faction's)")
	_ = fs.Parse(args)

	resumedHost := false
	if mode == "resume" {
		s, ok := loadSession()
		if !ok {
			usage()
		}
		*relayURL, *room, *me = s.Relay, s.Room, s.Me
		if *name == "" {
			*name = s.Name
		}
		if *modDir == "" {
			*modDir = s.ModDir
		}
		resumedHost = s.Host
		if *saves == "" {
			*saves = s.Saves
		}
		fmt.Printf("Carrying on with your last room as %s.\n", s.Me)
	}
	if *relayURL == "" || *me == "" || (mode != "host" && *room == "") {
		usage()
	}
	if *saves == "" {
		*saves = filepath.Join(gameDir(), "VFS/Local/Rome/saves")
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
	logf := func(format string, args ...any) {
		fmt.Printf(time.Now().Format("15:04:05")+"  "+format+"\n", args...)
	}

	// Every player's helper tells the mod which faction is played here; only the
	// host's writes the list of players.
	if *modDir == "" {
		*modDir = filepath.Join(gameDir(), "Mods/My Mods/mp-campaign/data/world/maps/campaign/imperial_campaign")
	}
	haveMod := false
	if info, err := os.Stat(*modDir); err == nil && info.IsDir() {
		haveMod = true
	}
	host := mode == "host" || (mode == "resume" && resumedHost)
	playersFile, localFile := "", ""
	var keys client.Keys
	switch {
	case !*auto:
	case !haveMod:
		logf("Mod folder not found (%s): saves will not load by themselves. Use -mod-campaign-dir to point at it.", *modDir)
	case !overlay.KeysAvailable():
		logf("Cannot press keys on this system (on Linux, install xdotool): saves will not load by themselves.")
	default:
		localFile, keys = filepath.Join(*modDir, client.LocalFileName), overlay.GameKeys{}
	}
	if host && haveMod {
		playersFile = filepath.Join(*modDir, client.PlayersFileName)
	}
	if mode == "host" {
		st, err := client.CreateRoom(ctx, hc, *relayURL, nil)
		if err != nil {
			fatal(err)
		}
		*room = st.Room
		fmt.Printf("Room open. Give the other players this code:\n\n    %s\n\n", st.Room)
		fmt.Printf("They run: mpc-helper join -relay %s -room %s -me THEIR_FACTION\n", *relayURL, st.Room)
		fmt.Println("When everyone is listed below, start a new Multiplayer Campaign in the game.")
		fmt.Println()

		if !haveMod {
			logf("Mod folder not found (%s): the game will ask who is playing instead. Use -mod-campaign-dir to point at it.", *modDir)
		}
	}

	c, err := client.New(client.Config{
		Relay: *relayURL, Room: *room, Me: *me, Name: *name, HUDFile: *hudFile,
		SavesDir: *saves, Pattern: re, HTTP: hc, Log: logf,
		PlayersFile:  playersFile,
		GameRunning:  func() bool { return overlay.GameRunning(*saves) },
		LocalFile:    localFile,
		Keys:         keys,
		LabelVisible: func() bool { return *overlayAlways || overlay.GameFocused() },
		OnMyTurn: func(st relay.State, path string) {
			name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "save_"), ".sav")
			logf("YOUR TURN. %s has finished.", client.PlayerLabel(st, st.From))
			if keys != nil {
				logf("Loading it for you: keep the game in front. (By hand: Ctrl+L, then End Turn.)")
				notify("Your turn", client.PlayerLabel(st, st.From)+" has finished. Your turn loads by itself when the game is in front.")
				return
			}
			logf("In the game: Load Game (the pause menu has it too), choose \"%s\", answer No, then press End Turn.", name)
			notify("Your turn", client.PlayerLabel(st, st.From)+" has finished. Load \""+name+"\", answer No and press End Turn.")
		},
	})
	if err != nil {
		fatal(err)
	}
	saveSession(session{Relay: *relayURL, Room: *room, Me: *me, Name: *name, Saves: *saves, ModDir: *modDir, Host: host})
	feed := ""
	if *status != "off" {
		// Local only: the page shows the room code.
		ln, err := net.Listen("tcp", *status)
		if err != nil {
			logf("Status page not started (%v). Use -status to choose another address.", err)
		} else {
			srv := &http.Server{Handler: c.StatusHandler(), ReadHeaderTimeout: 5 * time.Second}
			go func() { _ = srv.Serve(ln) }()
			defer srv.Close()
			feed = "http://" + ln.Addr().String()
			logf("Status page: %s", feed)
		}
	}
	if *showOverlay {
		err := overlay.Run(ctx, overlay.Source{
			Text:         func() string { t, _ := c.HUD(); return t },
			Highlight:    func() bool { _, mine := c.HUD(); return mine },
			FeedURL:      feed,
			OnlyOverGame: !*overlayAlways,
		})
		if err != nil {
			logf("On-screen label not shown: %v", err)
		} else {
			logf("On-screen label is on. It shows while the game is the window in front.")
		}
	}
	logf("Playing %s. Watching %s", *me, *saves)
	if err := c.Run(ctx); err != nil && ctx.Err() == nil {
		fatal(err)
	}
}
