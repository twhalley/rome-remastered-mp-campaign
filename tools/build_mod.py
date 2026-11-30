#!/usr/bin/env python3
"""Build the multiplayer campaign mod from the local game install.

The mod turns the Imperial Campaign into the Multiplayer Campaign (or, with
--separate-campaign, adds it beside the original). The game files it needs are
read from the install and patched here, so no game data is stored in the repository.

Usage:
    tools/build_mod.py                 build into the game's local mods folder
    tools/build_mod.py --out DIR       build somewhere else
    tools/build_mod.py --factions romans_julii,gauls
                                       only ask about these factions (testing)

Engine rules this build respects (see docs/engine-findings.md):
  - scripts need CRLF line ends, or the parser silently drops lines
  - the script is attached without "once_only", so it restarts on every load
  - no long-running loop, or every save fails
  - control passes when the previous human ends their turn; taking it at the
    faction's own turn start locks the game up
"""
from __future__ import annotations

import argparse
import json
import os
import re
import shutil
import sys
from pathlib import Path

HOME = Path.home()
DEFAULT_INSTALL = HOME / ".local/share/Steam/steamapps/common/Total War ROME REMASTERED"
DEFAULT_USERDATA = HOME / ".local/share/feral-interactive/Total War ROME REMASTERED"

SOURCE_CAMPAIGN = "world/maps/campaign/imperial_campaign"
SOURCE_TERRAIN = "terrain/campaign/imperial_campaign"
# With --separate-campaign the mod adds its own campaign under this name and
# leaves the Imperial Campaign alone. Otherwise it takes the Imperial Campaign
# over and relabels its menu button.
SEPARATE_NAME = "mp_campaign"
LANGUAGES = ["en", "de", "es", "fr", "it", "ru", "zh_cn"]
SCRIPT_NAME = "mpc_campaign_script.txt"
# Rewritten by the host's helper with the players who have joined.
PLAYERS_FILE = "mpc_players.txt"
PLAYERS_DEFAULT = (
    "; Rewritten by mpc-helper on the host's machine with the players in the room.\n"
    "; As shipped it sets nothing up, so the game asks who is playing.\n"
)
# Rewritten by each player's helper: which faction is played on this machine.
LOCAL_FILE = "mpc_local.txt"
LOCAL_DEFAULT = (
    "; Rewritten by mpc-helper with the faction played on this machine, so the\n"
    "; helper can load saves and move the campaign on without any questions.\n"
    "; As shipped it sets nothing, and the game asks who is at the keyboard.\n"
)
MOD_FOLDER = "mp-campaign"
NOT_PLAYABLE = {"romans_senate", "slave"}
T = "\t"


# --------------------------------------------------------------------------- game data


def read_utf16(path: Path) -> str:
    return path.read_bytes().decode("utf-16")


def write_utf16(path: Path, text: str) -> None:
    text = text.replace("\r\n", "\n").replace("\n", "\r\n")
    path.write_bytes(b"\xff\xfe" + text.encode("utf-16-le"))


def turn_order(strat: str) -> list[str]:
    """Factions in the order the campaign runs their turns."""
    return re.findall(r"^faction\s+(\w+),", strat, flags=re.M)


def faction_names(expanded_bi: str, factions: list[str]) -> dict[str, str]:
    names = {}
    for f in factions:
        m = re.search(r"^\{" + f.upper() + r"\}[ \t]+(.+?)\s*$", expanded_bi, flags=re.M)
        names[f] = m.group(1) if m else f
    return names


# --------------------------------------------------------------------------- script


