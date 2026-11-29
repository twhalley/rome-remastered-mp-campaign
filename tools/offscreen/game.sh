#!/usr/bin/env bash
# Run and drive the game in an invisible private session (Linux, KDE Plasma 6).
#
# Nothing appears on the desktop: a second KWin runs with its virtual backend
# under its own D-Bus, and the game (an X11 program) runs inside it. Steam must
# already be running in the real session.
#
#   game.sh start              launch the game; leaves the launcher window open
#   game.sh shot NAME [x0 y0 x1 y1]
#                              screenshot to $MPC_WORK/NAME.png, plus NAMEs.png
#                              (scaled to 960x540, or the given crop)
#   game.sh click X Y [double] click at game coordinates (2560x1440)
#   game.sh key KEY            press a key, e.g. Escape
#   game.sh type TEXT          type text
#   game.sh stop               close the game and the session
#
# Environment:
#   MPC_DATA_HOME   run the game with this XDG_DATA_HOME, giving it its own
#                   settings, mods and saves (a second "player" on one machine)
#   MPC_GAME_ARGS   launch options (default: enable_logging verbose_script_logging)
#   MPC_WORK        folder for this session's files (default: under XDG_RUNTIME_DIR)
#   MPC_SOCKET      Wayland socket name; give each simultaneous session its own
#
# "stop" closes every running copy of the game, not only this session's.
#
# Useful coordinates and timings are in docs/engine-findings.md.
# Needs: kwin_wayland, dbus-run-session, xdotool, spectacle, python3 with Pillow.
set -euo pipefail

work="${MPC_WORK:-${XDG_RUNTIME_DIR:-/tmp}/mpc-offscreen}"
install="${ROME_INSTALL:-$HOME/.local/share/Steam/steamapps/common/Total War ROME REMASTERED}"
env_file="$work/session.env"
mkdir -p "$work"

in_session() {
	[[ -f "$env_file" ]] || { echo "No session. Run: $0 start" >&2; exit 1; }
	( set -a; . "$env_file"; set +a; unset XAUTHORITY; "$@" )
}

case "${1:-}" in
start)
	rm -f "$env_file"
	cat > "$work/inner.sh" <<EOF
#!/usr/bin/env bash
{ echo "DISPLAY=\$DISPLAY"; echo "WAYLAND_DISPLAY=\$WAYLAND_DISPLAY"; echo "DBUS_SESSION_BUS_ADDRESS=\$DBUS_SESSION_BUS_ADDRESS"; } > "$env_file"
cd "$install" || exit 1
# STEAM_RUNTIME=0 stops the launcher script handing off to steam://rungameid.
export STEAM_RUNTIME=0
${MPC_DATA_HOME:+export XDG_DATA_HOME="$MPC_DATA_HOME"}
exec "./Total War ROME REMASTERED.sh" ${MPC_GAME_ARGS:-enable_logging verbose_script_logging}
EOF
	chmod +x "$work/inner.sh"
	# Never add --replace here: that would take over the real desktop.
	nohup env -u DISPLAY -u WAYLAND_DISPLAY dbus-run-session -- \
		kwin_wayland --virtual --width 2560 --height 1440 --xwayland --socket "${MPC_SOCKET:-mpc-virt}" \
		--no-lockscreen --no-global-shortcuts --no-kactivities --exit-with-session "$work/inner.sh" \
		> "$work/session.log" 2>&1 &
	for _ in $(seq 1 30); do [[ -f "$env_file" ]] && break; sleep 1; done
	[[ -f "$env_file" ]] || { echo "Session did not start; see $work/session.log" >&2; exit 1; }
	echo "Started. Launcher appears after about 15 seconds."
	;;
shot)
	name="${2:?name}"; shift 2
	rm -f "$work/$name.png"
	in_session env QT_QPA_PLATFORM=wayland timeout 20 spectacle -b -n -f -o "$work/$name.png" >/dev/null 2>&1 || true
	[[ -f "$work/$name.png" ]] || { echo "No screenshot (has the game crashed? see $work/session.log)" >&2; exit 1; }
	python3 -I - "$work/$name.png" "$work/${name}s.png" "$@" <<'PY'
import sys
from PIL import Image
im = Image.open(sys.argv[1])
im = im.crop(tuple(int(v) for v in sys.argv[3:7])) if len(sys.argv) > 3 else im.resize((960, 540))
im.save(sys.argv[2])
print(sys.argv[2])
PY
	;;
click)
	x="${2:?x}"; y="${3:?y}"
	# The game ignores instant clicks: hover first, then hold the button briefly.
	in_session xdotool mousemove $((x - 6)) $((y - 3)); sleep 0.4
	in_session xdotool mousemove "$x" "$y"; sleep 0.4
	in_session xdotool mousedown 1; sleep 0.12; in_session xdotool mouseup 1
	if [[ "${4:-}" == double ]]; then sleep 0.12; in_session xdotool mousedown 1; sleep 0.12; in_session xdotool mouseup 1; fi
	sleep 0.8
	;;
key)  in_session xdotool key "${2:?key}" ;;
type) in_session xdotool type --delay 80 "${2:?text}" ;;
stop)
	pkill -TERM -x Rome || true
	rm -f "$env_file"
	;;
*)
	/usr/bin/sed -n '2,28p' "$0" | /usr/bin/sed 's/^# \{0,1\}//'
	exit 1
	;;
esac
