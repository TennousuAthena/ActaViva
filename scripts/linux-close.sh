#!/usr/bin/env bash
# Run in a disposable X11 session. Closing the last window must release
# the same library for a separate CLI process without killing the app.
set -euo pipefail
target="$1"
step="init"
root="$(mktemp -d)"
export ACTAVIVA_HOME="$root/library" ACTAVIVA_VOICEPRINTS="$root/voices" XDG_CONFIG_HOME="$root/config"
export GSK_RENDERER=cairo WEBKIT_DISABLE_DMABUF_RENDERER=1 GDK_DISABLE=shm
mkdir -p "$ACTAVIVA_HOME"
printf '%s' '{"guide":"done","agent_net":"off"}' > "$ACTAVIVA_HOME/settings.json"
wm=""
app=""
owner_pid=""
window=""
cleanup() {
    local code=$?
    if (( code != 0 )); then
        echo "linux-close.sh failed at step=$step target=$target (exit $code)" >&2
        if [[ -n "$owner_pid" ]]; then
            local vis=""
            vis="$(xdotool search --onlyvisible --pid "$owner_pid" 2>/dev/null | head -1 || true)"
            echo "owner_pid=$owner_pid window=$window still_visible_window='${vis}'" >&2
        fi
        if [[ -n "$app" ]]; then
            echo "process tree for root pid=$app:" >&2
            ps -ef | grep -E "actaviva|AppImage|WebKit" | grep -v grep >&2 || true
        fi
        if [[ -n "$owner_pid" ]] && kill -0 "$owner_pid" 2>/dev/null; then
            echo "sending SIGQUIT to owner_pid=$owner_pid for goroutine dump" >&2
            kill -QUIT "$owner_pid" 2>/dev/null || true
            sleep 0.5
        fi
        if [[ -f "$root/app.log" ]]; then
            echo "--- app.log (tail) ---" >&2
            tail -n 60 "$root/app.log" >&2 || true
        fi
        if [[ -f "$root/busy.log" ]]; then
            echo "--- busy.log ---" >&2
            cat "$root/busy.log" >&2 || true
        fi
    fi
    if [[ -n "$app" ]] && kill -0 "$app" 2>/dev/null; then kill "$app" 2>/dev/null || true; fi
    if [[ -n "$wm" ]]; then kill "$wm" 2>/dev/null || true; fi
    rm -rf "$root"
    exit "$code"
}
trap cleanup EXIT

# Collect root PID and all descendant PIDs (handles both direct DEB binaries
# that spawn WebKit child processes and AppImage wrappers that fork actaviva).
descendants() {
    local queue=("$1") pid child
    while (( ${#queue[@]} > 0 )); do
        pid="${queue[0]}"
        queue=("${queue[@]:1}")
        echo "$pid"
        while IFS= read -r child; do
            [[ -n "$child" ]] && queue+=("$child")
        done < <(pgrep -P "$pid" 2>/dev/null || true)
    done
}

step="start-openbox"
openbox >/dev/null 2>&1 &
wm=$!
# Xvfb can map the app before Openbox publishes its window activation support.
until xprop -root _NET_SUPPORTED | grep -w _NET_ACTIVE_WINDOW >/dev/null; do
    kill -0 "$wm" || exit 1
    if (( SECONDS >= 15 )); then echo "Openbox did not become ready ($target)" >&2; exit 1; fi
    sleep 0.1
done

step="launch-app"
"$target" >"$root/app.log" 2>&1 &
app=$!

step="wait-window"
for _ in $(seq 1 180); do
    kill -0 "$app" || exit 1
    # Read all PIDs before looping so breaking early never triggers SIGPIPE in descendants().
    mapfile -t pids < <(descendants "$app")
    for pid in "${pids[@]}"; do
        [[ -n "$pid" ]] || continue
        win="$(xdotool search --onlyvisible --pid "$pid" 2>/dev/null | head -1 || true)"
        if [[ -n "$win" ]]; then
            window="$win"
            owner_pid="$pid"
            break 2
        fi
    done
    sleep 0.25
done
if [[ -z "$window" ]]; then
    echo "Timed out waiting for visible window of $target (root pid=$app)" >&2
    exit 1
fi
echo "linux-close.sh: found window=$window pid=$owner_pid (root=$app) target=$target"

step="wait-page-rendered"
rendered=0
for _ in $(seq 1 180); do
    kill -0 "$app" || exit 1
    if grep -q "window: page rendered pid=$owner_pid$" "$root/app.log" 2>/dev/null; then
        rendered=1
        break
    fi
    sleep 0.25
done
if (( rendered != 1 )); then
    echo "Timed out waiting for 'window: page rendered pid=$owner_pid' in app.log ($target)" >&2
    exit 1
fi

if [[ "${CHECK_TINYASR_MAPPED:-0}" == "1" ]]; then
    step="verify-tinyasr-mapped"
    if ! grep -Fq 'libtinyasr.so' "/proc/$owner_pid/maps"; then
        echo "Expected libtinyasr.so to be mapped in /proc/$owner_pid/maps ($target)" >&2
        exit 1
    fi
    echo "linux-close.sh: verified libtinyasr.so mapped in pid=$owner_pid"
fi

step="verify-lock-held"
# A successful process before closing would make the release check vacuous.
if "$target" process >"$root/busy.log" 2>&1; then
    echo "Expected '$target process' to fail while GUI holds library lock" >&2
    exit 1
fi

step="close-window"
xdotool windowactivate --sync "$window"
active=""
for _ in $(seq 1 40); do
    active="$(xdotool getactivewindow 2>/dev/null || true)"
    if [[ "$active" == "$window" ]]; then
        break
    fi
    xdotool windowactivate "$window" 2>/dev/null || true
    sleep 0.05
done
if [[ "$active" != "$window" ]]; then
    echo "Window $window did not become active (active='$active') for $target" >&2
    exit 1
fi
xdotool key --clearmodifiers alt+F4

step="wait-window-closed"
win_closed=0
for _ in $(seq 1 100); do
    if ! kill -0 "$app" 2>/dev/null; then
        win_closed=1
        break
    fi
    still="$(xdotool search --onlyvisible --pid "$owner_pid" 2>/dev/null | head -1 || true)"
    if [[ -z "$still" ]]; then
        win_closed=1
        break
    fi
    sleep 0.1
done
if (( win_closed != 1 )); then
    echo "Window $window remained visible 10s after alt+F4 ($target)" >&2
    exit 1
fi

step="wait-exit"
timeout 30 tail --pid="$app" -f /dev/null
wait "$app"
app=""

step="verify-lock-released"
"$target" process
step="done"
