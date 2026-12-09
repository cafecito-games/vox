#!/usr/bin/env bash
# Play the recorded demo in this terminal.
set -euo pipefail

DEMO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CAST="$DEMO_DIR/vox.cast"

command -v asciinema >/dev/null 2>&1 || {
    printf 'play.sh: asciinema is not on PATH\n' >&2
    exit 1
}
[[ -f "$CAST" ]] || {
    printf 'play.sh: %s does not exist — run demo/record.sh first\n' "$CAST" >&2
    exit 1
}

exec asciinema play "$CAST" "$@"