def prompt(indent: int, flag: str, result: str, key: str) -> str:
    """A yes/no message. It appears in the alerts list, and End Turn is blocked
    (and opens the message) until the player answers it.

    Two things were tried to make it open by itself and both crash the game:
      - simulating a click on End Turn right after issuing it works on a quiet
        turn, but collides with the game's own turn-start scrolls ("Trying to
        activate a second image") and crashes when the message is answered;
      - leaving out the image line crashes as soon as the message is issued.
    """
    i = T * indent
    return (
        f"{i}message_prompt\n{i}{{\n"
        f"{i}{T}flag_counter {flag}\n{i}{T}result_counter {result}\n\n"
        f"{i}{T}title {key}_TITLE\n{i}{T}body {key}_BODY\n\n"
        f"{i}{T}image adoption\n{i}}}\n"
    )


# Setup asks about whole groups first, so a typical game answers a handful of
# questions instead of nineteen.
GROUPS = [
    ("ROMAN", "the Roman houses", ["romans_julii", "romans_brutii", "romans_scipii"]),
    ("GREEK", "the Greek and Successor states", ["macedon", "seleucid", "greek_cities", "thrace"]),
    ("BARBARIAN", "the barbarian peoples", ["gauls", "germans", "britons", "dacia", "scythia", "spain"]),
    ("EAST", "Africa and the East", ["egypt", "carthage", "parthia", "pontus", "armenia", "numidia"]),
]

# Where the camera is parked while the map is hidden: open Atlantic, far west.
HIDE_AT = "3,80"


def setup_steps(asked: list[str]) -> list[tuple]:
    """The setup questions in order: ("group", id, members) or ("faction", id)."""
    steps: list[tuple] = []
    for gid, _label, members in GROUPS:
        mine = [f for f in members if f in asked]
        if len(mine) > 1:
            steps.append(("group", gid, mine))
        steps.extend(("faction", f) for f in mine)
    return steps


def step_key(step: tuple) -> str:
    return f"MPC_GRP_{step[1]}" if step[0] == "group" else f"MPC_ASK_{step[1].upper()}"


