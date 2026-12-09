#!/usr/bin/env bash
# The content of the vox demo. Edit this file to change what the recording
# shows; record.sh handles the environment, recording, and safety checks.
#
# record.sh exports VOX, VOX_DEMO_SERVER, and DISCORD_BOT_TOKEN before this
# script runs, so no credential handling appears on camera.
#
# Scene commands are literal text that type_and_run expands later with eval,
# which shellcheck cannot see through: single-quoted expansions are deliberate,
# and variables referenced only inside those strings look unused.
# shellcheck disable=SC2016,SC2034

set -euo pipefail

DEMO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=demo/lib/term.sh
source "$DEMO_DIR/lib/term.sh"

vox="$VOX"
server="$VOX_DEMO_SERVER"

# Channels the demo creates, torn down by cleanup even if a scene fails.
text_channel=""
voice_channel=""
listen_pid=""

cleanup() {
    local status=$?
    set +e
    [[ -n "$listen_pid" ]] && kill "$listen_pid" >/dev/null 2>&1
    for channel in "$text_channel" "$voice_channel"; do
        [[ -n "$channel" ]] && "$vox" channel delete "$channel" --yes >/dev/null 2>&1
    done
    return "$status"
}
trap cleanup EXIT

printf '\n'
heading 'vox — a Discord CLI for humans and AI agents'

narrate 'one static binary, no runtime dependencies for text features'
type_and_run "$vox version"

narrate 'doctor checks local setup and the bot'"'"'s live permissions'
type_and_run "$vox doctor --server \"\$server\"" 1.8

heading 'Messaging'

type_and_run "$vox server list"

narrate 'every command speaks --json, so ids are easy to capture'
type_and_run "text_channel=\$($vox channel create \"\$server\" vox-demo --type text --topic 'Recorded vox demo' --json | jq -r .id)" 0.4
type_and_run 'echo "$text_channel"'

type_and_run "message_id=\$($vox message send \"\$text_channel\" 'Shipped from the terminal.' \\
  --embed-title 'vox' --embed-color 5865F2 \\
  --embed-desc 'Discord from your shell, or from an agent.' \\
  --embed-field 'Binary::single, CGO-free::true' \\
  --embed-field 'Serve actions::73::true' --json | jq -r .id)" 0.4
type_and_run "$vox reaction add \"\$text_channel\" \"\$message_id\" 🚀"
type_and_run "$vox poll create \"\$text_channel\" 'Ship it?' 'Ship it' 'Needs review' --emoji 🚀 --emoji 🔍" 1.4
type_and_run "$vox message list \"\$text_channel\"" 1.6

heading 'Live events'

narrate 'listen streams the Gateway as compact NDJSON'
type_and_run "$vox listen --json --events messages,reactions --include-bots --channel \"\$text_channel\" & listen_pid=\$!" 3.5
type_and_run "$vox message send \"\$text_channel\" 'this arrives on the event stream' >/dev/null" 2.5
type_and_run "$vox reaction add \"\$text_channel\" \"\$message_id\" 👀 >/dev/null" 2.5
type_and_run 'kill "$listen_pid" 2>/dev/null || true; wait "$listen_pid" 2>/dev/null || true' 1

heading 'Guardrails'

narrate 'permission profiles fail closed, before any API call'
type_and_run "$vox permission profiles"
type_and_run "$vox --profile readonly channel delete \"\$text_channel\" --yes || echo \"exit code: \$?\"" 1.6

heading 'Server as code'

narrate 'specs are additive — this one describes only a release pipeline'
type_and_run "cat demo/spec/release-pipeline.yaml" 1.6
type_and_run "$vox server diff \"\$server\" demo/spec/release-pipeline.yaml" 2

heading 'Voice with pure-Go DAVE E2EE'

type_and_run "voice_channel=\$($vox channel create \"\$server\" vox-demo-voice --type voice --json | jq -r .id)" 0.4
type_and_run "$vox voice join \"\$voice_channel\"" 1.6

heading 'Built for agents'

narrate 'one call describes the whole CLI and the serve protocol'
type_and_run "$vox schema --json | jq '{commands: (.commands|length), serve_actions: (.serve_actions|length), profiles: (.profiles|keys)}'" 1.8

heading 'Cleanup'

narrate 'the demo removes everything it created'
type_and_run "$vox channel delete \"\$text_channel\" --yes"
type_and_run "$vox channel delete \"\$voice_channel\" --yes" 0.6
text_channel=""
voice_channel=""
listen_pid=""

printf '\n'
narrate 'github.com/cafecito-games/vox'
beat 2
