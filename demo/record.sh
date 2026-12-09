#!/usr/bin/env bash
# Re-record the vox asciinema demo.
#
#   demo/record.sh              record demo/vox.cast, then build demo/vox.gif
#   demo/record.sh --no-gif     skip the GIF
#
# Configuration comes from demo/demo.env (see demo.env.example). Credentials
# are exported before asciinema starts so no secret handling is recorded.
set -euo pipefail

DEMO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(cd "$DEMO_DIR/.." && pwd)"

CAST="$DEMO_DIR/vox.cast"
make_gif=1
[[ "${1:-}" == "--no-gif" ]] && make_gif=0

fail() {
    printf 'record.sh: %s\n' "$1" >&2
    exit 1
}

[[ -f "$DEMO_DIR/demo.env" ]] && { set -a; # shellcheck disable=SC1091
    source "$DEMO_DIR/demo.env"; set +a; }

for tool in asciinema jq go; do
    command -v "$tool" >/dev/null 2>&1 || fail "$tool is required but not on PATH"
done

# The token is read from a file by default so it never lands in shell history,
# the recording, or the repository.
token_file="${VOX_DEMO_TOKEN_FILE:-$HOME/vox-bot-discord-token}"
if [[ -z "${DISCORD_BOT_TOKEN:-}" ]]; then
    [[ -r "$token_file" ]] || fail "no DISCORD_BOT_TOKEN set and no readable token file at $token_file"
    DISCORD_BOT_TOKEN="$(tr -d ' \t\r\n' < "$token_file")"
fi
[[ -n "$DISCORD_BOT_TOKEN" ]] || fail "the bot token is empty"
export DISCORD_BOT_TOKEN

[[ -n "${VOX_DEMO_SERVER:-}" ]] || fail "set VOX_DEMO_SERVER to the demo server's name or ID"
export VOX_DEMO_SERVER

# bin/ goes on PATH so the recording shows a bare `vox` rather than an
# absolute path through someone's home directory.
export PATH="$REPO_DIR/bin:$PATH"
export VOX=vox

# vox honors VOX_CONFIG_DIR, so a demo-local directory keeps ~/.vox and its
# audit log untouched without any --config-dir flag appearing on camera.
export VOX_CONFIG_DIR="$DEMO_DIR/.vox"
mkdir -p "$VOX_CONFIG_DIR"

printf 'Building bin/vox...\n'
(cd "$REPO_DIR" && go build -o "$REPO_DIR/bin/vox" ./cmd/vox)

printf 'Checking bot access to %s...\n' "$VOX_DEMO_SERVER"
"$VOX" doctor --server "$VOX_DEMO_SERVER" >/dev/null \
    || fail "vox doctor failed — fix the bot's setup before recording"

# The live-events scene needs the Message Content intent. "limited" means
# enabled but not yet review-approved, which works until the bot reaches
# Discord's review threshold; only "disabled" breaks the scene.
#
# The scene deliberately asks for messages and reactions only. The default
# event set includes members, which needs the Server Members intent, and the
# Gateway rejects an unauthorized intent outright with close code 4014.
intent_status="$("$VOX" bot show 2>/dev/null | sed -n 's/^Intent message-content: //p')"
if [[ "$intent_status" != "approved" && "$intent_status" != "limited" ]]; then
    fail "Message Content intent is \"${intent_status:-unknown}\".
  Enable MESSAGE CONTENT INTENT on the Bot tab at
  https://discord.com/developers/applications and click Save Changes,
  then confirm with: vox bot show | grep message-content"
fi

# Remove channels left behind by an interrupted run so re-recording is clean.
printf 'Sweeping leftover demo channels...\n'
leftovers="$("$VOX" channel list --server "$VOX_DEMO_SERVER" --json 2>/dev/null \
    | jq -r '.[] | select(.name == "vox-demo" or .name == "vox-demo-voice") | .id')"
for channel in $leftovers; do
    printf '  deleting stale channel %s\n' "$channel"
    "$VOX" channel delete "$channel" --yes >/dev/null
done

printf 'Recording to %s\n\n' "$CAST"
# --return surfaces a failed scene; without the guard set -e would abort here
# with no explanation and leave a truncated cast behind.
if ! asciinema rec "$CAST" \
    --overwrite \
    --return \
    --command "cd '$REPO_DIR' && bash '$DEMO_DIR/scenes.sh'" \
    --title "vox — a Discord CLI for humans and AI agents" \
    --window-size "${DEMO_WINDOW_SIZE:-100x32}" \
    --idle-time-limit "${DEMO_IDLE_LIMIT:-2}" \
    --output-format "${DEMO_CAST_FORMAT:-asciicast-v2}"; then
    rm -f "$CAST"
    fail "a scene failed, so the recording is incomplete — cast deleted. Re-run demo/scenes.sh directly to see the error."
fi

# A leaked token must never reach a committed cast. Fail loudly and delete it.
if grep -qF "$DISCORD_BOT_TOKEN" "$CAST" 2>/dev/null; then
    rm -f "$CAST"
    fail "the bot token appeared in the recording — cast deleted, nothing was kept"
fi
for pattern in DISCORD_BOT_TOKEN DISCORD_TOKEN DISCORD_WEBHOOK_URL; do
    if grep -q "$pattern=" "$CAST" 2>/dev/null; then
        rm -f "$CAST"
        fail "a $pattern assignment appeared in the recording — cast deleted"
    fi
done
printf '\nSecret scan: clean.\n'

if ((make_gif)); then
    "$DEMO_DIR/gif.sh" || printf 'record.sh: GIF step skipped.\n' >&2
fi

cat <<SUMMARY

Recorded $CAST
Play it:  demo/play.sh

The cast legitimately contains this server's name, channel and message IDs,
and the bot's name. Review it before committing if that matters to you.
SUMMARY
