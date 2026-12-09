#!/usr/bin/env bash
# Terminal presentation helpers for the recorded vox demo.
#
# Commands are echoed character by character so the recording reads as a live
# session, then executed for real with eval in the caller's shell. eval is
# required so that pipelines, command substitution, and variable assignments in
# a scene behave exactly as a human typing them would, including assignments
# that later scenes depend on.

if [[ -t 1 ]] && [[ "${DEMO_NO_COLOR:-0}" != 1 ]]; then
    COLOR_RESET=$'\033[0m'
    COLOR_PROMPT=$'\033[38;5;111m'
    COLOR_COMMAND=$'\033[1;37m'
    COLOR_NARRATION=$'\033[38;5;245m'
    COLOR_HEADING=$'\033[1;38;5;219m'
else
    COLOR_RESET=''
    COLOR_PROMPT=''
    COLOR_COMMAND=''
    COLOR_NARRATION=''
    COLOR_HEADING=''
fi

# Seconds between typed characters, and the pause after a command finishes.
TYPE_DELAY="${DEMO_TYPE_DELAY:-0.022}"
BEAT="${DEMO_BEAT:-1.1}"
PROMPT="${DEMO_PROMPT:-$ }"

beat() {
    sleep "${1:-$BEAT}"
}

# Emit text one character at a time.
type_text() {
    local text="$1" index
    for ((index = 0; index < ${#text}; index++)); do
        printf '%s' "${text:index:1}"
        sleep "$TYPE_DELAY"
    done
}

# A dim "# ..." aside, typed at the prompt but never executed.
narrate() {
    printf '%s%s%s' "$COLOR_PROMPT" "$PROMPT" "$COLOR_RESET"
    printf '%s' "$COLOR_NARRATION"
    type_text "# $1"
    printf '%s\n' "$COLOR_RESET"
    beat 0.5
}

# A section title, to break the recording into chapters.
heading() {
    printf '\n%s▌ %s%s\n\n' "$COLOR_HEADING" "$1" "$COLOR_RESET"
    beat 0.6
}

# Type a command, run it, then pause. Extra args after the command string are
# passed to beat as the trailing pause, letting slower scenes linger.
type_and_run() {
    local command="$1" pause="${2:-$BEAT}"
    printf '%s%s%s' "$COLOR_PROMPT" "$PROMPT" "$COLOR_RESET"
    printf '%s' "$COLOR_COMMAND"
    type_text "$command"
    printf '%s\n' "$COLOR_RESET"
    beat 0.35
    eval "$command"
    beat "$pause"
}
