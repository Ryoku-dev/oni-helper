#!/usr/bin/env bash
# Run on Ryoku with Go, Python 3, Niri, Quickshell, Xvfb, xauth, xdotool,
# wtype, dbus-run-session and systemd-analyze; `shortcut-smoke.sh umbriel` also
# needs Umbriel. --shortcuts adds the binds through the desktop, so set
# RYOKU_DESKTOP to a Ryoku desktop checkout to build ryoku-hub and the provider.
set -euo pipefail
compositor=${1:-niri}
[[ $compositor == niri || $compositor == umbriel ]] || { echo "usage: $0 [niri|umbriel]" >&2; exit 2; }
desktop=$(realpath "${RYOKU_DESKTOP:?set RYOKU_DESKTOP to a Ryoku desktop checkout}")
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
config="$tmp/.config/$compositor"
mkdir -p "$tmp/bin" "$config"
(cd "$desktop/ryoku/hub/backend" && go build -mod=vendor -o "$tmp/bin/ryoku-hub" .)
(cd "$desktop/ryoku/wm/$compositor" && go build -o "$tmp/bin/ryoku-wm-$compositor" .)
# The shipped tree rendered from an empty store, with nothing started at login.
cp -a "$desktop/ryoku/$compositor/." "$config/"
echo '{}' > "$tmp/store.json"
HOME="$tmp" XDG_CONFIG_HOME="$tmp/.config" "$tmp/bin/ryoku-wm-$compositor" apply "$tmp/store.json" > /dev/null
if [[ $compositor == niri ]]; then : > "$config/autostart.kdl"; else printf '[general]\nmod_key = "Super"\nautostart = []\n' > "$config/autostart.toml"; fi
echo 'hotkey-overlay { skip-at-startup; }' > "$tmp/host.kdl"

# Reuse the Go caches, but give every desktop process its own home and runtime.
sandbox=(env -i HOME="$tmp" XDG_RUNTIME_DIR="$tmp" PATH="$tmp/.local/bin:$tmp/bin:$PATH" LANG=C.UTF-8
    TMPDIR="$tmp" RYOKU_WM="$compositor" REPO="$PWD" GOMODCACHE="$(go env GOMODCACHE)" GOCACHE="$(go env GOCACHE)")
"${sandbox[@]}" ./install.sh --no-start
"${sandbox[@]}" systemd-analyze --user verify "$tmp/.config/systemd/user/oni-helper.service"

cat > "$tmp/model.py" <<'PY'
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
from pathlib import Path

class Model(BaseHTTPRequestHandler):
    def do_POST(self):
        assert self.path == "/v1/chat/completions"
        payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        assert payload["model"] == "fixture"
        assert "Hello Oni" in payload["messages"][-1]["content"]
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b'{"choices":[{"message":{"content":"Hello!"}}]}')
        Path.home().joinpath("asked").touch()

server = HTTPServer(("127.0.0.1", 0), Model)
server.timeout = 60  # never outlive a failed run
Path.home().joinpath("port").write_text(str(server.server_port))
server.handle_request()
PY

if [[ $compositor == niri ]]; then
    cat > "$tmp/driver.sh" <<'SH'
set -eu
exec > "$HOME/inner" 2>&1
# Use only the Xvfb display captured before Niri started. Niri's own DISPLAY
# points at Xwayland, where a modifier press does not reach the compositor.
[[ "$NIRI_SOCKET" == "$HOME"/niri.*.sock && -S "$HOME/$WAYLAND_DISPLAY" && "$XVFB" =~ ^:[0-9]+$ ]]
trap 'niri msg action quit --skip-confirmation || true' EXIT
layers() { niri msg --json layers; }
key() { DISPLAY="$XVFB" xdotool search --onlyvisible --name niri windowfocus key --delay 70 "$@"; }
toggle() { key Super_L+Alt_L+space; }
SH
    # shellcheck disable=SC2016 # expanded inside the session
    session=(bash -c 'export XVFB="$DISPLAY"; exec niri -c "$HOME/.config/niri/config.kdl" -- bash "$HOME/driver.sh"')
else
    mkdir -m 700 "$tmp/urun"
    cat > "$tmp/driver.sh" <<'SH'
