#!/bin/sh
set -eu
dir=$(dirname "$0")
if [ -f "$dir/setup.py" ]; then
    exec python3 -B "$dir/setup.py" uninstall "$@"
fi
exec python3 "$dir/packaging/setup.py" uninstall "$@"