def build_script(order: list[str], asked: list[str], debug_kill: str | None = None, debug_battle: bool = False, debug_move: bool = False) -> str:
    humans = [f for f in order if f not in NOT_PLAYABLE]
    first = order[0]
    steps = setup_steps(asked)
    out: list[str] = []
    w = out.append

    def ask(indent: int, n: int) -> str:
        """The prompt for setup step n, or the end of setup if there is none."""
        i = T * indent
        if n < len(steps):
            return prompt(indent, f"mpc_qf_{n}", f"mpc_qr_{n}", step_key(steps[n]))
        # Setup is over: give the map back.
        return (
            f"{i}set_counter mpc_ready 1\n{i}set_counter mpc_welcomed 1\n"
            f"{i}inhibit_camera_input false\n{i}console_command go_to_capital {first}\n"
            + prompt(indent, "mpc_nf", "mpc_nr", "MPC_READY")
        )

    def hide_map(indent: int) -> str:
        i = T * indent
        return f"{i}snap_strat_camera {HIDE_AT}\n{i}inhibit_camera_input true\n"

    def show_map(indent: int, f: str) -> str:
        i = T * indent
        return f"{i}inhibit_camera_input false\n{i}console_command go_to_capital {f}\n"

    w("script\n")
    w("; Multiplayer campaign. Generated by tools/build_mod.py; do not edit by hand.\n")
    w(";\n; mpc_ready   1 once the players have chosen their factions\n")
    w("; mpc_step    which setup question is being asked\n")
    w("; mpc_h_X     1 if faction X is played by a human\n")
    w("; mpc_cur     turn-order number of the human faction whose turn it is\n")
    w("; mpc_welcomed  1 once the \"campaign ready\" message has been shown\n\n")

    w(f"{T}declare_persistent_counter mpc_ready\n")
    w(f"{T}declare_persistent_counter mpc_step\n")
    w(f"{T}declare_persistent_counter mpc_cur\n")
    w(f"{T}declare_persistent_counter mpc_boot\n")
    w(f"{T}declare_persistent_counter mpc_welcomed\n")
    w(f"{T}declare_persistent_counter mpc_auto\n")
    for f in humans:
        w(f"{T}declare_persistent_counter mpc_h_{f}\n")
        w(f"{T}declare_persistent_counter mpc_l_{f}\n")
    w(f"{T}declare_counter mpc_found\n")
    w(f"{T}declare_counter mpc_nf\n{T}declare_counter mpc_nr\n")
    for n in range(len(steps)):
        w(f"{T}declare_counter mpc_qf_{n}\n{T}declare_counter mpc_qr_{n}\n")
    for f in humans:
        w(f"{T}declare_counter mpc_tf_{f}\n{T}declare_counter mpc_tr_{f}\n")
        w(f"{T}declare_counter mpc_lf_{f}\n{T}declare_counter mpc_lr_{f}\n")
    w("\n")

    # The script runs from the top on a new campaign and again on every load.
    w("; --- setup from the helper: the host's helper lists who has joined -----------\n")
    w("; mpc_players.txt marks those factions human and sets mpc_ready. It can only\n")
    w("; touch persistent counters: an included file does not see the others.\n")
    w("; As shipped it does nothing, and the questions below are asked instead.\n\n")
    w(f"{T}include_script {PLAYERS_FILE}\n\n")
    # mpc_auto and mpc_l_X describe this machine, not the campaign. They have to
    # be persistent for the included file to see them, so they are cleared on
    # every start and load before the local file sets them again.
    w("; --- this machine: mpc_local.txt, written by the helper, says who plays here --\n")
    w("; mpc_auto 1 means the helper loads saves and ends the turn: no questions.\n\n")
    w(f"{T}set_counter mpc_auto 0\n")
    for f in humans:
        w(f"{T}set_counter mpc_l_{f} 0\n")
    w(f"{T}include_script {LOCAL_FILE}\n\n")
    w(f"{T}if I_CompareCounter mpc_ready = 1\n{T}and I_CompareCounter mpc_welcomed = 0\n{T}and I_CompareCounter mpc_auto = 1\n")
    w(f"{T}{T}set_counter mpc_welcomed 1\n{T}end_if\n\n")
    w(f"{T}if I_CompareCounter mpc_ready = 1\n{T}and I_CompareCounter mpc_welcomed = 0\n")
    w(f"{T}{T}set_counter mpc_welcomed 1\n")
    w(prompt(2, "mpc_nf", "mpc_nr", "MPC_READY_AUTO"))
    w(f"{T}end_if\n\n")

    w("; --- setup by questions, resuming where a save left off; map hidden meanwhile -\n\n")
    for n in range(len(steps)):
        w(f"{T}if I_CompareCounter mpc_ready = 0\n{T}and I_CompareCounter mpc_step = {n}\n")
        w(hide_map(2))
        w(ask(2, n))
        w(f"{T}end_if\n\n")

    for n, step in enumerate(steps):
        w(f"{T}monitor_event ScriptPromptCallback I_CompareCounter mpc_qf_{n} == 1\n")
        w(f"{T}{T}set_counter mpc_qf_{n} 0\n")
        if step[0] == "group":
            skip = n + 1 + len(step[2])  # first step after this group's factions
            w(f"{T}{T}if I_CompareCounter mpc_qr_{n} == 1\n{T}{T}{T}set_counter mpc_step {n + 1}\n")
            w(ask(3, n + 1))
            w(f"{T}{T}end_if\n")
            w(f"{T}{T}if I_CompareCounter mpc_qr_{n} == 0\n{T}{T}{T}set_counter mpc_step {skip}\n")
            w(ask(3, skip))
            w(f"{T}{T}end_if\n")
        else:
            w(f"{T}{T}if I_CompareCounter mpc_qr_{n} == 1\n{T}{T}{T}set_counter mpc_h_{step[1]} 1\n{T}{T}end_if\n")
            w(f"{T}{T}set_counter mpc_step {n + 1}\n")
            w(ask(2, n + 1))
        w(f"{T}end_monitor\n\n")

    w("; --- a save was loaded: hide the map and ask who is at the keyboard ----------\n\n")
    for n, f in enumerate(humans, start=1):
        w(f"{T}if I_CompareCounter mpc_ready = 1\n{T}and I_CompareCounter mpc_cur = {n}\n{T}and I_CompareCounter mpc_auto = 0\n")
        w(hide_map(2))
        w(prompt(2, f"mpc_lf_{f}", f"mpc_lr_{f}", f"MPC_LOADED_{f.upper()}"))
        w(f"{T}end_if\n")
        # With the helper: another player's turn stays hidden with no question
        # (the helper presses End Turn); this machine's own turn just carries on.
        w(f"{T}if I_CompareCounter mpc_ready = 1\n{T}and I_CompareCounter mpc_cur = {n}\n{T}and I_CompareCounter mpc_auto = 1\n")
        w(f"{T}and I_CompareCounter mpc_l_{f} = 0\n")
        w(hide_map(2))
        w(f"{T}end_if\n\n")
        # Yes: this is that faction's player, carry on. No: the next player is
        # picking the campaign up; the map stays hidden until their own turn.
        w(f"{T}monitor_event ScriptPromptCallback I_CompareCounter mpc_lf_{f} == 1\n")
        w(f"{T}{T}set_counter mpc_lf_{f} 0\n")
        w(f"{T}{T}if I_CompareCounter mpc_lr_{f} == 1\n")
        w(show_map(3, f))
        w(f"{T}{T}end_if\n{T}end_monitor\n\n")

    w("; --- start of a human turn: map hidden until the player answers --------------\n\n")
    for n, f in enumerate(humans, start=1):
        w(f"{T}monitor_event FactionTurnStart FactionType {f}\n{T}and I_CompareCounter mpc_h_{f} = 1\n")
        w(f"{T}and I_CompareCounter mpc_auto = 0\n")
        w(f"{T}{T}set_counter mpc_cur {n}\n")
        w(hide_map(2))
        w(prompt(2, f"mpc_tf_{f}", f"mpc_tr_{f}", f"MPC_TURN_{f.upper()}"))
        w(f"{T}end_monitor\n\n")
        # With the helper there is no question: this machine's own faction gets
        # the map straight away, anyone else's turn stays hidden.
        w(f"{T}monitor_event FactionTurnStart FactionType {f}\n{T}and I_CompareCounter mpc_h_{f} = 1\n")
        w(f"{T}and I_CompareCounter mpc_auto = 1\n{T}and I_CompareCounter mpc_l_{f} = 1\n")
        w(f"{T}{T}set_counter mpc_cur {n}\n")
        w(show_map(2, f))
        w(f"{T}end_monitor\n\n")
        w(f"{T}monitor_event FactionTurnStart FactionType {f}\n{T}and I_CompareCounter mpc_h_{f} = 1\n")
        w(f"{T}and I_CompareCounter mpc_auto = 1\n{T}and I_CompareCounter mpc_l_{f} = 0\n")
        w(f"{T}{T}set_counter mpc_cur {n}\n")
        w(hide_map(2))
        # A waiting message: while it is unanswered the game will not end the
        # turn, so a second End Turn cannot run this player's copy ahead.
        w(prompt(2, "mpc_nf", "mpc_nr", f"MPC_WAIT_{f.upper()}"))
        w(f"{T}end_monitor\n\n")
        w(f"{T}monitor_event ScriptPromptCallback I_CompareCounter mpc_tf_{f} == 1\n")
        w(f"{T}{T}set_counter mpc_tf_{f} 0\n")
        w(show_map(2, f))
        w(f"{T}end_monitor\n\n")

    w("; --- end of a human turn: pass control to the next human in turn order ------\n\n")
    for f in humans:
        k = humans.index(f)
        after = humans[k + 1:] + humans[:k]
        w(f"{T}monitor_event FactionTurnEnd FactionType {f}\n{T}and I_CompareCounter mpc_h_{f} = 1\n")
        w(f"{T}and I_CompareCounter mpc_ready = 1\n")
        w(f"{T}{T}set_counter mpc_found 0\n")
        for g in after:
            w(f"{T}{T}if I_CompareCounter mpc_found = 0\n{T}{T}and I_CompareCounter mpc_h_{g} = 1\n")
            w(f"{T}{T}{T}console_command control {g}\n{T}{T}{T}set_counter mpc_found 1\n{T}{T}end_if\n")
        w(f"{T}end_monitor\n\n")

    # The host starts as the first faction in turn order. If nobody plays it,
    # its first End Turn passes control to the first human, once.
    w("; --- first turn when nobody plays the starting faction -----------------------\n\n")
    if first in humans:
        w(f"{T}monitor_event FactionTurnEnd FactionType {first}\n{T}and I_CompareCounter mpc_h_{first} = 0\n")
        w(f"{T}and I_CompareCounter mpc_ready = 1\n{T}and I_CompareCounter mpc_boot = 0\n")
        w(f"{T}{T}set_counter mpc_boot 1\n{T}{T}set_counter mpc_found 0\n")
        for g in humans[1:]:
            w(f"{T}{T}if I_CompareCounter mpc_found = 0\n{T}{T}and I_CompareCounter mpc_h_{g} = 1\n")
            w(f"{T}{T}{T}console_command control {g}\n{T}{T}{T}set_counter mpc_found 1\n{T}{T}end_if\n")
        w(f"{T}end_monitor\n\n")

    w("; --- a destroyed faction is no longer a player -------------------------------\n\n")
    for f in humans:
        w(f"{T}monitor_event FactionDestroyed FactionType {f}\n{T}{T}set_counter mpc_h_{f} 0\n{T}end_monitor\n\n")

    w(f"{T}monitor_event ScriptPromptCallback I_CompareCounter mpc_nf == 1\n{T}{T}set_counter mpc_nf 0\n{T}end_monitor\n\n")

    if debug_kill:
        # Test hook: destroy a faction at the start of the next round.
        w(f"; --- TEST ONLY: destroy {debug_kill} -----------------------------------------\n\n")
        w(f"{T}declare_persistent_counter mpc_dbg_killed\n")
        w(f"{T}monitor_event FactionTurnStart FactionType {first}\n{T}and I_CompareCounter mpc_dbg_killed = 0\n")
        w(f"{T}{T}set_counter mpc_dbg_killed 1\n{T}{T}console_command kill_faction {debug_kill}\n{T}end_monitor\n\n")

    if debug_battle:
        # Test hook: once setup is done, put the Julii at war with Gaul and send
        # a Julii general against a Gaulish army, to see what battle is offered.
        w("; --- TEST ONLY: Julii attack Gaul -------------------------------------------\n\n")
        w(f"{T}declare_persistent_counter mpc_dbg_battle\n")
        w(f"{T}monitor_event ScriptPromptCallback I_CompareCounter mpc_ready = 1\n{T}and I_CompareCounter mpc_dbg_battle = 0\n")
        w(f"{T}{T}set_counter mpc_dbg_battle 1\n")
        w(f"{T}{T}console_command diplomatic_stance romans_julii gauls war\n")
        w(f"{T}{T}engage_armies Lucius Julius, Dumnorix of Bibrax\n{T}end_monitor\n\n")

    if debug_move:
        # Test hook: at the start of the Julii's second turn, order a Julii
        # general and a Brutii general to move, to see whether they walk.
        w("; --- TEST ONLY: scripted moves ----------------------------------------------\n\n")
        w(f"{T}declare_persistent_counter mpc_dbg_move\n")
        w(f"{T}monitor_event FactionTurnStart FactionType romans_julii\n{T}and I_CompareCounter mpc_dbg_move = 0\n")
        w(f"{T}{T}set_counter mpc_dbg_move 1\n")
        w(f"{T}{T}move Flavius Julius, 88, 80\n{T}{T}move Tiberius Brutus, 113, 56\n{T}end_monitor\n\n")

    w("end_script\n")
    return "".join(out)


