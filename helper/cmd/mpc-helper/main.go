// mpc-helper passes the campaign save between players automatically.
//
//	mpc-helper host -relay URL -me gauls     open a room and wait for players
//	mpc-helper join -relay URL -room CODE -me germans
//	mpc-helper                               carry on with the last room
package main

import (
	"context"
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
	"syscall"
	"time"

	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/client"
	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/lobby"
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

func storePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "mpc-helper", "campaigns.json")
}

// openBrowser shows a page in the player's browser, if it can.
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func usage() {
	fmt.Fprint(os.Stderr, `mpc-helper passes the campaign save between players.

  mpc-helper                                          open the lobby page in your browser
  mpc-helper host -relay URL -me FACTION -name NAME              open a room straight away
  mpc-helper join -relay URL -room CODE -me FACTION -name NAME   join one straight away

Factions: `+strings.Join(relay.Factions, ", ")+`

The lobby page lets you host, join, pick a faction, say you are ready and come
back to a campaign later. Leave the helper running while you play: when you
press End Turn it sends your turn to the next player, and when it is your turn
it loads the save for you.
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
	mode := "lobby"
	args := os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		mode, args = args[0], args[1:]
	}
	if mode != "host" && mode != "join" && mode != "lobby" {
		usage()
	}

	fs := flag.NewFlagSet(mode, flag.ExitOnError)
	relayURL := fs.String("relay", "", "relay address, e.g. http://host:8643")
	room := fs.String("room", "", "room code (join)")
	me := fs.String("me", "", "your faction")
	name := fs.String("name", "", "your name, shown to the other players")
	title := fs.String("title", "", "a name for the campaign (host)")
	hudFile := fs.String("hud-file", "", "keep a plain-text status in this file, for an in-game overlay such as MangoHud")
	saves := fs.String("saves", "", "the game's saves folder (default: found from the game's usual location)")
	modDir := fs.String("mod-campaign-dir", "", "the mod's campaign folder (default: found from the game's usual location)")
	showOverlay := fs.Bool("overlay", false, "show a small label over the game: connection, players, whose turn")
	overlayAlways := fs.Bool("overlay-always", false, "keep the label on screen even when the game is not the window in front")
	status := fs.String("status", "127.0.0.1:8644", "address of the helper's own page")
	noBrowser := fs.Bool("no-browser", false, "do not open the page in a browser")
	fresh := fs.Bool("new", false, "start at the lobby instead of carrying on with the last campaign")
	auto := fs.Bool("auto", true, "load each received save and move on to your turn by pressing the game's shortcuts for you")
	pattern := fs.String("autosave-regex", "", "file names that count as your end-of-turn autosave (default: the English name of your faction's)")
	store := fs.String("campaigns-file", storePath(), "where your campaigns are remembered")
	_ = fs.Parse(args)

	if mode == "host" && (*relayURL == "" || *me == "") || mode == "join" && (*relayURL == "" || *me == "" || *room == "") {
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logf := func(format string, args ...any) {
		fmt.Printf(time.Now().Format("15:04:05")+"  "+format+"\n", args...)
	}

	// Every player's helper tells the mod which faction is played here; the
	// host's also writes the list of players.
	if *modDir == "" {
		*modDir = filepath.Join(gameDir(), "Mods/My Mods/mp-campaign/data/world/maps/campaign/imperial_campaign")
	}
	if info, err := os.Stat(*modDir); err != nil || !info.IsDir() {
		logf("Mod folder not found (%s): the game will ask its questions. Use -mod-campaign-dir to point at it.", *modDir)
		*modDir = ""
	}
	var keys client.Keys
	switch {
	case !*auto || *modDir == "":
	case !overlay.KeysAvailable():
		logf("Cannot press keys on this system (on Linux, install xdotool): saves will not load by themselves.")
	default:
		keys = overlay.GameKeys{}
	}

	m, err := lobby.New(lobby.Options{
		StorePath: *store, SavesDir: *saves, ModDir: *modDir, HUDFile: *hudFile, Keys: keys, Pattern: re,
		HTTP: &http.Client{Timeout: 90 * time.Second}, Log: logf, Notify: notify,
		LabelVisible: func() bool { return *overlayAlways || overlay.GameFocused() },
		GameRunning:  func() bool { return overlay.GameRunning(*saves) },
		DefaultRelay: *relayURL, DefaultName: *name,
	})
	if err != nil {
		fatal(err)
	}
	defer m.Close()

	switch mode {
	case "host":
		if err := m.Host(ctx, *relayURL, *title, *me, *name); err != nil {
			fatal(err)
		}
	case "join":
		if err := m.Join(ctx, *relayURL, *room, *me, *name); err != nil {
			fatal(err)
		}
	default:
		if !*fresh {
			if found, err := m.ResumeLatest(ctx); err != nil {
				logf("Could not carry on with your last campaign: %v", err)
			} else if found {
				logf("Carrying on with your last campaign.")
			}
		}
	}

	// Local only: the page shows room codes and can act for the player.
	ln, err := net.Listen("tcp", *status)
	if err != nil {
		fatal(fmt.Sprintf("could not open the helper's page on %s: %v (use -status to choose another address)", *status, err))
	}
	srv := &http.Server{Handler: m.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	feed := "http://" + ln.Addr().String()
	logf("Lobby and status page: %s", feed)
	if mode == "lobby" && !*noBrowser {
		openBrowser(feed)
	}

	if *showOverlay {
		err := overlay.Run(ctx, overlay.Source{
			Text:         func() string { t, _ := m.HUD(); return t },
			Highlight:    func() bool { _, mine := m.HUD(); return mine },
			FeedURL:      feed,
			OnlyOverGame: !*overlayAlways,
		})
		if err != nil {
			logf("On-screen label not shown: %v", err)
		} else {
			logf("On-screen label is on. It shows while the game is the window in front.")
		}
	}
	<-ctx.Done()
}
