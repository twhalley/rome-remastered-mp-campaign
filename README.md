# Rome Remastered multiplayer campaign

A multiplayer campaign mod for Total War: ROME REMASTERED. Several human players share one Imperial Campaign and take their turns in order; the game hands control to each of them in turn.

Status: the mod works on Linux in testing (patch 2.0.5). It has not been played by real players yet and is not on the Steam Workshop. A helper program that passes saves between players' machines exists and passes its own tests, but has not been used across two machines; see `helper/README.md`.

## What it does

- A new campaign knows who is playing. With the helper, the human factions are whoever has joined the host's room, and there are no setup questions. Without it, the game asks: first by group (Roman houses, Greek and Successor states, barbarian peoples, Africa and the East), then faction by faction inside the groups you said Yes to, with the map hidden until setup is finished. Any number can be human, up to all 19 playable factions. The choice is stored in the save.
- When a player ends their turn, control passes to the next human faction in turn order. Computer factions in between take their turns as normal.
- Each player gets a "your turn" message. End Turn stays blocked until it is answered, and the map is hidden (camera parked at the map's edge and locked) until then.
- Saving and loading work at any point. After a load the map is hidden and a message asks whether you are the player whose turn it was; a different player answers No and presses End Turn to move the campaign on.

## Limits you should know about

- **Taxes are set by the game.** Every hand-over puts the incoming faction's towns on automatic tax. Building and recruitment stay under the player's control. The engine offers no way to prevent or undo this.
- **You do not see the other players move.** Each player takes their turn on their own machine; the others see the result when the turn arrives. The campaign has no network code to show it live.
- **With the helper there is nothing to load or answer.** It loads each received turn with the game's quick-load key and presses End Turn for the previous player, so the game runs on to your turn. It presses keys only while the game is in front, and it uses the quick save slot. Checked on Linux in test sessions; the Windows key presses are written but not yet run on Windows.
- **Without the helper, messages do not open by themselves.** They arrive in the alerts list; pressing End Turn, or clicking the alert, opens the message with its Yes and No buttons.
- **No battle has two human commanders.** On your own turn you fight as usual; when the target is another player's army the computer leads it. This is how the engine is reported to behave and how Feral describe it; it has not been tested here yet.
- **The host always starts as the Julii**, the only faction offered on the campaign screen; who actually plays what is chosen in the setup messages. If nobody plays the Julii, press End Turn once after setup to pass to the first player.
- **With the mod on, the single-player Imperial Campaign is replaced.** Its menu button reads "Multiplayer Campaign". Turn the mod off to play alone, or build with `--separate-campaign` to keep both (see below).
- **Passing the save:** by hand (`VFS/Local/Rome/saves` in the game's user folder), or automatically with the helper in `helper/`.
- **Diplomacy offers interrupt.** When a computer faction makes an offer to a human faction between turns, the game stops and waits for an answer on whichever machine is running those turns.
- **The hidden map is a courtesy, not a lock.** The minimap and the unit and settlement lists still show something.
- **Untested:** Windows and macOS, and real players on separate machines.

## Build and install

The mod is generated from your own game install, so no game files are stored here.

```
tools/build_mod.py
```

This writes the mod to the game's local mods folder (`Mods/My Mods/mp-campaign`). Enable "Multiplayer Campaign" in the launcher's Mod Manager, then choose New Game and Multiplayer Campaign.

`tools/build_mod.py --separate-campaign` instead adds Multiplayer Campaign as its own entry beside the Imperial Campaign. The game looks up maps and terrain by campaign name, so this copies about 220 MB of them into the mod. Its menu entry and campaign screen were checked; a full start with the terrain included has not been run.

On Linux the build also creates a lower-case `my mods` link next to `My Mods`. Without it the game lists the mod as active but ignores its files.

## Repository layout

- `tools/build_mod.py`: generates the mod.
- `helper/`: the save helper and relay (Go). The helper has a lobby page for hosting, joining, picking factions and resuming campaigns. The helper also shows a status page and, with `-overlay`, an on-screen label over the game (Windows and Linux).
- `tools/offscreen/game.sh`: runs and drives the game in an invisible session, for testing without taking over the desktop.
- `docs/play-guide.md`: how to set up and play a session.
- `docs/engine-findings.md`: what the engine does and does not allow, each item tested in play.
- `spikes/`, `tools/build-spike.sh`: the small test mod used to find those answers.

## Prior art

Existing hotseat mods (the TWRR Vanilla Modpack's Online-Hotseat mode, the Hotseat Mod on Nexus, Feral's own example) switch control the same way and leave players to pass saves by hand. None was found that lets two humans fight a campaign battle, or that passes the save automatically.
