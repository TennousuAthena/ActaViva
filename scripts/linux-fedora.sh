#!/usr/bin/env bash
# End-to-end Fedora RPM and AppImage verification inside a disposable Fedora container.
# Never run on a developer workstation.
#
# Tests:
# 1. Inspect RPM Requires and resolve every dependency via dnf against default Fedora
#    repos only (logging source repos and any missing capabilities).
# 2. Install the built x64 RPM via dnf (without pre-installing GTK/WebKit/GStreamer).
# 3. Run independent post-install checks (continuing on individual failure to report all):
#    - Installed RPM files, desktop entry, and icons
#    - libtinyasr.so dynamic links and ABI v10
#    - GStreamer AAC decoding via default Fedora libavcodec-free on a synthesized M4A
#    - Non-root bubblewrap namespace sandbox (app sandbox stays enabled)
#    - Non-root RPM CLI (--version, list) and GUI open/close (CHECK_TINYASR_MAPPED=1)
#    - Non-root AppImage CLI and GUI open/close in the same Fedora environment
#    - RPM uninstall cleanup (files, desktop entry, icons removed; user library kept)
set -euo pipefail

repo_dir="${1:-/repo}"
artifact_dir="${2:-/artifacts}"
diag_dir="${3:-/diagnostics}"
synth_m4a="${4:-/synth/sample.m4a}"
mkdir -p "$diag_dir"

log_file="$diag_dir/fedora.log"
exec > >(tee -a "$log_file") 2>&1

step="init"
fail_trap() {
    local code=$?
    if (( code != 0 )); then
        echo "[fedora] FAILED at step=$step (exit $code)" >&2
    fi
    exit "$code"
}
trap fail_trap EXIT

log() {
    printf '[fedora %s] %s\n' "$(date -u +%H:%M:%S)" "$*"
}

retry_dnf() {
    local attempt
    for attempt in 1 2 3; do
        if dnf --setopt=timeout=30 --setopt=retries=3 "$@"; then
            return 0
        fi
        if (( attempt < 3 )); then
            log "dnf failed (attempt $attempt/3), retrying in 5s: dnf $*"
            sleep 5
        fi
    done
    return 1
}

run_as_tester() {
    runuser -u tester -- env \
        HOME=/home/tester \
        USER=tester \
        LOGNAME=tester \
        XDG_RUNTIME_DIR=/tmp/runtime-tester \
        PATH=/usr/local/bin:/usr/bin:/bin \
        "$@"
}

check_names=()
check_statuses=()
failed_checks=0

run_check() {
    local name="$1"
    shift
    step="$name"
    log "--- CHECK START: $name ---"
    local rc=0
    set +e
    ( set -euo pipefail; "$@" )
    rc=$?
    set -e
    check_names+=("$name")
    if (( rc == 0 )); then
        check_statuses+=("PASS")
        log "--- CHECK PASS: $name ---"
    else
        check_statuses+=("FAIL($rc)")
        failed_checks=$((failed_checks + 1))
        log "--- CHECK FAIL: $name (exit $rc) ---"
    fi
}

