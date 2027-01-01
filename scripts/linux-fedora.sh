#!/usr/bin/env bash
# End-to-end Fedora RPM and AppImage verification inside a disposable Fedora container.
# Never run on a developer workstation.
#
# Tests:
# 1. Inspect RPM Requires and resolve every dependency via dnf against default Fedora
#    repos only (logging source repos and any missing capabilities).
# 2. Install the built x64 RPM via dnf (without pre-installing GTK/WebKit/GStreamer).
# 3. Verify installed files, desktop entry, icons, and libtinyasr.so ABI v10.
# 4. Run actaviva --version, list, and scripts/linux-close.sh as a non-root user
#    with WebKitGTK's own bubblewrap sandbox enabled (verifying libtinyasr.so is mapped
#    into the running actaviva process).
# 5. Run the x64 AppImage (--version, list, linux-close.sh with CHECK_TINYASR_MAPPED=1)
#    in the same Fedora environment.
# 6. Uninstall the RPM via dnf and verify program files, menu entry and icons are removed
#    while the user's library remains untouched.
set -euo pipefail

repo_dir="${1:-/repo}"
artifact_dir="${2:-/artifacts}"
diag_dir="${3:-/diagnostics}"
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
    for pkg in actaviva gtk4 webkitgtk6.0 bubblewrap gstreamer1-plugins-base gstreamer1-plugins-good gstreamer1-plugin-libav; do
        if rpm -q "$pkg" >/dev/null 2>&1; then
            repo_src="$(dnf -q repoquery --installed --queryformat '%{from_repo}\n' "$pkg" 2>/dev/null | head -n 1 || true)"
            echo "INSTALLED: $(rpm -q "$pkg") [from_repo=${repo_src:-unknown}]"
        else
            echo "NOT-INSTALLED: $pkg"
        fi
    done
} | tee -a "$diag_dir/rpm-deps.log"

step="verify-rpm-files"
for f in /usr/bin/actaviva /opt/actaviva/actaviva /opt/actaviva/libSqlitecore.so /opt/actaviva/libtinyasr.so /usr/share/applications/actaviva.desktop; do
    test -e "$f" || { echo "Expected RPM file missing: $f" >&2; exit 1; }
done
shopt -s nullglob globstar
icons=(/usr/share/icons/**/*actaviva*)
shopt -u nullglob globstar
icon_count="${#icons[@]}"
test "$icon_count" -ge 1 || { echo "Expected at least 1 actaviva icon under /usr/share/icons" >&2; exit 1; }
log "Verified installed RPM files (icons=$icon_count)"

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

step="verify-tinyasr-so"
log "Checking libtinyasr.so dynamic links and ABI v10..."
ldd_out="$(ldd /opt/actaviva/libtinyasr.so)"
echo "$ldd_out"
if grep -Fq 'not found' <<< "$ldd_out"; then
    echo "libtinyasr.so has unresolved shared libraries" >&2
    exit 1
fi
python3 -c '
import ctypes
lib = ctypes.CDLL("/opt/actaviva/libtinyasr.so")
ver = lib.tinyasr_version()
print(f"libtinyasr.so loaded directly, ABI version={ver}")
assert ver == 10, f"expected TinyASR ABI 10, got {ver}"
'

step="setup-nonroot-user"
if ! id -u tester >/dev/null 2>&1; then
    useradd -m -s /bin/bash tester
fi
# Ensure WebKitGTK's bubblewrap sandbox is NOT disabled and actually works as non-root.
unset WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS
su -s /bin/bash tester -c 'bwrap --ro-bind / / --dev /dev --proc /proc --unshare-pid true'
log "Verified non-root bubblewrap user/pid/mount namespace sandbox works (app sandbox enabled)"

probe_dir="/home/tester/library"
voices_dir="/home/tester/voices"
mkdir -p "$probe_dir" "$voices_dir"
python3 -c 'import os; open("/home/tester/library/library.probe", "wb").write(os.urandom(128))'
probe_hash="$(sha256sum "$probe_dir/library.probe" | awk '{print $1}')"
chown -R tester:tester /home/tester

