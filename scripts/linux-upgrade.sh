#!/usr/bin/env bash
# Installs real packages. Only the disposable GitHub-hosted job may run it.
set -Eeuo pipefail
[[ $GITHUB_ACTIONS == true && $UPGRADE_RUNNER == github-hosted && $RUNNER_OS == Linux ]] || exit 2

old=dev.actaviva.app
new=moe.kiwi.actaviva
exe=/opt/actaviva/actaviva
desktop=/usr/share/applications/actaviva.desktop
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
    rm -rf "$root"
    exit "$result"
}
trap finish EXIT
trap 'log "Failed at line $LINENO (exit $?)"' ERR

previous="$PWD/previous/actaviva_0.8.4_amd64.deb"
mapfile -t candidates < <(find "$PWD/candidate" -type f -name 'actaviva_*_amd64.deb')
[[ ${#candidates[@]} == 1 ]]
candidate=${candidates[0]}
for package in "$previous" "$candidate"; do
    [[ $(dpkg-deb -f "$package" Package) == actaviva && $(dpkg-deb -f "$package" Architecture) == amd64 ]]
done
[[ $(dpkg-deb -f "$previous" Version) == 0.8.4 ]]
dpkg-deb -x "$candidate" "$root/expected"

check_absent() {
    [[ -z $(dpkg-query -W -f='${Package}' actaviva 2>/dev/null || true) ]]
    for file in "${files[@]}"; do [[ ! -e $file && ! -L $file ]]; done
}
check_installed() {
    [[ $(dpkg-query -W -f='${Package} ${Status}\n' '*actaviva*') == 'actaviva install ok installed' ]]
    [[ $(readlink -f /usr/bin/actaviva) == "$exe" && -x $exe ]]
    [[ $(find /opt/actaviva -iname actaviva -type f) == "$exe" ]]
    [[ $(find /usr/share/applications -iname '*actaviva*.desktop') == "$desktop" ]]
    grep -Fxq 'Exec=actaviva %U' "$desktop"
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
launch() {
    log "Open and close $1"
    local window
    # A previous clean shutdown leaves an unlocked file behind.
    rm -f "$ACTAVIVA_HOME/.pipeline.lock"
    /usr/bin/actaviva > "$root/gui.log" 2>&1 &
    app=$!
    window=$(timeout 45 xdotool search --sync --onlyvisible --pid "$app" | sed -n '1p')
    timeout 30 bash -c 'until test -e "$ACTAVIVA_HOME/.pipeline.lock"; do sleep 0.2; done'
    timeout 10 xdotool windowactivate --sync "$window"
    xdotool windowsize "$window" 980 680
    sleep 1
    xdotool key alt+F4
    timeout 30 tail --pid="$app" -f /dev/null
    wait "$app"
    app=
    [[ -s $XDG_CONFIG_HOME/$1/window-state.json ]]
    cmp "$root/expected.probe" "$ACTAVIVA_HOME/library.probe"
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
    launch "$old"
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
    check_installed
    cmp "$root/expected$exe" "$exe"
    launch "$new"
    [[ ! -e $XDG_CONFIG_HOME/$old/window-state.json && ! -e $auto/$old.desktop ]]
    jq -e --slurpfile before "$root/state.json" '.upgradeProbe == $before[0].main and .main.width > 0' "$XDG_CONFIG_HOME/$new/window-state.json" >/dev/null
    cmp "$root/login.desktop" "$auto/$new.desktop"
    package_step 'Purge candidate' dpkg --purge actaviva
    installed=
    check_absent
    cmp "$root/expected.probe" "$ACTAVIVA_HOME/library.probe"
    # dpkg never owns user preferences. Remove this fixture with its test home.
    rm -f "$auto/$new.desktop"
    log 'Upgrade and removal verified'
done