step="locate-artifacts"
cat /etc/os-release
shopt -s nullglob
rpms=("$artifact_dir"/ActaViva-*-linux-x64.rpm "$artifact_dir"/*/ActaViva-*-linux-x64.rpm)
appimages=("$artifact_dir"/ActaViva-*-linux-x64.AppImage "$artifact_dir"/*/ActaViva-*-linux-x64.AppImage)
shopt -u nullglob
if (( ${#rpms[@]} != 1 )); then
    echo "Expected 1 x64 RPM under $artifact_dir, found ${#rpms[@]}" >&2
    exit 1
fi
if (( ${#appimages[@]} != 1 )); then
    echo "Expected 1 x64 AppImage under $artifact_dir, found ${#appimages[@]}" >&2
    exit 1
fi
rpm_pkg="${rpms[0]}"
appimg_src="${appimages[0]}"
log "RPM: $rpm_pkg"
log "AppImage: $appimg_src"
log "Synth M4A: $synth_m4a"
test -f "$synth_m4a" || { echo "Missing synthesized M4A fixture: $synth_m4a" >&2; exit 1; }

step="record-default-repos"
{
    echo "=== /etc/os-release ==="
    cat /etc/os-release
    echo
    echo "=== Enabled default Fedora repos ==="
    dnf repolist
    echo
    echo "=== RPM Requires ==="
    rpm -qp --requires "$rpm_pkg"
    echo
    echo "=== RPM File List ==="
    rpm -qpl "$rpm_pkg"
} | tee "$diag_dir/rpm-deps.log"

step="check-rpm-requires-resolution"
log "Checking default-repo availability for every non-rpmlib RPM dependency..."
missing_reqs=0
{
    echo
    echo "=== Dependency resolution against default Fedora repos ==="
    while IFS= read -r req; do
        [[ -n "$req" ]] || continue
        [[ "$req" == rpmlib\(* ]] && continue
        providers="$(retry_dnf -q repoquery --whatprovides "$req" --queryformat '%{name}-%{version}-%{release}.%{arch} [%{repoid}]\n' 2>&1 || true)"
        if [[ -z "$providers" ]]; then
            echo "MISSING: $req"
            missing_reqs=$((missing_reqs + 1))
        else
            first="$(printf '%s\n' "$providers" | head -n 3 | tr '\n' '; ')"
            echo "OK: $req -> $first"
        fi
    done < <(rpm -qp --requires "$rpm_pkg")
} | tee -a "$diag_dir/rpm-deps.log"

if (( missing_reqs > 0 )); then
    echo "ERROR: $missing_reqs RPM dependency requirement(s) could not be resolved from default Fedora repos!" >&2
    exit 1
fi

step="dnf-install-rpm"
log "Installing x64 RPM via dnf (letting dnf resolve dependencies from default repos)..."
retry_dnf install -y "$rpm_pkg" | tee "$diag_dir/dnf-install.log"

{
    echo
    echo "=== Installed key runtime packages and source repos ==="
    for pkg in actaviva gtk4 webkitgtk6.0 bubblewrap gstreamer1 gstreamer1-plugins-base gstreamer1-plugins-good gstreamer1-plugin-libav libavcodec-free; do
        if rpm -q "$pkg" >/dev/null 2>&1; then
            repo_src="$(dnf -q repoquery --installed --queryformat '%{from_repo}\n' "$pkg" 2>/dev/null | head -n 1 || true)"
            echo "INSTALLED: $(rpm -q "$pkg") [from_repo=${repo_src:-unknown}]"
        else
            echo "NOT-INSTALLED: $pkg"
        fi
    done
} | tee -a "$diag_dir/rpm-deps.log"

step="install-test-harness"
# Install ONLY headless X11 / test harness tools (never GTK, WebKitGTK or GStreamer,
# which must already have been pulled in by the RPM).
log "Installing headless X11 test harness tools..."
retry_dnf install -y \
    xorg-x11-server-Xvfb \
    xwininfo \
    xprop \
    xdotool \
    openbox \
    dbus-daemon \
    procps-ng \
    findutils \
    shadow-utils \
    util-linux \
    grep \
    python3

step="setup-nonroot-user"
if ! id -u tester >/dev/null 2>&1; then
    useradd -m -s /bin/bash tester
fi
mkdir -p /tmp/runtime-tester
chmod 700 /tmp/runtime-tester
chown tester:tester /tmp/runtime-tester

probe_dir="/home/tester/library"
voices_dir="/home/tester/voices"
mkdir -p "$probe_dir" "$voices_dir"
python3 -c 'import os; open("/home/tester/library/library.probe", "wb").write(os.urandom(128))'
probe_hash="$(sha256sum "$probe_dir/library.probe" | awk '{print $1}')"
appimg_work="/home/tester/ActaViva-x64.AppImage"
cp "$appimg_src" "$appimg_work"
chmod 755 "$appimg_work"
ai_home="/home/tester/appimage-library"
ai_voices="/home/tester/appimage-voices"
mkdir -p "$ai_home" "$ai_voices"
chown -R tester:tester /home/tester

# Never disable WebKitGTK's web process sandbox.
unset WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS

check_rpm_files() {
    for f in /usr/bin/actaviva /opt/actaviva/actaviva /opt/actaviva/libSqlitecore.so /opt/actaviva/libtinyasr.so /usr/share/applications/actaviva.desktop; do
        test -e "$f" || { echo "Expected RPM file missing: $f" >&2; return 1; }
    done
    local icon_count
    icon_count="$(find /usr/share/icons -type f -name '*actaviva*' | wc -l)"
    test "$icon_count" -ge 1 || { echo "Expected at least 1 actaviva icon under /usr/share/icons" >&2; return 1; }
    log "Verified installed RPM files (icons=$icon_count)"
}

check_tinyasr_so() {
    local ldd_out
    ldd_out="$(ldd /opt/actaviva/libtinyasr.so)"
    echo "$ldd_out"
    if grep -Fq 'not found' <<< "$ldd_out"; then
        echo "libtinyasr.so has unresolved shared libraries" >&2
        return 1
    fi
    python3 -c '
import ctypes
lib = ctypes.CDLL("/opt/actaviva/libtinyasr.so")
ver = lib.tinyasr_version()
print(f"libtinyasr.so loaded directly, ABI version={ver}")
assert ver == 10, f"expected TinyASR ABI 10, got {ver}"
'
}

check_aac_decode() {
    local aac_log="$diag_dir/aac-decode.log"
    local decoded_wav="/tmp/fedora-aac-decoded.wav"
    rm -f "$decoded_wav"
    {
        echo "=== GStreamer AAC / MP4 elements installed via default Fedora RPM deps ==="
        gst-inspect-1.0 | grep -iE 'aac|libav|qtdemux|isomp4' || true
        echo
        echo "=== gst-inspect-1.0 avdec_aac ==="
        gst-inspect-1.0 avdec_aac || echo "(avdec_aac not found)"
        echo
        echo "=== gst-inspect-1.0 fdkaacdec ==="
        gst-inspect-1.0 fdkaacdec || echo "(fdkaacdec not found)"
        echo
        echo "=== gst-inspect-1.0 qtdemux ==="
        gst-inspect-1.0 qtdemux || echo "(qtdemux not found)"
    } | tee "$aac_log"

    if ! (gst-inspect-1.0 avdec_aac >/dev/null 2>&1 || gst-inspect-1.0 fdkaacdec >/dev/null 2>&1 || gst-inspect-1.0 faad >/dev/null 2>&1); then
        echo "ERROR: No GStreamer AAC decoder element (avdec_aac/fdkaacdec/faad) found with default Fedora repos" | tee -a "$aac_log" >&2
        return 1
    fi

    log "Decoding synthesized M4A ($synth_m4a) via GStreamer decodebin..."
    if ! gst-launch-1.0 -v \
        filesrc location="$synth_m4a" ! \
        decodebin ! \
        audioconvert ! \
        audio/x-raw,format=S16LE,channels=1,rate=16000 ! \
        wavenc ! \
        filesink location="$decoded_wav" >>"$aac_log" 2>&1; then
        echo "ERROR: GStreamer decodebin failed to decode synthesized M4A on default Fedora libavcodec-free" | tee -a "$aac_log" >&2
        tail -n 40 "$aac_log" >&2
        return 1
    fi

    python3 - "$decoded_wav" <<'PY' | tee -a "$aac_log"
import math, struct, sys, wave

path = sys.argv[1]
with wave.open(path, "rb") as w:
    ch, sw, rate, frames = w.getnchannels(), w.getsampwidth(), w.getframerate(), w.getnframes()
    raw = w.readframes(frames)
samples = struct.unpack(f"<{len(raw)//2}h", raw)
rms = math.sqrt(sum(s * s for s in samples) / max(len(samples), 1))
print(f"Decoded M4A -> WAV OK: channels={ch} width={sw} rate={rate} frames={frames} rms={rms:.1f}")
assert ch == 1 and sw == 2 and rate == 16000, f"unexpected format: {ch}/{sw}/{rate}"
assert frames >= 4000, f"decoded audio too short: {frames} frames"
assert rms > 100.0, f"decoded audio appears silent (rms={rms:.1f})"
PY
    rm -f "$decoded_wav"
}

check_bwrap_sandbox() {
    log "Container /proc mounts:"
    mount | grep '/proc' || true
    run_as_tester bwrap --ro-bind / / --dev /dev --proc /proc --unshare-pid true
    log "Verified non-root bubblewrap user/pid/mount namespace sandbox works (app sandbox enabled)"
}

check_rpm_cli_and_gui() {
    local rpm_ver
    rpm_ver="$(run_as_tester env ACTAVIVA_HOME="$probe_dir" ACTAVIVA_VOICEPRINTS="$voices_dir" /usr/bin/actaviva --version)"
    log "RPM version: $rpm_ver"
    if [[ -n "${RELEASE_VERSION:-}" && "$rpm_ver" != "actaviva $RELEASE_VERSION" ]]; then
        echo "Version mismatch: got '$rpm_ver', expected 'actaviva $RELEASE_VERSION'" >&2
        return 1
    fi
    run_as_tester env ACTAVIVA_HOME="$probe_dir" ACTAVIVA_VOICEPRINTS="$voices_dir" /usr/bin/actaviva list
    test -f "$probe_dir/actaviva.db"
    log "Opening and closing RPM GUI via scripts/linux-close.sh (with CHECK_TINYASR_MAPPED=1)..."
    mkdir -p "$diag_dir/close-rpm"
    chown tester:tester "$diag_dir/close-rpm"
    run_as_tester env CHECK_TINYASR_MAPPED=1 CLOSE_DIAG_DIR="$diag_dir/close-rpm" xvfb-run -a dbus-run-session -- bash "$repo_dir/scripts/linux-close.sh" /usr/bin/actaviva
}

check_appimage_cli_and_gui() {
    local ai_ver
    ai_ver="$(run_as_tester env APPIMAGE_EXTRACT_AND_RUN=1 ACTAVIVA_HOME="$ai_home" ACTAVIVA_VOICEPRINTS="$ai_voices" "$appimg_work" --version)"
    log "AppImage version: $ai_ver"
    if [[ -n "${RELEASE_VERSION:-}" && "$ai_ver" != "actaviva $RELEASE_VERSION" ]]; then
        echo "AppImage version mismatch: got '$ai_ver', expected 'actaviva $RELEASE_VERSION'" >&2
        return 1
    fi
    run_as_tester env APPIMAGE_EXTRACT_AND_RUN=1 ACTAVIVA_HOME="$ai_home" ACTAVIVA_VOICEPRINTS="$ai_voices" "$appimg_work" list
    log "Opening and closing AppImage GUI via scripts/linux-close.sh (with CHECK_TINYASR_MAPPED=1)..."
    mkdir -p "$diag_dir/close-appimage"
    chown tester:tester "$diag_dir/close-appimage"
    run_as_tester env APPIMAGE_EXTRACT_AND_RUN=1 CHECK_TINYASR_MAPPED=1 CLOSE_DIAG_DIR="$diag_dir/close-appimage" xvfb-run -a dbus-run-session -- bash "$repo_dir/scripts/linux-close.sh" "$appimg_work"
}

check_rpm_uninstall_and_library() {
    local db_before=0
    if [[ -f "$probe_dir/actaviva.db" ]]; then
        db_before=1
    fi
    log "Uninstalling RPM via dnf remove -y actaviva..."
    retry_dnf remove -y actaviva

    if rpm -q actaviva >/dev/null 2>&1; then
        echo "RPM package actaviva is still installed after dnf remove" >&2
        return 1
    fi
    for p in /usr/bin/actaviva /opt/actaviva /usr/share/applications/actaviva.desktop; do
        if [[ -e "$p" ]]; then
            echo "Leftover path after RPM uninstall: $p" >&2
            return 1
        fi
    done
    local rem_icons
    rem_icons="$(find /usr/share/icons -type f -name '*actaviva*' 2>/dev/null || true)"
    if [[ -n "$rem_icons" ]]; then
        echo "Leftover icon files after RPM uninstall: $rem_icons" >&2
        return 1
    fi

    if (( db_before == 1 )); then
        test -f "$probe_dir/actaviva.db" || { echo "Library DB missing after RPM uninstall" >&2; return 1; }
    fi
    test -f "$probe_dir/library.probe" || { echo "Library probe missing after RPM uninstall" >&2; return 1; }
    local after_hash
    after_hash="$(sha256sum "$probe_dir/library.probe" | awk '{print $1}')"
    if [[ "$after_hash" != "$probe_hash" ]]; then
        echo "Library probe changed after RPM uninstall ($probe_hash -> $after_hash)" >&2
        return 1
    fi
    log "Verified RPM removed cleanly and user library preserved ($probe_hash, db_before=$db_before)"
}

run_check "rpm_files" check_rpm_files
run_check "tinyasr_so" check_tinyasr_so
run_check "aac_decode" check_aac_decode
run_check "bwrap_sandbox" check_bwrap_sandbox
run_check "rpm_cli_and_gui" check_rpm_cli_and_gui
run_check "appimage_cli_and_gui" check_appimage_cli_and_gui
run_check "rpm_uninstall_and_library" check_rpm_uninstall_and_library

step="summary"
log "=== FEDORA 45 CHECK SUMMARY ==="
for i in "${!check_names[@]}"; do
    log "  [${check_statuses[$i]}] ${check_names[$i]}"
done
if (( failed_checks > 0 )); then
    echo "[fedora] $failed_checks check(s) failed" >&2
    exit 1
fi
log "ALL FEDORA 45 CHECKS PASSED"
step="done"
