# vox demo

A recorded terminal session showing vox against a live Discord server. Every
command in the recording runs for real — nothing is faked or replayed from a
transcript.

![vox demo](vox.gif)

## Re-recording

```sh
task demo
# or: demo/record.sh
```

`record.sh` builds `bin/vox`, verifies the bot's access with `vox doctor`,
sweeps up channels left behind by any interrupted run, records
`demo/vox.cast`, scans the result for leaked credentials, and renders
`demo/vox.gif`.

Pass `--no-gif` to skip the GIF, or run `demo/gif.sh` on its own to re-render
from an existing cast without recording again.

## Prerequisites

| Tool | Needed for |
| --- | --- |
| `asciinema` | recording and playback |
| `jq` | capturing IDs from `--json` output in the scenes |
| `go` | building `bin/vox` |
| `agg` | rendering the GIF (optional; `gif.sh` explains how to install it) |
| `ffmpeg` | only if you add a `voice play` or `voice speak` scene |

## Configuration

Copy `demo.env.example` to `demo/demo.env` and set at least `VOX_DEMO_SERVER`:

```sh
cp demo/demo.env.example demo/demo.env
```

The bot token is read from the file named by `VOX_DEMO_TOKEN_FILE`
(`~/vox-bot-discord-token` by default), or from an exported
`DISCORD_BOT_TOKEN`. Keeping it in a file rather than in `demo.env` keeps it
out of shell history and out of the repository. Both `demo.env` and the
demo-local `demo/.vox/` config directory are gitignored.

The bot needs the `messaging`, `moderation`, and `admin` permission bundles,
plus the Message Content privileged intent for the live-events scene:

```sh
vox bot invite --bundle messaging,moderation,admin
```

An unverified application reports `Intent message-content: limited` in
`vox bot show`. That is enabled but not yet review-approved, and message
content is delivered normally until the bot reaches Discord's review
threshold.

The Server Members and Presence intents stay off, which is why the
live-events scene passes `--events messages,reactions` rather than using the
default event set. The default includes `members`, and the Gateway rejects an
unauthorized intent outright with `close 4014: Disallowed intent(s)` instead
of degrading. The scene also passes `--include-bots`, since the messages it
is demonstrating are sent by the bot itself and bot traffic is ignored by
default.

## What the recording does to the server

The demo creates a text channel named `vox-demo` and a voice channel named
`vox-demo-voice`, posts a message, a reaction and a poll in the text channel,
joins the voice channel once, and deletes both channels at the end. A `trap`
removes them even if a scene fails or you interrupt the run, and `record.sh`
sweeps up stragglers before recording, so re-recording is always idempotent.

Nothing else is mutated. The `server diff` scene is read-only: specs are
additive, and `demo/spec/release-pipeline.yaml` is never applied. The
`--profile readonly` scene is expected to fail with exit code 3 — that is the
guardrail being demonstrated, not a broken demo.

## Editing the demo

`scenes.sh` is the content; everything else is plumbing.

- `type_and_run '<command>' [pause]` types a command, runs it for real, then
  pauses. Because it uses `eval` in the calling shell, pipelines and variable
  assignments work exactly as typed, so later scenes can use IDs captured by
  earlier ones.
- `narrate '<text>'` types a dim `# ...` aside that is never executed.
- `heading '<text>'` starts a new chapter.

Pacing is set by `DEMO_TYPE_DELAY` (seconds per character) and `DEMO_BEAT`
(default pause after each command), both settable in `demo.env`.

If you add a scene that creates something on Discord, record its ID in a
variable and add that variable to `cleanup` so re-recording stays clean.

## Credentials and privacy

`record.sh` greps the finished cast for the bot token and for
`DISCORD_BOT_TOKEN=`, `DISCORD_TOKEN=`, and `DISCORD_WEBHOOK_URL=`
assignments. If any appears, the cast is deleted and the run fails rather than
leaving a secret in a file that is about to be committed.

That check cannot cover what the recording legitimately shows: the server's
name, its channel and message IDs, the bot's name, and any message authors
visible in the `listen` scene. Record against a server you are willing to have
on camera, since `vox.cast` and `vox.gif` are committed.
