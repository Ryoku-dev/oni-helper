#!/usr/bin/env bash
# Run on a Ryoku host with Xvfb, niri, wtype, Python 3 and Quickshell.
set -euo pipefail
ui=$(realpath "$(dirname "$0")/..")
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT

cat > "$tmp/oni-helper" <<'BRIDGE'
#!/usr/bin/env python3
import json, os, pathlib, sys

home = pathlib.Path.home()
if sys.argv[1:] == ["settings"]:
    (home / "settings-opened").touch()
    sys.exit()
assert sys.argv[1:] == ["ui"]
if "UI_FIXTURE" in os.environ:
    sys.stdin.read()
    sys.exit()
frame = {"on": True, "seq": 1, "surface": "composer",
         "anchor": {"kind": "pointer", "x": 400, "y": 300, "output": "winit"},
         "status": {"ready": False, "why": "Choose a model"}}
print(json.dumps({"frame": frame}), flush=True)
# Setup must not send any question to an unconfigured harness.
assert json.loads(input())["method"] == "oni.helper.dismiss"
frame.update(seq=2, harness="pi", status={"ready": True, "model": "Example"})
print(json.dumps({"frame": frame}), flush=True)
(home / "ready").touch()
call = json.loads(input())
assert call["method"] == "oni.helper.run"
assert call["args"] == {"action": "ask", "prompt": "Hello Oni"}
print(json.dumps({"id": call["id"], "ok": True, "value": {"page": 0}}))
frame.update(surface="window", selection={"mode": "write", "replace": True}, page=0, pages=[
    {"turn": 0, "action": "ask", "prompt": "Hello Oni", "state": "done", "text": "Hello!"}])
print(json.dumps({"frame": frame}), flush=True)
(home / "answered").touch()
follow = json.loads(input())
assert follow["method"] == "oni.helper.followup" and follow["args"] == {"prompt": "Shorter please"}, follow
print(json.dumps({"id": follow["id"], "ok": True, "value": {"page": 1}}))
frame["pages"].append({"turn": 1, "action": "ask", "prompt": "Shorter please", "state": "done", "text": "Hi"})
frame["page"] = 1
print(json.dumps({"frame": frame}), flush=True)
(home / "followed").touch()
assert json.loads(input())["method"] == "oni.helper.dismiss"
(home / "dismissed").touch()
# An image chip opts in to exactly this frame, even after a normal text chat.
frame.update(surface="composer", seq=3, pages=[], selection={"mode": "read", "source": "browser", "hasImage": True})
print(json.dumps({"frame": frame}), flush=True)
call = json.loads(input())
assert call["method"] == "oni.helper.run" and call["args"] == {"action": "ask", "prompt": "Describe", "imageSeq": 3}, call
(home / "image-sent").touch()
BRIDGE
chmod +x "$tmp/oni-helper"
cp -R "$ui" "$tmp/motion-ui"
cp "$ui/tests/Motion.qml" "$tmp/motion-ui/shell.qml"
cp -R "$ui" "$tmp/anchor-ui"
cp "$ui/tests/Anchor.qml" "$tmp/anchor-ui/shell.qml"
cp -R "$ui" "$tmp/pins-ui"
cp "$ui/tests/Pins.qml" "$tmp/pins-ui/shell.qml"
echo 'hotkey-overlay { skip-at-startup; }' > "$tmp/niri.kdl"

# Never send test input to an existing desktop, even on a failed startup.
env -i HOME="$tmp" XDG_RUNTIME_DIR="$tmp" PATH="$tmp:$PATH" UI="$ui" \
    QML_IMPORT_PATH="$HOME/.local/lib/qt6/qml:${QML_IMPORT_PATH:-}" \
    QT_QPA_PLATFORM=wayland LIBGL_ALWAYS_SOFTWARE=1 __GLX_VENDOR_LIBRARY_NAME=mesa \
    timeout 55s dbus-run-session -- xvfb-run -a niri -c "$tmp/niri.kdl" -- bash -eu -c '
        [[ "$NIRI_SOCKET" == "$HOME"/niri.*.sock && -S "$HOME/$WAYLAND_DISPLAY" ]]
        trap "niri msg action quit --skip-confirmation" EXIT
        UI_FIXTURE=1 timeout 12s qs -p "$HOME/motion-ui" > "$HOME/motion" 2>&1
        UI_FIXTURE=1 timeout 10s qs -p "$HOME/anchor-ui" > "$HOME/anchor" 2>&1
        grep -q "Oni anchors passed" "$HOME/anchor"
        for design in lithic material adwaita fluent; do
            UI_FIXTURE=1 LITHIC_DESIGN="$design" timeout 5s qs -p "$HOME/pins-ui" >> "$HOME/pins" 2>&1
            grep -q "Oni pins passed $design" "$HOME/pins"
        done
        SECONDS=0
        qs -p "$UI" &
        wait_step() { (( SECONDS < 12 )) && sleep 0.1; }
        until niri msg --json layers | grep -q ryoku-oni-helper; do wait_step; done
        sleep 0.4
        wtype -k Return
        until [[ -f "$HOME/settings-opened" && -f "$HOME/ready" ]]; do wait_step; done
        sleep 0.4
        wtype "Hello Oni" -k Return
        until [[ -f "$HOME/answered" ]]; do wait_step; done
        sleep 0.4
        # The old handoff shortcut must not call insert on a writable selection.
        wtype -M ctrl -M shift -k Return -m shift -m ctrl
        # Start a follow-up without clicking or entering a separate input mode.
        wtype "Shorter please" -k Return
        until [[ -f "$HOME/followed" ]]; do wait_step; done
        wtype -k Escape
        until [[ -f "$HOME/dismissed" ]]; do wait_step; done
        sleep 0.5
        wtype "Describe" -k Return
        until [[ -f "$HOME/image-sent" ]]; do wait_step; done
    ' > "$tmp/output" 2>&1 || { cat "$tmp/output" >&2; exit 1; }
if [[ ! -f "$tmp/image-sent" ]] || ! grep -q "Oni motion passed" "$tmp/motion" ||
    grep -Eq 'TypeError:|Unable to assign|Binding loop detected|Motion failed|Pins failed|invalid context' "$tmp/motion" "$tmp/pins" "$tmp/anchor"; then
    cat "$tmp/motion" "$tmp/pins" "$tmp/anchor" >&2
    exit 1
fi
echo "Oni Helper anchors, pins, image, setup, composer, question, follow-up, collapse, dismissal and reopen passed."
