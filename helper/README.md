# Save helper and relay

Two small programs that pass the campaign save between players, so nobody has to send files by hand.

- `mpc-helper` runs on each player's computer while they play.
- `mpc-relay` is a server the helpers talk to. One relay serves many groups.

Status: tested with unit tests and by passing a real save between two folders on one machine. Not yet used by two people on two machines, and never run on Windows or macOS.

## How a turn passes

1. A player presses End Turn. The game writes its usual end-of-turn autosave, for example `Autosave Gaul Turn 3 End`.
2. That player's helper sees the new file and uploads it.
3. The helper of whoever plays next downloads it into their saves folder as `MP Autosave Gaul Turn 3 End` and shows a "your turn" notice.
4. The next player loads that save and presses End Turn. The computer factions in between take their turns, then the game hands control to the next player's faction.

Two consequences worth knowing:

- The save is taken at the end of the previous player's turn, so the next player loads into that player's position. The mod hides the map there until the campaign has moved on to their own faction.
- After pressing End Turn, the previous player's own game carries on into the next player's turn, with the map hidden. They can leave it there. The helper only ever sends a player's own end-of-turn autosave, so pressing End Turn again by mistake does no harm to the others.

## Use

The host opens a room:

```
mpc-helper host -relay https://RELAY -me gauls -name Tom
```

It prints a room code. Everyone else joins with it:

```
mpc-helper join -relay https://RELAY -room CODE -me germans -name Anna
```

The host's helper lists the players as they join and writes them into the mod (`mpc_players.txt` in the mod's campaign folder), so a new Multiplayer Campaign starts with the human factions already set and no setup questions. The list is fixed when the first turn is sent; after that only those factions can connect.

Leave the helper running while you play. It remembers the room: next time, run `mpc-helper` with no arguments.

While it runs, the helper serves a status page on your own machine at <http://127.0.0.1:8644>: whether it is connected to the relay, the relay address and room code, the players and their factions, and whose turn it is. It refreshes itself every few seconds. Keep it on a second screen or in a small window beside the game.

### On-screen label

Start the helper with `-overlay` and it shows a small label at the top of the screen, over the game: whose turn it is, what to do next (for example which save to load), the players by name and faction, and whether it is connected. Clicks pass through it. It shows only while the game is the window in front, so it disappears when you switch away or minimise the game; `-overlay-always` keeps it up. Nothing is injected into the game.

- **Windows:** the helper draws the label itself as an always-on-top window. Tested under Wine over the full-screen game, not yet on real Windows. It will sit above a windowed or borderless game; a game in exclusive full-screen mode may cover it.
- **Linux:** the helper starts the desktop's QML runtime (`qml6`) with a built-in label. It needs a Wayland desktop with layer shell (KDE Plasma 6, Sway, Hyprland) and the `layer-shell-qt` QML module. Tested on KDE Plasma 6.
- **macOS:** not available; use the status page.

Options:

- `-overlay`: show the on-screen label while the game is in front.
- `-overlay-always`: keep the label up whatever window is in front.
- `-name NAME`: your name, shown to the other players beside your faction (up to 24 characters).
- `-hud-file PATH`: also keep the status as a few lines of plain text in this file, for an overlay drawn inside the game.
- `-status ADDR`: where the status page listens, or `off`. It shows the room code, so keep it on a local address.

- `-saves DIR`: the game's saves folder. Only the Linux default has been checked against a real install.
- `-mod-campaign-dir DIR` (host): where the mod's campaign folder is, if not in the usual local mods folder.
- `-autosave-regex PATTERN`: which file names count as your end-of-turn autosave. A non-English game needs this.

## Running a relay

```
mpc-relay -listen 127.0.0.1:8643
```

It speaks plain HTTP, so put it behind a proxy that adds TLS, or run it on a private network such as Tailscale and listen only on that address. It holds one save per room, in memory only: a restart forgets every room. Limits: 8 MB per save, 500 rooms, rooms dropped after 14 idle days.

The helper keeps its room code in `session.json` in your user config folder, readable only by you.

## Security notes

- The room code is the only credential. Anyone who has it can read and replace the room's save, so share it only with the players.
- A save file is loaded by the game, and a hostile file could in principle exploit a bug in the game's loader. Only join rooms with people you trust.
- The helper writes only into the saves folder, only files named like saves, and never executes anything it downloads.

## Build

```
cd helper
go test -race ./...
go build -o bin/ ./cmd/...
```
