#!/usr/bin/env bash
# Run on a Ryoku host with niri, wtype, Python 3, Quickshell, and Xvfb or Weston.
# `smoke.sh umbriel` runs the same steps in Umbriel, nested in the private niri
# so Qt gets a seat keyboard (a headless Umbriel has none).
# The parts run side by side; name some after the compositor to run only those.
set -euo pipefail
compositor=${1:-niri}
[[ $compositor == niri || $compositor == umbriel ]] || { echo "usage: $0 [niri|umbriel] [surfaces|talk|ask]..." >&2; exit 2; }
ui=$(realpath "$(dirname "$0")/..")
if (($# != 2)); then
    parts=("${@:2}")
    ((${#parts[@]})) || parts=(surfaces talk ask)
    pids=()
    for part in "${parts[@]}"; do
        "$0" "$compositor" "$part" &
        pids+=($!)
    done
    failed=0
    for pid in "${pids[@]}"; do wait "$pid" || failed=1; done
    exit "$failed"
fi
part=$2
[[ $part == surfaces || $part == talk || $part == ask ]] || { echo "no such part: $part" >&2; exit 2; }
tmp=$(mktemp -d)
# the session's document portal may still be letting go of its folder
trap 'rm -rf -- "$tmp" 2> /dev/null || { sleep 1; rm -rf -- "$tmp"; }' EXIT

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
# a question goes out with the model the window names
model = "pi/acme/example"
frame.update(seq=2, harness="pi", model=model, status={"ready": True, "model": "Example"})
print(json.dumps({"frame": frame}), flush=True)
(home / "ready").touch()
call = json.loads(input())
assert call["method"] == "oni.helper.run"
assert call["args"] == {"action": "ask", "prompt": "Hello Oni", "shown": model}
print(json.dumps({"id": call["id"], "ok": True, "value": {"page": 0}}))
frame.update(surface="window", selection={"mode": "write", "replace": True}, page=0, pages=[
    {"turn": 0, "action": "ask", "prompt": "Hello Oni", "state": "done", "text": "Hello!"}])
print(json.dumps({"frame": frame}), flush=True)
(home / "answered").touch()
follow = json.loads(input())
assert follow["method"] == "oni.helper.followup" and follow["args"] == {"prompt": "Shorter please", "shown": model}, follow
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
assert call["method"] == "oni.helper.run" and call["args"] == {"action": "ask", "prompt": "Describe", "imageSeq": 3, "shown": model}, call
(home / "image-sent").touch()
BRIDGE
[[ $part != ask ]] || cp "$ui/tests/ask_bridge.py" "$tmp/oni-helper"
chmod +x "$tmp/oni-helper"
printf '#!/bin/sh\necho "$@" >> "$HOME/opened"\n' > "$tmp/ryoku-shell"
chmod +x "$tmp/ryoku-shell"
cp "$ui/tests/pointer.py" "$tmp/pointer.py"
cp -R "$ui" "$tmp/job-ui"
cp "$ui/tests/Job.qml" "$tmp/job-ui/shell.qml"
mkdir "$tmp/under-ui"
cp "$ui/tests/Under.qml" "$tmp/under-ui/shell.qml"
cp -R "$ui" "$tmp/motion-ui"
cp "$ui/tests/Motion.qml" "$tmp/motion-ui/shell.qml"
cp -R "$ui" "$tmp/anchor-ui"
cp "$ui/tests/Anchor.qml" "$tmp/anchor-ui/shell.qml"
cp -R "$ui" "$tmp/compose-ui"
cp "$ui/tests/Compose.qml" "$tmp/compose-ui/shell.qml"
cp -R "$ui" "$tmp/title-ui"
cp "$ui/tests/Title.qml" "$tmp/title-ui/shell.qml"
cp -R "$ui" "$tmp/fit-ui"
cp "$ui/tests/Fit.qml" "$tmp/fit-ui/shell.qml"
cp -R "$ui" "$tmp/pins-ui"
cp "$ui/tests/Pins.qml" "$tmp/pins-ui/shell.qml"
printf '%s\n' 'hotkey-overlay { skip-at-startup; }' 'window-rule { open-fullscreen true; }' > "$tmp/niri.kdl"

if [[ $compositor == niri ]]; then
    cat > "$tmp/driver.sh" <<'SH'
[[ "$NIRI_SOCKET" == "$HOME"/niri.*.sock && -S "$HOME/$WAYLAND_DISPLAY" ]]
trap "niri msg action quit --skip-confirmation" EXIT
layers() { niri msg --json layers; }
SH
    session=(niri -c "$tmp/niri.kdl" -- bash -eu "$tmp/driver.sh")
else
    mkdir -m 700 "$tmp/urun"
    cat > "$tmp/driver.sh" <<'SH'
[[ "$UMBRIEL_SOCKET" == "$HOME"/urun/umbriel-*.sock && -z "${NIRI_SOCKET:-}" ]]
trap "umbriel msg session-quit skip-confirmation" EXIT
layers() { umbriel layers; }
SH
    # The outer niri only hosts Umbriel's window; the steps run inside Umbriel.
    # shellcheck disable=SC2016 # expanded inside the session
    session=(niri -c "$tmp/niri.kdl" -- bash -c 'NIRI_SOCKET= WAYLAND_DISPLAY="$XDG_RUNTIME_DIR/$WAYLAND_DISPLAY" \
        XDG_RUNTIME_DIR="$HOME/urun" umbriel -s "bash -eu $HOME/driver.sh > $HOME/inner 2>&1" > "$HOME/umbriel.log" 2>&1
        niri msg action quit --skip-confirmation')
fi
case $part in
surfaces) cat >> "$tmp/driver.sh" <<'SH'
        # every surface runs, also after one failed
        surface() { # name, seconds, the line that says it passed, design
            # a home for the state of its own: what one run counted is not the next one's
            UI_FIXTURE=1 LITHIC_DESIGN="${4:-}" XDG_STATE_HOME="$HOME/state-$1-${4:-}" timeout "$2" qs -p "$HOME/$1-ui" >> "$HOME/$1" 2>&1 || true
            grep -q "$3" "$HOME/$1" || echo "$1 ${4:-}" >> "$HOME/surfaces-failed"
        }
        surface motion 12s "Oni motion passed"
        surface anchor 10s "Oni anchors passed"
        surface compose 15s "Oni compose passed"
        surface title 15s "Oni title passed"
        for design in lithic material adwaita fluent; do
            surface fit 20s "Oni fit passed $design" "$design"
            surface pins 15s "Oni pins passed $design" "$design"
        done
        touch "$HOME/surfaces-ran"
SH
    ;;
talk) cat >> "$tmp/driver.sh" <<'SH'
        SECONDS=0
        qs -p "$UI" &
        wait_step() { (( SECONDS < 12 )) && sleep 0.1; }
        until layers | grep -q ryoku-oni-helper; do wait_step; done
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
SH
    ;;
ask) cat >> "$tmp/driver.sh" <<'SH'
        UI_FIXTURE=1 timeout 40s qs -p "$HOME/job-ui" > "$HOME/job" 2>&1
        grep -q "Oni job passed" "$HOME/job"
        grep -qx "hub open ryoku-apps" "$HOME/opened"
        # the app under the window, then the window over it
        qs -p "$HOME/under-ui" > "$HOME/under" 2>&1 &
        SECONDS=0
        wait_step() { (( SECONDS < 20 )) && sleep 0.1; }
        sleep 1
        qs -p "$UI" &
        until [[ -f "$HOME/asking" ]] && layers | grep -q ryoku-oni-helper; do wait_step; done
        sleep 0.8
        # the second Enter is the one that must not say yes
        wtype "Hide the bar" -k Return -s 60 -k Return
        until [[ -f "$HOME/planned" ]]; do wait_step; done
        sleep 0.8
        # nothing is marked yet, so Enter does nothing
        wtype -k Return
        sleep 0.5
        [[ ! -f "$HOME/applied" ]]
        python3 "$HOME/pointer.py" click 400 600
        python3 "$HOME/pointer.py" scroll 400 600
        until grep -q "Under click" "$HOME/under" && grep -q "Under wheel" "$HOME/under"; do wait_step; done
        layers | grep -q ryoku-oni-helper
        # over the window and back to the app: the keys go along
        python3 "$HOME/pointer.py" move 640 180
        sleep 0.3
        python3 "$HOME/pointer.py" click 400 600
        sleep 0.5
        wtype -k Return
        until grep -q "Under key" "$HOME/under"; do wait_step; done
        [[ ! -f "$HOME/applied" ]]
        python3 "$HOME/pointer.py" click 560 165
        sleep 0.5
        wtype -k Return
        until [[ -f "$HOME/applied" ]]; do wait_step; done
        sleep 0.5
        wtype "Thanks" -k Return
        sleep 0.3
        wtype -k Escape
        until [[ -f "$HOME/asked-closed" ]]; do wait_step; done
SH
    ;;
esac

# Never send test input to an existing desktop, even on a failed startup.
if command -v xvfb-run > /dev/null; then
    host=(xvfb-run -a)
else
    # no X server: a headless Weston hosts the private niri
    cat > "$tmp/host.sh" <<'SH'
weston --backend=headless --renderer=gl --shell=kiosk --socket=west --width=1280 --height=720 --idle-time=0 > "$HOME/weston" 2>&1 &
weston=$!
trap 'kill "$weston"' EXIT
for _ in $(seq 100); do [[ -S $XDG_RUNTIME_DIR/west ]] && break; sleep 0.1; done
WAYLAND_DISPLAY=west "$@"
SH
    host=(bash "$tmp/host.sh")
fi
env -i HOME="$tmp" XDG_RUNTIME_DIR="$tmp" PATH="$tmp:$PATH" UI="$ui" \
    QML_IMPORT_PATH="$HOME/.local/lib/qt6/qml:${QML_IMPORT_PATH:-}" \
    QT_QPA_PLATFORM=wayland LIBGL_ALWAYS_SOFTWARE=1 __GLX_VENDOR_LIBRARY_NAME=mesa \
    timeout 100s dbus-run-session -- "${host[@]}" "${session[@]}" > "$tmp/output" 2>&1 ||
    { cd "$tmp" && grep -sv "PillLabel\|Binding loop" output inner weston under job motion anchor compose title fit pins | tail -n 40 >&2; exit 1; }

logs=()
for log in motion pins fit anchor compose title job under; do [[ ! -f $tmp/$log ]] || logs+=("$tmp/$log"); done
failures='TypeError:|ReferenceError:|Unable to assign|Binding loop detected|Motion failed|Anchor failed|Pins failed|Fit failed|Compose failed|Title failed|Job failed|invalid context'
if ((${#logs[@]})) && grep -Eq "$failures" "${logs[@]}"; then
    grep -E "$failures" "${logs[@]}" >&2
    [[ ! -f $tmp/surfaces-failed ]] || echo "Oni Helper on $compositor: failed:" "$(paste -sd, "$tmp/surfaces-failed")" >&2
    exit 1
fi
case $part in
surfaces) # the compositor's exit code says nothing about a step that failed inside it
    [[ -f $tmp/surfaces-ran && ! -f $tmp/surfaces-failed ]] || { echo "Oni Helper on $compositor: failed:" "$(paste -sd, "$tmp/surfaces-failed" 2>/dev/null)" >&2; exit 1; }
    echo "Oni Helper on $compositor: motion, anchors, composer, title, fit and pins passed." ;;
talk) [[ -f $tmp/image-sent ]] || { echo "Oni Helper on $compositor: failed: talk" >&2; grep -A4 Traceback "$tmp/output" >&2; exit 1; }
    echo "Oni Helper on $compositor: setup, question, follow-up, dismissal, reopen and image passed." ;;
ask) [[ -f $tmp/asked-closed ]] || { echo "Oni Helper on $compositor: failed: ask" >&2; grep -A4 Traceback "$tmp/output" >&2; exit 1; }
    echo "Oni Helper on $compositor: asking an app, from the box to put back, passed." ;;
esac