step="rpm-cli-and-gui"
log "Running RPM CLI (--version, list) as non-root tester..."
rpm_ver="$(su -s /bin/bash tester -c "ACTAVIVA_HOME='$probe_dir' ACTAVIVA_VOICEPRINTS='$voices_dir' /usr/bin/actaviva --version")"
log "RPM version: $rpm_ver"
if [[ -n "${RELEASE_VERSION:-}" && "$rpm_ver" != "actaviva $RELEASE_VERSION" ]]; then
    echo "Version mismatch: got '$rpm_ver', expected 'actaviva $RELEASE_VERSION'" >&2
    exit 1
fi
su -s /bin/bash tester -c "ACTAVIVA_HOME='$probe_dir' ACTAVIVA_VOICEPRINTS='$voices_dir' /usr/bin/actaviva list"
test -f "$probe_dir/actaviva.db"

log "Opening and closing RPM GUI via scripts/linux-close.sh (with CHECK_TINYASR_MAPPED=1)..."
su -s /bin/bash tester -c "CHECK_TINYASR_MAPPED=1 xvfb-run -a dbus-run-session -- bash '$repo_dir/scripts/linux-close.sh' /usr/bin/actaviva"
log "PASS: RPM CLI, TinyASR dynamic load, and GUI open/close"

step="appimage-cli-and-gui"
appimg_work="/home/tester/ActaViva-x64.AppImage"
cp "$appimg_src" "$appimg_work"
chmod 755 "$appimg_work"
chown tester:tester "$appimg_work"

log "Running x64 AppImage (--version, list, linux-close.sh) in the same Fedora environment..."
ai_home="/home/tester/appimage-library"
ai_voices="/home/tester/appimage-voices"
mkdir -p "$ai_home" "$ai_voices"
chown -R tester:tester "$ai_home" "$ai_voices"

ai_ver="$(su -s /bin/bash tester -c "APPIMAGE_EXTRACT_AND_RUN=1 ACTAVIVA_HOME='$ai_home' ACTAVIVA_VOICEPRINTS='$ai_voices' '$appimg_work' --version")"
log "AppImage version: $ai_ver"
if [[ -n "${RELEASE_VERSION:-}" && "$ai_ver" != "actaviva $RELEASE_VERSION" ]]; then
    echo "AppImage version mismatch: got '$ai_ver', expected 'actaviva $RELEASE_VERSION'" >&2
    exit 1
fi
su -s /bin/bash tester -c "APPIMAGE_EXTRACT_AND_RUN=1 ACTAVIVA_HOME='$ai_home' ACTAVIVA_VOICEPRINTS='$ai_voices' '$appimg_work' list"
su -s /bin/bash tester -c "APPIMAGE_EXTRACT_AND_RUN=1 CHECK_TINYASR_MAPPED=1 xvfb-run -a dbus-run-session -- bash '$repo_dir/scripts/linux-close.sh' '$appimg_work'"
log "PASS: AppImage CLI, TinyASR dynamic load, and GUI open/close"

step="uninstall-rpm"
log "Uninstalling RPM via dnf remove -y actaviva..."
retry_dnf remove -y actaviva

if rpm -q actaviva >/dev/null 2>&1; then
    echo "RPM package actaviva is still installed after dnf remove" >&2
    exit 1
fi
for p in /usr/bin/actaviva /opt/actaviva /usr/share/applications/actaviva.desktop; do
    if [[ -e "$p" ]]; then
        echo "Leftover path after RPM uninstall: $p" >&2
        exit 1
    fi
done
rem_icons="$(find /usr/share/icons -type f -name '*actaviva*' 2>/dev/null || true)"
if [[ -n "$rem_icons" ]]; then
    echo "Leftover icon files after RPM uninstall: $rem_icons" >&2
    exit 1
fi

step="verify-library-preserved"
test -f "$probe_dir/actaviva.db" || { echo "Library DB missing after RPM uninstall" >&2; exit 1; }
test -f "$probe_dir/library.probe" || { echo "Library probe missing after RPM uninstall" >&2; exit 1; }
after_hash="$(sha256sum "$probe_dir/library.probe" | awk '{print $1}')"
if [[ "$after_hash" != "$probe_hash" ]]; then
    echo "Library probe changed after RPM uninstall ($probe_hash -> $after_hash)" >&2
    exit 1
fi
log "PASS: RPM uninstalled cleanly and user library preserved ($probe_hash)"
step="done"