# --------------------------------------------------------------------------- text


def build_strings(names: dict[str, str], humans: list[str], asked: list[str], first: str) -> str:
    lines = []
    for step in setup_steps(asked):
        if step[0] != "group":
            continue
        label = next(g[1] for g in GROUPS if g[0] == step[1])
        members = ", ".join(names[f] for f in step[2])
        lines.append(f"{{MPC_GRP_{step[1]}_TITLE}}\tMultiplayer setup: {label}")
        lines.append(
            f"{{MPC_GRP_{step[1]}_BODY}}\tThe map stays hidden until setup is finished. "
            f"Is any of these played by a human? {members}. "
            "Choose Yes to go through them, No to leave them all to the computer."
        )
    for f in humans:
        n, u = names[f], f.upper()
        lines.append(f"{{MPC_ASK_{u}_TITLE}}\tMultiplayer setup: {n}")
        lines.append(f"{{MPC_ASK_{u}_BODY}}\tWill a human player take {n}? Choose Yes for a player, No to leave it to the computer.")
        lines.append(f"{{MPC_TURN_{u}_TITLE}}\t{n}: your turn")
        lines.append(
            f"{{MPC_TURN_{u}_BODY}}\tIt is the turn of {n}, and the map is hidden. "
            "If you have just ended your own turn, leave the game as it is: your turn has been passed on. "
            f"If the player of {n} is at this keyboard, choose Yes to begin."
        )
        lines.append(f"{{MPC_WAIT_{u}_TITLE}}\tWaiting for {n}")
        lines.append(
            f"{{MPC_WAIT_{u}_BODY}}\tYour turn has been sent. The player of {n} is now taking their turn on their own machine. "
            "Leave the game as it is: your next turn loads by itself when they have finished. "
            "There is nothing to press, and you do not need to answer this message."
        )
        lines.append(f"{{MPC_LOADED_{u}_TITLE}}\tCampaign loaded: {n}")
        lines.append(
            f"{{MPC_LOADED_{u}_BODY}}\tThis save is from the turn of {n}, and the map is hidden. "
            f"Are you playing {n}? Yes: carry on with your turn. "
            "No: you are the next player, so press End Turn to move the campaign on to your faction."
        )
    lines.append("{MPC_READY_AUTO_TITLE}\tMultiplayer campaign ready")
    lines.append(
        "{MPC_READY_AUTO_BODY}\tThe human factions are the players who joined your room; the helper lists them. "
        f"If nobody is playing {names[first]}, press End Turn now to pass to the first player. "
        "Two players cannot command in the same battle: when you attack another player, the computer leads their army."
    )
    lines.append("{MPC_READY_TITLE}\tMultiplayer campaign ready")
    lines.append(
        "{MPC_READY_BODY}\tThe human factions are set. If nobody is playing "
        f"{names[first]}, press End Turn now to pass to the first player. "
        "Two players cannot command in the same battle: when you attack another player, the computer leads their army."
    )
    return "\n".join(lines) + "\n"


