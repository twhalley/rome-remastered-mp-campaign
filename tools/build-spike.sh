#!/usr/bin/env bash
# Builds the engine spike mod into the game's local mods folder.
#
# The two game files the mod has to override (descr_strat.txt and expanded_bi.txt)
# are taken from the local install and patched here, so no game data lives in the repo.
#
# Usage: tools/build-spike.sh
# Override the paths with ROME_INSTALL and ROME_USERDATA if yours differ.
set -euo pipefail

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
install="${ROME_INSTALL:-$HOME/.local/share/Steam/steamapps/common/Total War ROME REMASTERED}"
userdata="${ROME_USERDATA:-$HOME/.local/share/feral-interactive/Total War ROME REMASTERED}"

spike="$repo/spikes/engine-spike"
game_data="$install/share/data/data"
campaign="world/maps/campaign/imperial_campaign"
script_name="mpc_spike_script.txt"
out="$userdata/Mods/My Mods/mpc-engine-spike"

for f in "$game_data/$campaign/descr_strat.txt" "$game_data/text/expanded_bi.txt"; do
	[[ -f "$f" ]] || { echo "Game file not found: $f" >&2; exit 1; }
done

rm -rf "$out"
mkdir -p "$out/data/$campaign" "$out/data/text"

# descr_strat.txt: swap the vanilla script attachment for ours.
# No ", once_only": a once_only script runs when the campaign is created and is
# gone after any save is loaded. Without it the game treats the file as a
# background script and starts it again on every load.
strat_out="$out/data/$campaign/descr_strat.txt"
/usr/bin/sed 's/^tutorial\.txt, once_only/'"$script_name"'/' \
	"$game_data/$campaign/descr_strat.txt" > "$strat_out"
/usr/bin/grep -q "^$script_name" "$strat_out" \
	|| { echo "Could not attach the script in descr_strat.txt" >&2; exit 1; }

# The script must have CRLF line ends, like the game's own scripts. With LF only,
# the parser silently drops some lines (seen on 2.0.5: the line after a command
# such as disable_entire_ui or script_log vanished, breaking message_prompt).
/usr/bin/sed 's/\r$//; s/$/\r/' "$spike/$script_name" > "$out/data/$campaign/$script_name"

# expanded_bi.txt: UTF-16LE with a BOM and CRLF line ends. Append our strings.
{
	iconv -f UTF-16 -t UTF-8 "$game_data/text/expanded_bi.txt"
	printf '\r\n'
	/usr/bin/sed 's/$/\r/' "$spike/strings.txt"
} | iconv -f UTF-8 -t UTF-16LE | { printf '\xff\xfe'; cat; } > "$out/data/text/expanded_bi.txt"

cp "$spike/modinfo.json" "$out/modinfo.json"

# filelist.json: the manifest. The game ignores a mod's files unless they are listed here.
# All three files are on the game's checksum blacklist, so they carry no checksum.
# This matches what the launcher's own "regenerate manifest" writes on patch 2.0.5.
{
	printf '[\n'
	first=1
	while IFS= read -r f; do
		[[ $first -eq 1 ]] || printf ',\n'
		first=0
		printf '\t{\n\t\t"filename": "%s",\n\t\t"checksum": "Blacklisted"\n\t}' "${f//\//\\/}"
	done < <(cd "$out" && /usr/bin/find data -type f | LC_ALL=C sort)
	printf '\n]'
} > "$out/filelist.json"

echo "Built: $out"
echo "Enable \"MPC Engine Spike\" in the launcher's Mod Manager and regenerate its manifest."
