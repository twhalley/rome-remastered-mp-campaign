# Engine findings (Phase 0)

What Total War: ROME REMASTERED (patch 2.0.5, Linux build 8081527) does and does not allow, tested for this mod. Each spike gets a status and the evidence behind it.

Reference material: Feral's modding repo, <https://github.com/FeralInteractive/romeremastered>. It has no licence file, so nothing from it is copied into this repo; we link to it and write our own scripts.

## Spike status

| # | Question | Status | Result |
|---|---|---|---|
| 1 | Is there a full script command/event/condition reference? | Done | Yes, in Feral's repo under `documentation/feature_guides/scripts/` (`docudemon_commands.txt`, `docudemon_events.txt`, `docudemon_conditions.txt`, `docudemon_romeshell.txt`). The game also regenerates them in `VFS/Local/Rome/documentation` at launch. |
| 2 | Does Feral's `HotseatFactionSelector` example run on this build? | Needs a game session | Installed in `Mods/My Mods/`, not yet run. |
| 3 | Do the hotseat launch options (`multirun`, `command_all`) give a native hotseat? | Done | No. See "Confirmed in play". |
| 4 | What does `control` break (automanage, taxes, Senate missions, AI building)? | Needs a game session | |
| 5 | Where do `script_log` lines land? | Needs a game session | Docs say `VFS/Local/Rome/logs/scripting_log.txt` with the `verbose_script_logging` option. |
| 6 | Does `GameReloaded` fire, and can the player still save while `disable_entire_ui` is active? | Needs a game session | |
| 7 | Is the `end_of_turn_autosave` option usable as the hand-off save? | Needs a game session | |
| 8 | Linux mod path, file-name case, manifest regeneration | Needs a game session | Path assumed: `~/.local/share/feral-interactive/Total War ROME REMASTERED/Mods/My Mods/`. The example mod has mixed-case file names (`CampaignScript.txt`), which may matter on Linux. |

## Confirmed in play (29/11/2026, Linux)

