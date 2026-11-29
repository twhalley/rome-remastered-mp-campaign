# Engine findings (Phase 0)

What Total War: ROME REMASTERED (patch 2.0.5, Linux build 8081527) does and does not allow, tested for this mod. Each spike gets a status and the evidence behind it.

Reference material: Feral's modding repo, <https://github.com/FeralInteractive/romeremastered>. It has no licence file, so nothing from it is copied into this repo; we link to it and write our own scripts.

## Spike status

| # | Question | Status | Result |
|---|---|---|---|
| 1 | Is there a full script command/event/condition reference? | Done | Yes, in Feral's repo under `documentation/feature_guides/scripts/` (`docudemon_commands.txt`, `docudemon_events.txt`, `docudemon_conditions.txt`, `docudemon_romeshell.txt`). The game also regenerates them in `VFS/Local/Rome/documentation` at launch. |
| 2 | Does Feral's `HotseatFactionSelector` example run on this build? | Needs a game session | Installed in `Mods/My Mods/`, not yet run. |
| 3 | Do the hotseat launch options (`multirun`, `command_all`) give a native hotseat? | Needs a game session | |
| 4 | What does `control` break (automanage, taxes, Senate missions, AI building)? | Needs a game session | |
| 5 | Where do `script_log` lines land? | Needs a game session | Docs say `VFS/Local/Rome/logs/scripting_log.txt` with the `verbose_script_logging` option. |
| 6 | Does `GameReloaded` fire, and can the player still save while `disable_entire_ui` is active? | Needs a game session | |
| 7 | Is the `end_of_turn_autosave` option usable as the hand-off save? | Needs a game session | |
| 8 | Linux mod path, file-name case, manifest regeneration | Needs a game session | Path assumed: `~/.local/share/feral-interactive/Total War ROME REMASTERED/Mods/My Mods/`. The example mod has mixed-case file names (`CampaignScript.txt`), which may matter on Linux. |

## Confirmed from the reference and the binary

- **No save or load command** exists for scripts or the console. Saving is a player action.
- **`halt_ai <faction>`** (console) halts the turn sequence just before the named faction's turn. Candidate for a cleaner hand-off point.
- **`control <faction>`** (console) is the only way to switch the local player. Its help text warns the old faction "may not act correctly as ai faction".
- **`go_to_capital <faction>`** moves the camera to a faction's capital, added for hotseat mods.
- **`toggle_automanage <character> <state>`** exists; no command sets tax level.
- **`message_prompt`** gives yes/no prompts; the answer arrives through `ScriptPromptCallback`.
- **`declare_persistent_counter`** values survive save and load.
- **Logging options** go in the launcher's advanced options box: `enable_logging` (writes `logs/message_log.txt`) and `verbose_script_logging` (writes `logs/scripting_log.txt`).
- **Saves** live in `VFS/Local/Rome/saves`; the save header records the active mods and their order.

## Game session checklist

Options go in the launcher's advanced options box, separated by spaces.

**Session A: mod loading and Feral's example**
1. Launch with `enable_logging verbose_script_logging`.
2. In the launcher's Mod Manager, enable "Rome Hotseat". Note whether it appears and whether it asks to regenerate the manifest.
3. Start a new Imperial Campaign as the Julii. Answer the faction prompts with two human factions (Julii and Gauls).
4. Play three turns. For each hand-off, note: did control switch, are settlements on automanage, did taxes change.
5. Save manually once mid-turn, quit to the menu, load the save. Note whether the script carries on.
6. Quit.

Afterwards the logs in `VFS/Local/Rome/logs/` answer spikes 2, 4, 5 and 8.

**Session B: our engine spike**

Build it first with `tools/build-spike.sh`. It fixes two human factions, the Julii and Gaul.
1. Launch with `enable_logging verbose_script_logging`. Disable "Rome Hotseat", enable "MPC Engine Spike", regenerate its manifest if asked.
2. Start a new Imperial Campaign as the Julii and end the turn.
3. A "Hand over to Gaul" prompt should appear with the map locked. Before answering, try to save from the ESC menu. Note whether the save works and whether the prompt can be answered while locked. If the game is stuck, quit from the ESC menu.
4. Answer Yes. Check Gaul's settlements for automanage and tax level, play the turn, end it.
5. On the "Hand over to the Julii" prompt, save, quit to the menu, load that save. Note whether the prompt and the lock come back.
6. Play two more rounds, then quit.

Afterwards `logs/scripting_log.txt` should hold `MPC|` lines; that answers spikes 4, 5 and 6.

**Session C: native hotseat options**
1. Disable the mod. Launch with `multirun`, start a vanilla campaign, end a turn, and note whether a second faction becomes playable.
2. Repeat with `command_all`.
3. Repeat with `end_of_turn_autosave` and check `VFS/Local/Rome/saves` for the autosave.
