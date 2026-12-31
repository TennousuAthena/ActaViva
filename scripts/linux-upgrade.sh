#!/usr/bin/env bash
# Installs real packages. Only the disposable GitHub-hosted job may run it.
set -Eeuo pipefail
[[ $GITHUB_ACTIONS == true && $UPGRADE_RUNNER == github-hosted && $RUNNER_OS == Linux ]] || exit 2

old=dev.actaviva.app
new=moe.kiwi.actaviva
exe=/opt/actaviva/actaviva
desktop=/usr/share/applications/actaviva.desktop
profile=/usr/share/actaviva/actaviva-webkit
link=/etc/apparmor.d/actaviva-webkit
profiles=/sys/kernel/security/apparmor/profiles
files=(/opt/actaviva /usr/bin/actaviva "$desktop" /usr/share/mime/packages/actaviva.xml
       /usr/share/icons/hicolor/{256x256,512x512}/apps/actaviva.png)
root=$(mktemp -d "$RUNNER_TEMP/actaviva-upgrade.XXXXXX")
logs="$PWD/upgrade-diagnostics"
mkdir -p "$logs"
log() { echo "$*" | tee -a "$logs/install.log"; }

# Publish only package metadata and relative names of known test files. No
# settings, raw application output, account paths or process environments.
finish() {
    result=$?
    trap - ERR
    set +e
    if (( result )); then
        dpkg-query -W -f='${Package} ${Version} ${Status}\n' actaviva > "$logs/package.txt" 2>/dev/null
        {
            find /opt/actaviva -maxdepth 2 -printf '%P\n' 2>/dev/null
            for file in "${files[@]}"; do [[ ! -e $file && ! -L $file ]] || echo "$file"; done
            (cd "$root" && find . \( -name window-state.json -o -name '*.desktop' -o -name library.probe \) -print)
        } > "$logs/directories.txt"
    fi
    if [[ -n ${app:-} ]]; then kill "$app" 2>/dev/null; fi
    if [[ -n ${wm:-} ]]; then kill "$wm" 2>/dev/null; fi
    if [[ -n ${installed:-} ]]; then sudo dpkg --purge actaviva >/dev/null 2>&1; fi
    if [[ -n ${profile_loaded:-} ]]; then
        sudo apparmor_parser -R "$root/actaviva-upgrade" || result=1
    fi
    rm -rf "$root"
    exit "$result"
}
trap finish EXIT
trap 'log "Failed at line $LINENO (exit $?)"' ERR

