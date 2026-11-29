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

The host starts a room, naming every human faction:

```
mpc-helper host -relay https://RELAY -humans romans_julii,gauls,germans -me gauls
```

It prints a room code. Everyone else joins with it:

```
mpc-helper join -relay https://RELAY -room CODE -me germans
```

Leave it running while you play. `-saves DIR` points it at a different saves folder; only the Linux default has been checked against a real install. `-autosave-regex` changes which file names count as an end-of-turn autosave, which a non-English game will need.

## Running a relay

```
mpc-relay -listen 127.0.0.1:8643
```

It speaks plain HTTP, so put it behind a proxy that adds TLS, or run it on a private network such as Tailscale and listen only on that address. It holds one save per room, in memory only: a restart forgets every room. Limits: 8 MB per save, 500 rooms, rooms dropped after 14 idle days.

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
