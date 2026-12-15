#!/usr/bin/env bash
# Run on a Ryoku host with Xvfb, niri, wtype, Python 3 and Quickshell.
set -euo pipefail
ui=$(realpath "$(dirname "$0")/..")
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT

cat > "$tmp/oni-helper" <<'BRIDGE'
#!/usr/bin/env python3
import json, pathlib, sys

assert sys.argv[1:] == ["ui"]
frame = {"on": True, "seq": 1, "surface": "composer",
         "anchor": {"kind": "pointer", "x": 400, "y": 300, "output": "winit"}}
print(json.dumps({"frame": frame}), flush=True)
call = json.loads(input())
assert call["method"] == "oni.helper.run"
assert call["args"] == {"action": "ask", "prompt": "Hello Oni"}
print(json.dumps({"id": call["id"], "ok": True, "value": {"page": 0}}))
frame.update(seq=2, surface="window", selection={"mode": "write", "replace": True}, page=0, pages=[
    {"turn": 0, "action": "ask", "prompt": "Hello Oni", "state": "done", "text": "Hello!"}])
print(json.dumps({"frame": frame}), flush=True)
pathlib.Path.home().joinpath("answered").touch()
assert json.loads(input())["method"] == "oni.helper.dismiss"
pathlib.Path.home().joinpath("dismissed").touch()
BRIDGE
chmod +x "$tmp/oni-helper"
echo 'hotkey-overlay { skip-at-startup; }' > "$tmp/niri.kdl"

# Never send test input to an existing desktop, even on a failed startup.
env -i HOME="$tmp" XDG_RUNTIME_DIR="$tmp" PATH="$tmp:$PATH" UI="$ui" \
    QML_IMPORT_PATH="$HOME/.local/lib/qt6/qml:${QML_IMPORT_PATH:-}" \
    QT_QPA_PLATFORM=wayland LIBGL_ALWAYS_SOFTWARE=1 __GLX_VENDOR_LIBRARY_NAME=mesa \
    timeout 20s dbus-run-session -- xvfb-run -a niri -c "$tmp/niri.kdl" -- bash -eu -c '
        [[ "$NIRI_SOCKET" == "$HOME"/niri.*.sock && -S "$HOME/$WAYLAND_DISPLAY" ]]
        trap "niri msg action quit --skip-confirmation" EXIT
        qs -p "$UI" &
        wait_step() { (( SECONDS < 12 )) && sleep 0.1; }
        until niri msg --json layers | grep -q ryoku-oni-helper; do wait_step; done
        sleep 0.4
        wtype "Hello Oni" -k Return
        until [[ -f "$HOME/answered" ]]; do wait_step; done
        sleep 0.4
        # The old handoff shortcut must not call insert on a writable selection.
        wtype -M ctrl -M shift -k Return -m shift -m ctrl
        wtype -k Escape
        until [[ -f "$HOME/dismissed" ]]; do wait_step; done
    ' > "$tmp/output" 2>&1 || { cat "$tmp/output" >&2; exit 1; }
test -f "$tmp/dismissed"
echo "Oni Helper composer, question and dismissal passed."