# --------------------------------------------------------------------------- build


def crlf(text: str) -> bytes:
    return text.replace("\r\n", "\n").replace("\n", "\r\n").encode("ascii")


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--install", type=Path, default=Path(os.environ.get("ROME_INSTALL", DEFAULT_INSTALL)))
    ap.add_argument("--userdata", type=Path, default=Path(os.environ.get("ROME_USERDATA", DEFAULT_USERDATA)))
    ap.add_argument("--out", type=Path, help="output folder (default: the local mods folder)")
    ap.add_argument("--factions", help="comma-separated factions to ask about (testing only)")
    ap.add_argument(
        "--separate-campaign",
        action="store_true",
        help="add Multiplayer Campaign beside the Imperial Campaign instead of replacing it (about 220 MB)",
    )
    ap.add_argument("--debug-battle", action="store_true", help="after setup, make the Julii attack a Gaulish army (testing only)")
    ap.add_argument("--debug-move", action="store_true", help="at the Julii's second turn, script two generals to move (testing only)")
    ap.add_argument("--debug-kill", metavar="FACTION", help="destroy this faction at the next round start (testing only)")
    args = ap.parse_args()

    data = args.install / "share/data/data"
    src_campaign = data / SOURCE_CAMPAIGN
    src = {
        "strat": src_campaign / "descr_strat.txt",
        "bi": data / "text/expanded_bi.txt",
        "campaigns": data / "descr_campaigns.txt",
        "descriptions": data / "text/campaign_descriptions.txt",
        "regions": data / "text/imperial_campaign_regions_and_settlement_names.txt",
    }
    for p in src.values():
        if not p.is_file():
            print(f"Game file not found: {p}", file=sys.stderr)
            return 1

    strat = src["strat"].read_bytes().decode("latin-1")
    order = turn_order(strat)
    humans = [f for f in order if f not in NOT_PLAYABLE]
    asked = humans
    if args.factions:
        asked = [f for f in humans if f in set(args.factions.split(","))]
        if not asked:
            print("None of --factions is a playable faction", file=sys.stderr)
            return 1

    bi = read_utf16(src["bi"])
    names = faction_names(bi, humans)

    separate = args.separate_campaign
    campaign_name = SEPARATE_NAME if separate else "imperial_campaign"

    mods = args.userdata / "Mods"
    out = args.out or (mods / "My Mods" / MOD_FOLDER)
    if out.exists():
        shutil.rmtree(out)
    camp = out / "data/world/maps/campaign" / campaign_name
    camp.mkdir(parents=True)
    (out / "data/text").mkdir(parents=True)
    (out / "data/string_overrides").mkdir(parents=True)

    # descr_strat.txt: the host always starts as the first faction in turn
    # order, and the script is attached as a background script.
    first = order[0]
    playable = (
        f"playable\r\n\t{first}\r\nend\r\nunlockable\r\n"
        + "".join(f"\t{f}\r\n" for f in humans if f != first)
        + "end\r\n"
    )
    strat, n = re.subn(r"playable\r?\n.*?end\r?\nunlockable\r?\n.*?end\r?\n", lambda _: playable, strat, count=1, flags=re.S)
    if n != 1:
        print("Could not rewrite the playable list in descr_strat.txt", file=sys.stderr)
        return 1
    strat, n = re.subn(r"^tutorial\.txt, once_only", SCRIPT_NAME, strat, count=1, flags=re.M)
    if n != 1:
        print("Could not attach the script in descr_strat.txt", file=sys.stderr)
        return 1

    if separate:
        # A campaign of its own needs every file the game looks up by campaign
        # name: the campaign folder with its artwork, the terrain folder, the
        # faction blurbs and the region names. Leaving the artwork out starts
        # fine but leaving the terrain out crashes on load. About 220 MB.
        for f in sorted(src_campaign.iterdir()):
            if f.is_file():
                shutil.copyfile(f, camp / f.name)
        shutil.copytree(data / SOURCE_TERRAIN, out / "data/terrain/campaign" / campaign_name)
        strat, n = re.subn(r"^(campaign\s+)imperial_campaign", lambda m: m.group(1) + campaign_name, strat, count=1, flags=re.M)
        if n != 1:
            print("Could not rename the campaign in descr_strat.txt", file=sys.stderr)
            return 1

        campaigns = src["campaigns"].read_bytes().decode("latin-1").replace("\r\n", "\n")
        entry = (
            "\t{\n"
            '\t\t"menu": "UI_MPC_CAMPAIGN_MENU",\n'
            '\t\t"title": "UI_MPC_CAMPAIGN",\n'
            f'\t\t"folder": "{campaign_name}",\n\n'
            '\t\t"features":\n\t\t{\n'
            '\t\t\t"loyalty":  false,\n\t\t\t"religion": false,\n\n\t\t\t"rebel merchants": true,\n'
            "\t\t},\n\t},\n"
        )
        close = campaigns.rfind("],")
        if close < 0:
            print("Could not find the end of the campaign list in descr_campaigns.txt", file=sys.stderr)
            return 1
        campaigns = campaigns[:close] + entry + campaigns[close:]
        (out / "data/descr_campaigns.txt").write_bytes(campaigns.replace("\n", "\r\n").encode("latin-1"))

        descriptions = read_utf16(src["descriptions"])
        ours = [
            line.replace("{IMPERIAL_CAMPAIGN_", "{" + campaign_name.upper() + "_", 1)
            for line in descriptions.replace("\r\n", "\n").split("\n")
            if line.startswith("{IMPERIAL_CAMPAIGN_")
        ]
        write_utf16(out / "data/text/campaign_descriptions.txt", descriptions.rstrip() + "\n\n" + "\n".join(ours) + "\n")
        shutil.copyfile(src["regions"], out / "data/text" / f"{campaign_name}_regions_and_settlement_names.txt")
        menu_key, title_key = "UI_MPC_CAMPAIGN_MENU", "UI_MPC_CAMPAIGN"
    else:
        # The Imperial Campaign's own menu button and panel title.
        menu_key, title_key = "UI_FERAL_LP_CAMPAIGN", "UI_FERAL_CAMPAIGN"

    (camp / "descr_strat.txt").write_bytes(strat.encode("latin-1"))
    (camp / SCRIPT_NAME).write_bytes(crlf(build_script(order, asked, args.debug_kill, args.debug_battle, args.debug_move)))
    (camp / PLAYERS_FILE).write_bytes(crlf(PLAYERS_DEFAULT))
    (camp / LOCAL_FILE).write_bytes(crlf(LOCAL_DEFAULT))

    # Feral's interface strings are overridden per language, in data/string_overrides.
    overrides = (
        f'"Rome.InGame.{menu_key}" = "Multiplayer Campaign";\r\n'
        f'"Rome.InGame.{title_key}" = "MULTIPLAYER CAMPAIGN";\r\n'
    )
    for lang in LANGUAGES:
        (out / "data/string_overrides" / f"{lang}.strings").write_bytes(overrides.encode("utf-8"))

    write_utf16(out / "data/text/expanded_bi.txt", bi.rstrip() + "\n\n" + build_strings(names, humans, asked, order[0]))

    modinfo = {
        "Description": "Multiplayer Campaign, started from the New Game menu. Players take turns on the "
        "Imperial Campaign map; the game hands control to each human faction in turn order.",
        "Mod Name": "Multiplayer Campaign",
        "Preview Image": "",
        "Supports Alex": False,
        "Supports BI": False,
        "Supports Rome": True,
        "Tags": [],
        "Visibility": 0,
        "Workshop ID": 0,
    }
    (out / "modinfo.json").write_text(json.dumps(modinfo, indent="\t") + "\n")

    files = sorted(p.relative_to(out).as_posix() for p in (out / "data").rglob("*") if p.is_file())
    manifest = [{"filename": f, "checksum": "Blacklisted"} for f in files]
    (out / "filelist.json").write_text(json.dumps(manifest, indent="\t").replace("/", "\\/"))

    # On Linux the game reads local mods through a lower-case folder name.
    if not args.out and sys.platform.startswith("linux"):
        for real, alias in (("My Mods", "my mods"), ("Local Mods", "local mods")):
            link = mods / alias
            if (mods / real).is_dir() and not link.exists():
                link.symlink_to(real)

    print(f"Built: {out}")
    print(f"Turn order: {', '.join(order)}")
    print(f"Setup asks about: {', '.join(asked)} ({len(setup_steps(asked))} questions at most)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
