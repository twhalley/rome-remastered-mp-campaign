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
strat_out="$out/data/$campaign/descr_strat.txt"
/usr/bin/sed 's/^tutorial\.txt, once_only/'"$script_name"', once_only/' \
	"$game_data/$campaign/descr_strat.txt" > "$strat_out"
/usr/bin/grep -q "^$script_name, once_only" "$strat_out" \
	|| { echo "Could not attach the script in descr_strat.txt" >&2; exit 1; }

cp "$spike/$script_name" "$out/data/$campaign/$script_name"

# expanded_bi.txt: UTF-16LE with a BOM and CRLF line ends. Append our strings.
{
	iconv -f UTF-16 -t UTF-8 "$game_data/text/expanded_bi.txt"
	printf '\r\n'
	/usr/bin/sed 's/$/\r/' "$spike/strings.txt"
} | iconv -f UTF-8 -t UTF-16LE | { printf '\xff\xfe'; cat; } > "$out/data/text/expanded_bi.txt"

cp "$spike/modinfo.json" "$out/modinfo.json"

echo "Built: $out"
echo "Enable \"MPC Engine Spike\" in the launcher's Mod Manager and regenerate its manifest."