- **Linux looks for mods under a lower-case folder.** A file-open trace showed the game reading `Mods/my mods/<mod>/data/...`, while the launcher creates and lists `Mods/My Mods`. Without a lower-case alias (`ln -s "My Mods" "my mods"`) the mod shows as active but none of its files are used. Workshop installs live elsewhere and are untested.
- **A mod needs `filelist.json`.** On 2.0.5 the launcher's regenerated manifest lists only the mod's own files, with lower-case names. Scripts, `descr_strat.txt` and `expanded_bi.txt` are all `"checksum": "Blacklisted"`, so the manifest can be written by the build script.
- **Scripts must use CRLF line ends.** With LF only, the parser silently dropped the line after some commands (`script_log`, `disable_entire_ui`, `monitor_event`, repeated `declare_counter`), which surfaced as "don't recognise this token: {" on `message_prompt`. With CRLF the same script parsed cleanly with correct line numbers.
- **`console_command control <faction>` works from a `FactionTurnStart` monitor.** Ending the Julii turn handed control to Gaul.
- **`message_prompt` arrives as an alert in the message list,** not as a pop-up. The player has to open it to answer.
- **`disable_entire_ui` is the wrong lock.** It stops the player opening the alert, so the prompt can never be answered, while units and buildings on the map stay clickable. Hiding the map between players needs another approach; candidate: `halt_ai <faction>` before the next human's turn, and switch control only after the save is reloaded.
- **Full round trip works.** Julii → Gaul → Julii over one turn, with a hand-over alert answered at each switch and no script errors.
- **A prompt at campaign start works** (turn 0, from the `while` loop), used for the "mod loaded" message.
- **`control` resets settlement management.** Ariminum (governed by Quintus Julius) was set to manual with High taxes; after one Julii → Gaul → Julii round trip it was back to Automanage ticked, "Dynamic policy", tax Low. So every hand-over undoes each player's tax and automanage choices. No script command sets tax level, so this needs a design answer (native hotseat options, or accept and document).
- **A long-running `while` loop blocks all saving.** With the prompt loop alive, manual saves showed "Save failed" and the game wrote no autosaves. With the loop removed and the script running to `end_script`, "Save succeeded". The script must finish and leave only monitors behind.
- **`message_prompt` works inside `monitor_event`** once the file has CRLF line ends; the earlier failure there was the line-ending bug.
- **Pending alerts are not kept in a save.** A campaign saved with the "mod loaded" alert unanswered loaded with "No alerts".
- **A script attached with `, once_only` is dead after any load.** With the vanilla-style `script` / `file.txt, once_only` attachment, loading a save (from the pause menu or the main menu) left no monitors running: the next turn went straight through Gaul under AI control, and the log showed `000 triggers tested by event GameReloaded`.
- **Attached without `once_only`, the script restarts on every load.** This is Feral's "background script" (their `decorative_resources` example uses it). Tested: new campaign, save, load. The script ran again from the top, a persistent counter told it this was a reload, the "Game reloaded" alert appeared, and ending the turn handed control to Gaul as before. Save passing between players rests on this.
- **Reload detection belongs in top-level code,** not a `GameReloaded` monitor: test a persistent counter that the first run sets.
- **The launcher's Regenerate Manifest writes numeric checksums** for our three files; the algorithm is not CRC32, Adler-32 or an MD5/SHA-1 prefix. A hand-written manifest with `"Blacklisted"` entries also loads. Whether a mismatch matters for the "stored mods differ" warning on load is open.
- **No native hotseat from launch options.** Launched with `multirun command_all custom_all` and mods off, a vanilla Julii campaign ran every other faction under AI and came back to the Julii on turn 2. The "hotseat multiplayer" strings in the binary are not reachable this way. `control` switching is the only route, so the management reset has to be designed around.
- **Control must pass at the previous human's `FactionTurnEnd`.** `control F` issued at F's own `FactionTurnStart` makes F the local faction but leaves the game stuck in the AI-turn display with a greyed-out interface. Issued at the previous player's turn end, the next faction's turn starts normally. Tested with humans far apart in the turn order, adjacent (Gaul then Germania), and wrapping into the next round.
- **The real mod's turn cycle works** (4-faction test build): setup questions chained through `ScriptPromptCallback`, first hand-over when nobody plays the Julii, three hand-overs, wrap-around, save during Gaul's turn, load, "Campaign loaded: Gaul to play", next hand-over. No script errors.
- **A pending `message_prompt` blocks End Turn.** Pressing End Turn opens the waiting message instead, so a player cannot skip it.
- **Messages cannot be made to open by themselves.** Three attempts: (1) advisor threads added to `export_descr_advice.txt` and advanced with `advance_advice_thread` ran without error and showed nothing; (2) `select_ui_element end_turn` plus `simulate_mouse_click` right after the prompt does open it on a quiet turn, but crashes the game during loading, re-arms an answered message when used inside a prompt callback, and crashed with "Trying to activate a second image" when Gaul's message was answered; (3) a prompt without the `image` line crashes the game as soon as it is issued.
- **The UI element list scripts can address is the original game's.** It has the tax and governor-policy buttons but nothing for the alerts panel or the Automanage tick box, so a script cannot untick automanage.
- **The game can run in an invisible private session** (`tools/offscreen/game.sh`): `kwin_wayland --virtual --xwayland` under `dbus-run-session`, driven with `xdotool` and `spectacle`. After a crash the launcher shows a "send crash log" dialog that has to be dismissed first.
- **A destroyed human faction is skipped.** With Brutii, Gaul and Germania human, a test hook ran `kill_faction gauls` at the start of round two. The `FactionDestroyed` monitor cleared Gaul's human flag and the Brutii's turn end passed control straight to Germania.
- **The end-of-turn autosave is the hand-off file.** Pressing End Turn writes `save_Autosave   <Faction>   Turn N End.sav` before the turn-end event runs. Loaded, it comes up with that faction still in control; pressing End Turn then runs the computer factions and hands over to the next human. A `Turn N Start` autosave is only written once per round, so it cannot serve.
- **Re-ending a loaded turn rewrites the same autosave** on the loading player's machine, which the helper has to ignore.
- **Diplomacy offers from computer factions open a modal dialog** addressed to the faction currently in control, and the turn sequence waits for it.
- **The engine does have real pop-ups** (Senate mission, faction destroyed), but scripts have no command that raises one.
- **Text files are read at game start, scripts at campaign start or load.** A changed `expanded_bi.txt` needs a restart; a changed script only needs a load.
- **A twelve-round run with three Roman players held up.** Julii, Brutii and Scipii human, driven by a click loop to 266 BC: 28 end-of-turn autosaves in the right order, 57 control switches, no script errors, Senate office and mission messages still arriving.
- **The camera can hide the map.** `snap_strat_camera 3,80` then `inhibit_camera_input true` parks the view at the western map edge; keyboard panning and edge scrolling then do nothing. `inhibit_camera_input false` plus `go_to_capital` restores it. Both are safe in top-level code during a load. The minimap still highlights the faction's regions.
- **Grouped setup works.** A group question answered No jumps past that group's factions; answered Yes it walks through them. Tested both ways.
- **Menu text is set in `data/string_overrides/<lang>.strings`.** Lines like `"Rome.InGame.UI_FERAL_LP_CAMPAIGN" = "Multiplayer Campaign";` replace Feral's interface strings, which live outside the moddable data. Overriding the two Imperial Campaign keys renames its New Game button and panel title.
- **`descr_campaigns.txt` can add a campaign to the New Game menu,** and the entry appears with its own button and title. But the game looks up assets by campaign name with no fallback: without `data/terrain/campaign/<name>/` (113 MB for the Imperial map) it crashes on load with "Filename doesn't exist: ./data/terrain/campaign/mp_campaign/frame/frame.cas". The campaign folder's own artwork (111 MB) is optional for starting. Faction blurbs come from `campaign_descriptions.txt` keys prefixed with the campaign name in capitals, region names from `text/<name>_regions_and_settlement_names.txt`.
- **The Multiplayer menu cannot be extended.** Nothing in the data or docs lets a mod add entries to it; it is the battle lobby.
- **Two copies of the game can run at once on one machine** with the `multirun` launch option, and `XDG_DATA_HOME` gives the second copy its own settings, mods and saves. A fresh profile shows several first-run dialogs.
- **`engage_armies` did not start a battle** when the two armies were far apart (Lucius Julius against Dumnorix of Bibrax from their starting positions); it does not march the attacker there. `console_command diplomatic_stance romans_julii gauls war` did take effect at once.
- **Open: what the pre-battle screen offers a human attacking another human faction.** Not yet reached in testing.
- **`include_script` is the way to pass data into a campaign.** The main script includes `mpc_players.txt` from its own folder; the host's helper rewrites that file before the campaign is started. The included file runs in place, and a file holding only comments is accepted.
- **An included file only sees persistent counters.** `set_counter` on a counter made with `declare_counter` in the main script failed with "Counter mpc_auto doesn't exist"; counters made with `declare_persistent_counter` worked.
- **Auto setup tested in play:** two helpers in a room, new campaign, no questions, one "campaign ready" message, then hand-overs to exactly those two factions.
- **Three copies of the game ran at once** (one visible, two hidden sessions with their own profiles).
- **The game's own label system does not work on desktop.** `show_annotations NAME` opens a full-screen paged panel (`feral_annotations_dialog`, the help viewer from the mobile version) and looks for `data/ui/annotations/NAME.txt`. The desktop game ships no such files and nothing documents their format. Tried from a script with two layouts, an INI-style one built from the field names in the binary (`bubble_direction`, `tooltip_x`, `content_string`) and the tab-separated layout of `ui_overrides/battlegestures.txt`: both times the panel opened, drew a corrupted sprite sheet with no text, and closed cleanly on Escape. The "What's New?" pages are a different, hard-coded dialog. The other candidates are no better: the `Rome.Annotations.*` strings are help callouts fixed to existing interface elements, `ui_indicator` draws shapes without text, and `label_location` is for battles.
- **A desktop overlay works instead.** A Wayland layer-shell window on the overlay layer sits above the full-screen game and passes clicks through (the helper's `-overlay`). The game renders with Vulkan, so a Vulkan-layer overlay such as MangoHud is the other route; not tried, as it is not installed here.
- **Messages cannot be made to open by themselves, fourth attempt.** `descr_event_images.txt` documents `importance high` ("will open immediately they appear on screen"). A mod's copy of that file is used: swapping the accept and decline lines of `script_prompt` swapped the buttons on screen, so the prompt's layout is ours to change. But adding `importance high` to `script_prompt`, in either position, changed nothing: prompts stayed in the alerts list at campaign start, mid-setup and at a turn start.
- **Quick load and End Turn have shortcuts that work from outside.** Ctrl+L loads `save_Quicksave.sav` at once, with no dialog (it does nothing if that file is missing, or at the main menu); Shift+Enter is End Turn. Both are in `descr_shortcuts.txt`. Sent with `xdotool` as held key presses they work, so a helper can replace the quick save with a received turn, load it and move the campaign on. At the main menu, Continue loads the newest save, which is that same file.
- **A second included file can describe the machine, not the campaign.** `mpc_local.txt` is read on every start and load like `mpc_players.txt`. Its counters must be persistent to be visible, so the script clears them before the include; otherwise the previous player's values would arrive inside the save.
- **The script command `move <name>, x, y` moves a character of the faction under local control.** A Julii general ordered from a `FactionTurnStart` monitor ended on the scripted tile (read back from a save). Whether he walked or jumped was not caught on screen. A second `move` in the same monitor, for another faction's general, did not happen and was not logged; the reason is unknown (`tools/build_mod.py --debug-move`).
- **Changing the game program in memory is detected.** In tests with our own code loaded into the game, every such copy shut itself down after about a quarter of an hour ("internal ICX failure" in the system log). This project does not work around that, so nothing here hooks or patches the game.
- **New message types cannot be added.** Appending a name to `descr_event_enums.txt` and giving it an entry in `descr_event_images.txt` fails at start-up with "Event Image DB failed to initialise ... Unknown event string". The list of types is fixed in the program. After such a failure the launcher shows "Fatal Error - Mods Disabled" and empties the enabled-mods list.
- **Full two-copy run-through passed (30/11/2026).** Host and second player as two hidden copies with their own profiles, real helpers, the relay on Tailscale: helper-driven setup with no questions, host's turn sent, second player loaded it and played, turn sent back, host loaded it from the pause menu, answered No, pressed End Turn, and arrived at their own turn two with the map hidden until answered. The host's re-ended Brutii turn was correctly not re-sent. No script errors.
- **Starting a new campaign plays an intro video** that swallows input until skipped with Escape.
- **The game can be driven by `xdotool` on KDE Wayland** (it is an XWayland window at 0,0). Clicks need a hover pause and a held press; see the play-test notes.
- **"Realistic Governance" was on** in the campaign options, which is why towns without a governor could not be managed by hand.
- **`script_log` text reaches no log file.** It goes to stdout only. With `verbose_script_logging`, `logs/scripting_log.txt` records every executed command as `(<script>::<line>) Executing command <name>`, which the helper can read instead.
- **Script files are read when a campaign starts,** so a script change needs a new campaign but not a game restart. `expanded_bi.txt` timing is untested.
- **The game buffers its logs.** They can lag well behind play, so absence of a line mid-session proves nothing.
- **The launcher script refuses to run outside Steam** and relaunches through `steam://rungameid`; setting `STEAM_RUNTIME=0` runs it directly, which is what made tracing possible.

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
