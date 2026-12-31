#!/usr/bin/env bash
# Run in a disposable X11 session. Closing the last window must release
# the same library for a separate CLI process without killing the app.
set -euo pipefail
root="$(mktemp -d)"
export ACTAVIVA_HOME="$root/library" ACTAVIVA_VOICEPRINTS="$root/voices" XDG_CONFIG_HOME="$root/config"
export GSK_RENDERER=cairo WEBKIT_DISABLE_DMABUF_RENDERER=1 GDK_DISABLE=shm
mkdir -p "$ACTAVIVA_HOME"
printf '%s' '{"guide":"done","agent_net":"off"}' > "$ACTAVIVA_HOME/settings.json"
openbox >/dev/null 2>&1 &
wm=$!
trap 'kill "$wm" 2>/dev/null || true' EXIT
# Xvfb can map the app before Openbox publishes its window activation support.
until xprop -root _NET_SUPPORTED | grep -w _NET_ACTIVE_WINDOW >/dev/null; do
    kill -0 "$wm" || exit 1
    if (( SECONDS >= 15 )); then echo 'Openbox did not become ready' >&2; exit 1; fi
    sleep 0.1
done
"$1" &
app=$!
window=""
for _ in $(seq 1 180); do
    kill -0 "$app" || exit 1
    pid="$app"
    child="$(pgrep -P "$app" -n 2>/dev/null || true)"
    if [[ -n "$child" ]]; then pid="$child"; fi
    window="$(xdotool search --onlyvisible --pid "$pid" 2>/dev/null | head -1 || true)"
    if [[ -n "$window" ]]; then break; fi
    sleep 0.25
done
[[ -n "$window" ]]
# A successful process before closing would make the release check vacuous.
if "$1" process >"$root/busy.log" 2>&1; then exit 1; fi
xdotool windowactivate --sync "$window" key alt+F4
timeout 30 tail --pid="$app" -f /dev/null
wait "$app"
"$1" process
rm -rf "$root"
