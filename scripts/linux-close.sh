#!/usr/bin/env bash
# Run in a disposable X11 session. Sends an ICCCM WM_DELETE_WINDOW ClientMessage
# directly to the application window (never XDestroyWindow / XKillClient and never
# simulated keyboard input) and requires the window and process to exit cleanly
# without retries so a real close bug fails immediately.
set -euo pipefail
target="$1"
close_mode="${CLOSE_MODE:-wm_delete}"
diag_dir="${CLOSE_DIAG_DIR:-}"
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

send_wm_delete() {
    local win_id="$1"
    python3 - "$win_id" <<'PY'
import ctypes
import sys

win_id = int(sys.argv[1])
x11 = ctypes.CDLL("libX11.so.6")
x11.XOpenDisplay.argtypes = [ctypes.c_char_p]
x11.XOpenDisplay.restype = ctypes.c_void_p
x11.XInternAtom.argtypes = [ctypes.c_void_p, ctypes.c_char_p, ctypes.c_int]
x11.XInternAtom.restype = ctypes.c_ulong
x11.XSendEvent.argtypes = [ctypes.c_void_p, ctypes.c_ulong, ctypes.c_int, ctypes.c_long, ctypes.c_void_p]
x11.XSendEvent.restype = ctypes.c_int
x11.XSync.argtypes = [ctypes.c_void_p, ctypes.c_int]
x11.XCloseDisplay.argtypes = [ctypes.c_void_p]

class XClientMessageEvent(ctypes.Structure):
    _fields_ = [
        ("type", ctypes.c_int),
        ("serial", ctypes.c_ulong),
        ("send_event", ctypes.c_int),
        ("display", ctypes.c_void_p),
        ("window", ctypes.c_ulong),
        ("message_type", ctypes.c_ulong),
        ("format", ctypes.c_int),
        ("data", ctypes.c_long * 5),
        ("_pad", ctypes.c_long * 16),
    ]

dpy = x11.XOpenDisplay(None)
if not dpy:
    sys.exit("XOpenDisplay failed")
try:
    ev = XClientMessageEvent()
    ev.type = 33  # ClientMessage
    ev.send_event = 1
    ev.display = dpy
    ev.window = win_id
    ev.message_type = x11.XInternAtom(dpy, b"WM_PROTOCOLS", 0)
    ev.format = 32
    ev.data[0] = x11.XInternAtom(dpy, b"WM_DELETE_WINDOW", 0)
    ev.data[1] = 0  # CurrentTime
    if x11.XSendEvent(dpy, win_id, 0, 0, ctypes.byref(ev)) == 0:
        sys.exit("XSendEvent(WM_DELETE_WINDOW) failed")
    x11.XSync(dpy, 0)
finally:
    x11.XCloseDisplay(dpy)
PY
}

cleanup() {
    local code=$?
    if (( code != 0 )); then
        echo "linux-close.sh failed at step=$step mode=$close_mode target=$target (exit $code)" >&2
        if [[ -n "$window" ]]; then
            xprop -id "$window" >"$root/xprop.log" 2>&1 || true
        fi
        if [[ -n "$owner_pid" ]]; then
            local vis=""
            vis="$(xdotool search --onlyvisible --pid "$owner_pid" 2>/dev/null | head -1 || true)"
            echo "owner_pid=$owner_pid window=$window still_visible_window='${vis}'" >&2
        fi
        if [[ -n "$app" ]]; then
            echo "process tree for root pid=$app:" >&2
            ps -ef | grep -E "actaviva|AppImage|WebKit|openbox" | grep -v grep >&2 || true
        fi
        if [[ -n "$owner_pid" ]] && kill -0 "$owner_pid" 2>/dev/null; then
            echo "sending SIGQUIT to owner_pid=$owner_pid for full goroutine dump" >&2
            kill -QUIT "$owner_pid" 2>/dev/null || true
            sleep 0.5
        fi
        if [[ -n "$diag_dir" ]]; then
            mkdir -p "$diag_dir"
            for f in app.log openbox.log busy.log xprop.log; do
                if [[ -f "$root/$f" ]]; then
                    cp "$root/$f" "$diag_dir/$f" 2>/dev/null || true
                fi
            done
            printf 'step=%s\nmode=%s\ntarget=%s\nexit=%s\nroot_pid=%s\nowner_pid=%s\nwindow=%s\n' \
                "$step" "$close_mode" "$target" "$code" "$app" "$owner_pid" "$window" \
                >"$diag_dir/summary.txt" 2>/dev/null || true
            echo "Saved full failure diagnostics to $diag_dir" >&2
        fi
        if [[ -f "$root/app.log" ]]; then
            echo "--- app.log (complete) ---" >&2
            cat "$root/app.log" >&2 || true
        fi
        if [[ -f "$root/openbox.log" ]]; then
            echo "--- openbox.log (tail 80; complete saved in diag_dir) ---" >&2
            tail -n 80 "$root/openbox.log" >&2 || true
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
openbox --debug >"$root/openbox.log" 2>&1 &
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
if [[ "$close_mode" == "wm_delete" ]]; then
    # Send ICCCM WM_DELETE_WINDOW directly once (no retries: a missed close is a product bug).
    send_wm_delete "$window"
elif [[ "$close_mode" == "altf4" ]]; then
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
else
    echo "Unsupported CLOSE_MODE='$close_mode'" >&2
    exit 1
fi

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
    echo "Window $window remained visible 10s after $close_mode ($target)" >&2
    exit 1
fi

step="wait-exit"
timeout 30 tail --pid="$app" -f /dev/null
wait "$app"
app=""
if grep -q "window: close requested pid=$owner_pid$" "$root/app.log" 2>/dev/null; then
    echo "linux-close.sh: verified app received close-request pid=$owner_pid"
fi

step="verify-lock-released"
"$target" process
step="done"
