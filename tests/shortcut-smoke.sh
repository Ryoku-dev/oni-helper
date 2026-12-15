#!/usr/bin/env bash
# Run on Ryoku with Go, Python 3, Niri, Quickshell, Xvfb, xauth, xdotool,
# wtype, dbus-run-session and systemd-analyze.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
mkdir -p "$tmp/.config/niri"
printf 'hotkey-overlay { skip-at-startup; }\ninclude "user.kdl"\n' > "$tmp/.config/niri/config.kdl"
echo '// Original settings.' > "$tmp/original"
cp "$tmp/original" "$tmp/.config/niri/user.kdl"

# Reuse the Go caches, but give every desktop process its own home and runtime.
sandbox=(env -i HOME="$tmp" XDG_RUNTIME_DIR="$tmp" PATH="$tmp/.local/bin:$PATH" LANG=C.UTF-8)
"${sandbox[@]}" GOMODCACHE="$(go env GOMODCACHE)" GOCACHE="$(go env GOCACHE)" ./install.sh --no-start --shortcuts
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
Path.home().joinpath("port").write_text(str(server.server_port))
server.handle_request()
PY

cat > "$tmp/driver.sh" <<'SH'
set -eu
# Use only the Xvfb display captured before Niri started. Niri's own DISPLAY
# points at Xwayland, where a modifier press does not reach the compositor.
[[ "$NIRI_SOCKET" == "$HOME"/niri.*.sock && -S "$HOME/$WAYLAND_DISPLAY" && "$XVFB" =~ ^:[0-9]+$ ]]
trap 'niri msg action quit --skip-confirmation || true' EXIT
wait_step() { (( SECONDS < 14 )) && sleep 0.1; }
python3 "$HOME/model.py" &
model=$!
until [[ -s "$HOME/port" ]]; do wait_step; done
ONI_HELPER_MODEL=fixture ONI_HELPER_BASE_URL="http://127.0.0.1:$(cat "$HOME/port")/v1" oni-helper serve &
helper=$!
until oni-helper status 2>/dev/null | grep -q '"surface":"none"'; do wait_step; done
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

assert not row(browser("list"))["registered"]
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
DISPLAY="$XVFB" xdotool search --onlyvisible --name niri windowfocus
DISPLAY="$XVFB" xdotool key --delay 70 Alt_R Alt_R Alt_R
sleep 0.2
oni-helper status | grep -q '"surface":"none"'
DISPLAY="$XVFB" xdotool key Super_L+slash
until oni-helper status | grep -q '"surface":"composer"'; do wait_step; done
until niri msg --json layers | grep -q ryoku-oni-helper; do wait_step; done
sleep 0.5
wtype "Hello Oni" -k Return
until [[ -f "$HOME/asked" ]]; do wait_step; done
wait "$model"
until oni-helper status | grep -q '"surface":"window"'; do wait_step; done
DISPLAY="$XVFB" xdotool key Super_L+slash
until oni-helper status | grep -q '"surface":"none"'; do wait_step; done
kill "$helper"
wait "$helper"
touch "$HOME/passed"
SH

"${sandbox[@]}" RYOKU_WM=niri QML_IMPORT_PATH="$HOME/.local/lib/qt6/qml:${QML_IMPORT_PATH:-}" \
    QT_QPA_PLATFORM=wayland LIBGL_ALWAYS_SOFTWARE=1 __GLX_VENDOR_LIBRARY_NAME=mesa \
    timeout 20s dbus-run-session -- xvfb-run -a bash -c '
        export XVFB="$DISPLAY"
        exec niri -c "$HOME/.config/niri/config.kdl" -- bash "$HOME/driver.sh"
    ' > "$tmp/output" 2>&1 || { tail -60 "$tmp/output" >&2; exit 1; }
test -f "$tmp/passed" || { tail -60 "$tmp/output" >&2; exit 1; }
"${sandbox[@]}" ./uninstall.sh --no-start
cmp "$tmp/.config/niri/user.kdl" "$tmp/original"
echo "Browser host, shortcut, composer, local model request and uninstall passed."
