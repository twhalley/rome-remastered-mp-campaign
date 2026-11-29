# Rome Remastered multiplayer campaign

A multiplayer campaign mod for Total War: ROME REMASTERED. Several human players share one Imperial Campaign and take their turns in order; the game hands control to each of them in turn.

Status: the mod works on Linux in testing (patch 2.0.5). It has not been played by real players yet and is not on the Steam Workshop. A helper program that passes saves between players' machines exists and passes its own tests, but has not been used across two machines; see `helper/README.md`.

## What it does

- At the start of a new campaign it asks, faction by faction, which ones are played by a human. Any number can be, up to all 19 playable factions.
- When a player ends their turn, control passes to the next human faction in turn order. Computer factions in between take their turns as normal.
- Each player gets a "your turn" message. End Turn stays blocked until it is answered.
- Saving and loading work at any point. After a load, a message says whose turn it is.

## Limits you should know about

- **Taxes are set by the game.** Every hand-over puts the incoming faction's towns on automatic tax. Building and recruitment stay under the player's control. The engine offers no way to prevent or undo this.
- **Messages do not open by themselves.** They arrive in the alerts list; pressing End Turn, or clicking the alert, opens the message with its Yes and No buttons.
- **Battles between players are not playable.** Auto-resolve them. The computer fights a defending player's battles.
- **Start the campaign as the Julii.** If nobody plays the Julii, press End Turn once after setup to pass to the first player.
- **Passing the save:** by hand (`VFS/Local/Rome/saves` in the game's user folder), or automatically with the helper in `helper/`.
- **Diplomacy offers interrupt.** When a computer faction makes an offer to a human faction between turns, the game stops and waits for an answer on whichever machine is running those turns.
- **Untested:** Windows and macOS, and real players on separate machines.

## Build and install

The mod is generated from your own game install, so no game files are stored here.

```
tools/build_mod.py
```

This writes the mod to the game's local mods folder (`Mods/My Mods/mp-campaign`). Enable "Multiplayer Campaign" in the launcher's Mod Manager, then start a new Imperial Campaign as the Julii.

On Linux the build also creates a lower-case `my mods` link next to `My Mods`. Without it the game lists the mod as active but ignores its files.

## Repository layout

- `tools/build_mod.py`: generates the mod.
- `helper/`: the save helper and relay (Go).
- `tools/offscreen/game.sh`: runs and drives the game in an invisible session, for testing without taking over the desktop.
- `docs/engine-findings.md`: what the engine does and does not allow, each item tested in play.
- `spikes/`, `tools/build-spike.sh`: the small test mod used to find those answers.

## Prior art

Existing hotseat mods (the TWRR Vanilla Modpack's Online-Hotseat mode, the Hotseat Mod on Nexus, Feral's own example) switch control the same way and leave players to pass saves by hand. None was found that lets two humans fight a campaign battle, or that passes the save automatically.
