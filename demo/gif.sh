#!/usr/bin/env bash
# Render the recorded cast to demo/vox.gif with agg.
set -euo pipefail

DEMO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CAST="$DEMO_DIR/vox.cast"
GIF="$DEMO_DIR/vox.gif"

if ! command -v agg >/dev/null 2>&1; then
    cat >&2 <<'HINT'
gif.sh: agg is not on PATH, so no GIF was produced.

Install it with one of:
    brew install agg
    cargo install --git https://github.com/asciinema/agg

Then re-run demo/gif.sh — re-recording is not necessary.
HINT
    exit 1
fi

[[ -f "$CAST" ]] || {
    printf 'gif.sh: %s does not exist — run demo/record.sh first\n' "$CAST" >&2
    exit 1
}

printf 'Rendering %s...\n' "$GIF"
agg \
    --font-size "${DEMO_GIF_FONT_SIZE:-16}" \
    --speed "${DEMO_GIF_SPEED:-1.0}" \
    --idle-time-limit "${DEMO_IDLE_LIMIT:-2}" \
    --theme "${DEMO_GIF_THEME:-asciinema}" \
    "$CAST" "$GIF"
printf 'Wrote %s (%s)\n' "$GIF" "$(du -h "$GIF" | cut -f1)"