previous="$PWD/previous/actaviva_0.8.4_amd64.deb"
mapfile -t candidates < <(find "$PWD/candidate" -type f -name 'ActaViva-*-linux-x64.deb')
[[ ${#candidates[@]} == 1 ]]
candidate=${candidates[0]}
for package in "$previous" "$candidate"; do
    [[ $(dpkg-deb -f "$package" Package) == actaviva && $(dpkg-deb -f "$package" Architecture) == amd64 ]]
done
[[ $(dpkg-deb -f "$previous" Version) == 0.8.4 ]]
dpkg-deb -R "$candidate" "$root/expected"

# Run both packaged hooks in a minimal root without AppArmor tools, policy
# directories or a mounted /proc. Never disable protection on the runner.
install -D "$(command -v busybox)" "$root/expected/bin/busybox"
ln -s busybox "$root/expected/bin/sh"
ln -s busybox "$root/expected/bin/readlink"
sudo chroot "$root/expected" /DEBIAN/postinst configure
[[ ! -e $root/expected/etc/apparmor.d ]]
sudo chroot "$root/expected" /DEBIAN/prerm remove
log 'Package hooks verified without AppArmor'

# A container may expose the sysctl and parser but deny kernel policy writes.
# Simulate this only inside the minimal root. Check both owned and prior links.
(
    cd "$root/expected"
    for cmd in cat grep rm ln; do ln -s busybox "bin/$cmd"; done
    mkdir -p dev proc/sys/kernel etc/apparmor.d/abi sys/kernel/security/apparmor
    # postinst redirects command -v to /dev/null. Without a writable target
    # the shell skips the parser before the simulated denial can run.
    touch dev/null
    echo 1 > proc/sys/kernel/apparmor_restrict_unprivileged_userns
    touch etc/apparmor.d/abi/4.0
    echo 'actaviva-webkit (unconfined)' > sys/kernel/security/apparmor/profiles
    printf '#!/bin/sh\necho "$2" >&2\nexit 1\n' > bin/apparmor_parser
    chmod +x bin/apparmor_parser
    sudo chroot . /DEBIAN/postinst configure 2> warning
    grep -Fxq -- '--replace' warning
    grep -q 'could not be loaded' warning
    [[ ! -L .$link ]]
    ln -s "$profile" ".$link"
    sudo chroot . /DEBIAN/postinst configure 2> warning
    grep -Fxq -- '--replace' warning
    grep -q 'could not be loaded' warning
    [[ -L .$link ]]
    sudo chroot . /DEBIAN/prerm remove 2> warning
    grep -Fxq -- '--remove' warning
    grep -q 'could not be unloaded' warning
    [[ ! -L .$link ]]
)
log 'Denied AppArmor loads and unloads did not block package management'

check_absent() {
    [[ -z $(dpkg-query -W -f='${Package}' actaviva 2>/dev/null || true) ]]
    for file in "${files[@]}" /usr/share/actaviva "$link"; do [[ ! -e $file && ! -L $file ]]; done
    check_no_profiles
}
check_installed() {
    [[ $(dpkg-query -W -f='${Package} ${Status}\n' '*actaviva*') == 'actaviva install ok installed' ]]
    [[ $(readlink -f /usr/bin/actaviva) == "$exe" && -x $exe ]]
    [[ $(find /opt/actaviva -iname actaviva -type f) == "$exe" ]]
    [[ $(find /usr/share/applications -iname '*actaviva*.desktop') == "$desktop" ]]
    grep -Fxq "Exec=$exe %U" "$desktop"
    for scheme in actaviva jide; do grep -Fq "x-scheme-handler/$scheme;" "$desktop"; done
    for file in "${files[@]}"; do [[ $(dpkg-query -S "$file") == "actaviva: $file" ]]; done
}
package_step() {
    log "$1"
    shift
    local code=0
    { sudo env LC_ALL=C DEBIAN_FRONTEND=noninteractive "$@"; } > "$root/package.log" 2>&1 || code=$?
    # Only retain dpkg's known transitions, not repository URLs or paths.
    grep -E '^(Selecting previously unselected package actaviva\.|(Unpacking|Setting up|Removing|Purging configuration files for) actaviva \([0-9.]+\))' \
        "$root/package.log" >> "$logs/install.log" || true
    log "Package command exited $code"
    return "$code"
}

check_no_profiles() {
    local names
    names=$(sudo cat "$profiles")
    [[ $names != *actaviva-upgrade* && $names != *actaviva-webkit* ]]
    sudo sh -c 'for cache in /var/cache/apparmor /etc/apparmor.d/cache; do
        for f in "$cache/actaviva-webkit" "$cache"/*/actaviva-webkit; do test ! -e "$f" || exit 1; done
    done'
}

check_candidate() {
    check_installed
    [[ -z ${profile_loaded:-} ]]
    [[ $(dpkg-query -S "$profile") == "actaviva: $profile" ]]
    cmp "$profile" scripts/debian/actaviva-webkit
    if [[ $restricted == yes ]]; then
        [[ $(readlink "$link") == "$profile" ]]
        sudo grep -q '^actaviva-webkit ' "$profiles"
        [[ $(sysctl -n kernel.apparmor_restrict_unprivileged_userns) == 1 ]]
        if bwrap --unshare-user --ro-bind / / /usr/bin/true > /dev/null 2>&1; then
            log 'Unrelated commands should still be restricted'
            return 1
        fi
    fi
}

# Only the released 0.8.4 needs a temporary permission to generate state.
# Remove it from the kernel before installing the candidate at the same path.
prepare_previous() {
    restricted=no
    check_no_profiles
    if bwrap --unshare-user --ro-bind / / /usr/bin/true > "$root/bwrap.log" 2>&1; then
        log 'WebKit sandbox prerequisite: user namespace available'
        return
    fi
    grep -Eio 'setting up (uid|gid) map|creating new namespace failed|operation not permitted|permission denied' \
        "$root/bwrap.log" | tee -a "$logs/install.log" || true
    [[ $(sysctl -n kernel.apparmor_restrict_unprivileged_userns) == 1 ]]
    grep -Eiq '(setting up (uid|gid) map|creating new namespace failed): (permission denied|operation not permitted)' "$root/bwrap.log"
    restricted=yes
    if [[ $enabled == true ]]; then
        # Use a separate home so a crash cannot supply the migration fixture.
        local code=0
        mkdir -p "$root/control"/{config,library,voices}
        cp "$ACTAVIVA_HOME/settings.json" "$root/control/library/"
        HOME="$root/control" XDG_CONFIG_HOME="$root/control/config" ACTAVIVA_HOME="$root/control/library" \
            ACTAVIVA_VOICEPRINTS="$root/control/voices" timeout 30 "$exe" > "$root/control.log" 2>&1 || code=$?
        log "Unmodified 0.8.4 exit status $code"
        [[ $code != 0 && $code != 124 ]]
        grep -Eio 'bwrap: setting up (uid|gid) map: (permission denied|operation not permitted)' "$root/control.log" | tee -a "$logs/install.log"
    fi
    log 'Ubuntu restricts user namespaces. Load a temporary AppArmor profile for /opt/actaviva/actaviva only'
    cat > "$root/actaviva-upgrade" <<'EOF'
abi <abi/4.0>,
profile actaviva-upgrade /opt/actaviva/actaviva flags=(unconfined) {
    userns,
}
EOF
    sudo apparmor_parser -a "$root/actaviva-upgrade"
    profile_loaded=yes
}

# Openbox lists managed windows, even if a toolkit didn't set _NET_WM_PID.
# Only accept an unowned window when its class and title both name ActaViva.
# Closing it must still terminate the exact process that holds the test library.
windows() {
    wmctrl -lpx | awk -v pid="$app" '
        $3 == pid || ($3 == 0 && tolower($4) ~ /actaviva/ && $6 == "ActaViva") {print $1, $3}'
}

gui_status() {
    # Never export window titles, command lines, paths or raw stderr.
    {
        echo "GUI pid=$app"
        wmctrl -lpx | awk '{print "window",$1,"pid",$3,"ActaViva class",(tolower($4) ~ /actaviva/ ? "yes" : "no")}'
        ps -C actaviva,WebKitNetworkProcess,WebKitWebProcess,xdg-desktop-portal,openbox -o pid,ppid,stat,comm,wchan || true
        if [[ -e $ACTAVIVA_HOME/.pipeline.lock ]]; then echo 'Queue lock file exists'; fi
        grep -Eio 'panic:|fatal error|segmentation fault|cannot open display|error while loading shared libraries|symbol lookup error|GLIBC_[0-9.]+|permission denied|operation not permitted|accessibility bus|dbus|failed to create|failed to launch|bwrap|setting up (uid|gid) map|creating new namespace failed|cannot mount|cannot bind mount|cannot create directory|sandbox|readPIDFromPeer|WebKitWebProcess|WebKitNetworkProcess|SIG(SEGV|ABRT|TRAP|ILL|BUS)|libgtk-4|libwebkitgtk|libSqlitecore|cannot open shared object file|failed to load|unavailable|not found|GTK-(WARNING|ERROR)|Gdk-(WARNING|ERROR)|GLib-(WARNING|ERROR)' "$root/gui.log" | sort | uniq -c || true
    } | tee -a "$logs/install.log"
}

launch() {
    log "Open and close $1"
    local window='' owner held=false code=0 start=$SECONDS lock="$ACTAVIVA_HOME/.pipeline.lock"
    /usr/bin/actaviva > "$root/gui.log" 2>&1 &
    app=$!
    while (( SECONDS - start < 60 )); do
        if ! kill -0 "$app" 2>/dev/null; then
            wait "$app" || code=$?
            log "GUI exited before opening, status $code"
            gui_status
            app=
            return 1
        fi
        if read -r window owner < <(windows) && xwininfo -id "$window" 2>/dev/null | grep 'Map State: IsViewable' >/dev/null; then
            log "Mapped window $window, window PID $owner, app PID $app after $((SECONDS - start)) seconds"
            if ! xdotool search --onlyvisible --pid "$app" | grep -Fx "$((window))" >/dev/null; then
                log 'xdotool did not match the mapped window by PID'
            fi
            break
        fi
        window=''
        sleep 0.2
    done
    [[ -n $window ]] || { gui_status; return 1; }
    # The lock file itself survives shutdown. Require this process to hold
    # an exclusive lock on its inode before close, and release it on exit.
    for _ in {1..100}; do
        if [[ -f $lock ]] && awk -v pid="$app" -v ino="$(stat -c %i "$lock")" '
            $2 == "FLOCK" && $4 == "WRITE" && $5 == pid && $6 ~ ":" ino "$" {held=1}
            END {exit !held}' /proc/locks; then held=true; break; fi
        sleep 0.1
    done
    [[ $held == true ]] || { gui_status; return 1; }
    flock -n -E 75 "$lock" true || code=$?
    [[ $code == 75 ]] || { gui_status; return 1; }
    if [[ $1 == "$new" ]]; then
        if [[ $restricted == yes ]]; then grep -q '^actaviva-webkit ' "/proc/$app/attr/current"; fi
        # A mapped but empty GTK window alone is insufficient.
        local renderer pid sandboxed=no
        for _ in {1..100}; do
            for renderer in $(pgrep -f '^/usr/lib/[^ ]*/WebKitWebProcess ' || true); do
                awk '$1 == "NSpid:" && NF > 2 {found=1} END {exit !found}' "/proc/$renderer/status" || continue
                pid=$renderer
                while (( pid > 1 )); do
                    pid=$(awk '$1 == "PPid:" {print $2}' "/proc/$pid/status") || break
                    if [[ $pid == "$app" ]]; then sandboxed=yes; break 3; fi
                done
            done
            sleep 0.1
        done
        [[ $sandboxed == yes ]] || { gui_status; return 1; }
        log 'WebKit web process running in a separate PID namespace'
        until grep -q "window: page rendered pid=$app$" "$root/gui.log"; do
            if ! kill -0 "$app" 2>/dev/null || (( SECONDS - start >= 60 )); then
                log 'No rendered page'
                gui_status
                return 1
            fi
            sleep 0.2
        done
        log 'Verified rendered page'
    fi
    timeout 10 xdotool windowactivate --sync "$window"
    xdotool windowsize "$window" 980 680
    sleep 1
    # A synthetic Alt+F4 can miss the window when focus changes during
    # startup. Ask Openbox to close this exact window via _NET_CLOSE_WINDOW.
    log "Request normal close of window $window"
    wmctrl -i -c "$window"
    timeout 30 tail --pid="$app" -f /dev/null || { gui_status; return 1; }
    wait "$app"
    app=
    flock -n "$lock" true
    [[ -s $XDG_CONFIG_HOME/$1/window-state.json ]]
    cmp "$root/expected.probe" "$ACTAVIVA_HOME/library.probe"
    log "Closed $1 and released library"
}

export GSK_RENDERER=cairo WEBKIT_DISABLE_DMABUF_RENDERER=1 GDK_DISABLE=shm MYGO_LOCALE=en
openbox >/dev/null 2>&1 &
wm=$!
timeout 15 bash -c 'until xprop -root _NET_SUPPORTED | grep -qw _NET_ACTIVE_WINDOW; do sleep 0.1; done'
head -c 128 /dev/urandom > "$root/expected.probe"
check_absent
# deb uses fixed system paths. Exercise both the default and a custom XDG
# configuration directory, including a disabled entry retained by GNOME.
for enabled in true false; do
    log "Test login enabled=$enabled"
    export HOME="$root/$enabled" XDG_CONFIG_HOME="$root/$enabled/.config"
    hidden=false
    if [[ $enabled == false ]]; then
        export XDG_CONFIG_HOME="$HOME/Custom Config"
        hidden=true
    fi
    export ACTAVIVA_HOME="$HOME/library" ACTAVIVA_VOICEPRINTS="$HOME/voices"
    auto="$XDG_CONFIG_HOME/autostart"
    mkdir -p "$ACTAVIVA_HOME" "$ACTAVIVA_VOICEPRINTS" "$auto"
    cp "$root/expected.probe" "$ACTAVIVA_HOME/library.probe"
    printf '%s' '{"guide":"done","agent_net":"off","auto_check_updates":false,"languages":true}' > "$ACTAVIVA_HOME/settings.json"
    installed=yes
    package_step 'Install 0.8.4' apt-get install -y "$previous"
    check_installed
    prepare_previous
    launch "$old"
    if [[ -n ${profile_loaded:-} ]]; then
        sudo apparmor_parser -R "$root/actaviva-upgrade"
        profile_loaded=
    fi
    check_no_profiles
    [[ ! -e $XDG_CONFIG_HOME/$new ]]
    # A second window key survives a normal rewrite when the GUI closes.
    jq -e '.main.width > 0 and .main.height > 0' "$XDG_CONFIG_HOME/$old/window-state.json" >/dev/null
    jq '.upgradeProbe = .main' "$XDG_CONFIG_HOME/$old/window-state.json" > "$root/state.json"
    cp "$root/state.json" "$XDG_CONFIG_HOME/$old/window-state.json"
    cat > "$root/login.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=ActaViva
Exec=$exe --mygo-opened-at-login
Hidden=$hidden
X-GNOME-Autostart-enabled=$enabled
EOF
    cp "$root/login.desktop" "$auto/$old.desktop"
    # dpkg, unlike apt, actually unpacks an update with the same version.
    [[ $(sha256sum < "$exe") != "$(sha256sum < "$root/expected$exe")" ]]
    package_step 'Install candidate over 0.8.4' dpkg -i "$candidate"
    check_candidate
    cmp "$root/expected$exe" "$exe"
    launch "$new"
    [[ ! -e $XDG_CONFIG_HOME/$old/window-state.json && ! -e $auto/$old.desktop ]]
    jq -e --slurpfile before "$root/state.json" '.upgradeProbe == $before[0].main and .main.width > 0' "$XDG_CONFIG_HOME/$new/window-state.json" >/dev/null
    cmp "$root/login.desktop" "$auto/$new.desktop"
    if [[ $enabled == true ]]; then
        package_step 'Reinstall candidate' dpkg -i "$candidate"
        check_candidate
        if [[ $restricted == yes ]]; then
            # Simulate a boot-time policy load. A subsequent removal must
            # clean this generated cache as well as the active profile.
            sudo mkdir -p /var/cache/apparmor
            sudo apparmor_parser -r -W -L /var/cache/apparmor "$link"
            sudo find /var/cache/apparmor -name actaviva-webkit -type f -print | grep -q .
            log 'Verified cache after system policy reload'
        fi
        package_step 'Remove candidate' dpkg --remove actaviva
        [[ ! -e $profile && ! -e $link && ! -L $link ]]
        check_no_profiles
    fi
    package_step 'Purge candidate' dpkg --purge actaviva
    installed=
    check_absent
    cmp "$root/expected.probe" "$ACTAVIVA_HOME/library.probe"
    # dpkg never owns user preferences. Remove this fixture with its test home.
    rm -f "$auto/$new.desktop"
    log 'Upgrade and removal verified'
done