set -eu
exec > "$HOME/inner" 2>&1
[[ "$UMBRIEL_SOCKET" == "$HOME"/urun/umbriel-*.sock && -z "${NIRI_SOCKET:-}" ]]
trap 'umbriel msg session-quit skip-confirmation || true' EXIT
layers() { umbriel layers; }
key() { for k in "$@"; do wtype -k "$k"; sleep 0.07; done; }
# Match the real desktop's Mod. Nested Umbriel otherwise collapses Mod+Alt into Alt.
toggle() { wtype -M logo -M alt -k space -m alt -m logo; }
SH
    # The private niri only hosts Umbriel's window: it gives Qt a seat keyboard.
    # shellcheck disable=SC2016 # expanded inside the session
    session=(niri -c "$tmp/host.kdl" -- bash -c 'NIRI_SOCKET= WAYLAND_DISPLAY="$XDG_RUNTIME_DIR/$WAYLAND_DISPLAY" \
        XDG_RUNTIME_DIR="$HOME/urun" umbriel -s "bash $HOME/driver.sh" > "$HOME/umbriel.log" 2>&1
        niri msg action quit --skip-confirmation')
fi
cat >> "$tmp/driver.sh" <<'SH'
(cd "$REPO" && ./install.sh --no-start --shortcuts)
ryoku-hub keybinds | grep -q 'oni-helper toggle'
oni-helper shortcuts status | grep -q '"ready": true'
SECONDS=0
wait_step() { (( SECONDS < 14 )) && sleep 0.1; }
python3 "$HOME/model.py" &
model=$!
until [[ -s "$HOME/port" ]]; do wait_step; done
ONI_HELPER_MODEL=fixture ONI_HELPER_BASE_URL="http://127.0.0.1:$(cat "$HOME/port")/v1" oni-helper serve &
helper=$!
until oni-helper status 2>/dev/null | grep -q '"surface":"none"'; do wait_step; done
# Simulate a user disabling the helper and losing the shortcut between updates.
# The fixture browser is never launched, only its verified registration is created.
printf '#!/bin/sh\necho chromium.desktop\n' > "$HOME/bin/xdg-settings"
printf '#!/bin/sh\nexit 1\n' > "$HOME/bin/chromium"
chmod +x "$HOME/bin/xdg-settings" "$HOME/bin/chromium"
oni-helper disable
ryoku-hub desktop keybind remove "SUPER + ALT + Space" "$HOME/.local/bin/oni-helper toggle"
oni-helper shortcuts status | grep -q '"ready": false'
printf '%s' '{"enabled":true}' | oni-helper configure | grep -q '"enabled":true'
oni-helper shortcuts status | grep -q '"ready": true'
# Exercise the packaged CLI, registered launcher and live status without a browser.
python3 - <<'BROWSER'
import json, struct, subprocess, time
from pathlib import Path

def browser(*args):
    return json.loads(subprocess.check_output(["oni-helper", "browser", *args]))

def row(snapshot):
    return next(b for b in snapshot["browsers"] if b["id"] == "chromium")

def wait_for_connection(expected):
    for _ in range(40):
        if bool(browser("status")["connected"].get("chromium")) == expected:
            return
        time.sleep(0.05)
    raise AssertionError("wrong browser connection status")

assert row(browser("list"))["registered"]
assert row(browser("list"))["pending"]
assert row(browser("install", "chromium"))["registered"]
folder = Path.home() / ".config/chromium/NativeMessagingHosts"
host = json.loads((folder / "ryoku_theme.json").read_text())["path"]
with subprocess.Popen([host, "chrome-extension://fixture/"], stdin=subprocess.PIPE, stdout=subprocess.DEVNULL) as proc:
    frame = b'{"type":"hello","features":["palette","helper"]}'
    proc.stdin.write(struct.pack("=I", len(frame)) + frame)
    proc.stdin.flush()
    wait_for_connection(True)
    proc.stdin.close()
    assert proc.wait(timeout=2) == 0
wait_for_connection(False)
assert not row(browser("remove", "chromium"))["registered"]
BROWSER
sleep 0.6
key Alt_R Alt_R Alt_R
sleep 0.2
oni-helper status | grep -q '"surface":"none"'
toggle
until oni-helper status | grep -q '"surface":"composer"'; do wait_step; done
until layers | grep -q ryoku-oni-helper; do wait_step; done
sleep 0.5
wtype "Hello Oni" -k Return
until [[ -f "$HOME/asked" ]]; do wait_step; done
wait "$model"
until oni-helper status | grep -q '"surface":"window"'; do wait_step; done
toggle
until oni-helper status | grep -q '"surface":"none"'; do wait_step; done
kill "$helper"
wait "$helper" || true
(cd "$REPO" && ./uninstall.sh --no-start)
if ryoku-hub keybinds | grep -q oni-helper; then exit 1; fi
touch "$HOME/passed"
SH

"${sandbox[@]}" QML_IMPORT_PATH="$HOME/.local/lib/qt6/qml:${QML_IMPORT_PATH:-}" \
    QT_QPA_PLATFORM=wayland LIBGL_ALWAYS_SOFTWARE=1 __GLX_VENDOR_LIBRARY_NAME=mesa \
    timeout 60s dbus-run-session -- xvfb-run -a "${session[@]}" > "$tmp/output" 2>&1 || true
test -f "$tmp/passed" || { tail -n 60 "$tmp/output" "$tmp/inner" >&2 2>/dev/null; exit 1; }
if grep -q keybinds "$tmp/.config/ryoku/desktop.json"; then exit 1; fi
echo "Browser host, $compositor shortcut, composer, local model request and uninstall passed."
