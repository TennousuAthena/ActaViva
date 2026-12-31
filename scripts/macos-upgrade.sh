#!/usr/bin/env bash
# Only for a disposable macOS runner. Launch Services and MyGo use the
# runner account's real registration database and Application Support.
set -Eeuo pipefail
[[ $GITHUB_ACTIONS == true && $UPGRADE_RUNNER == github-hosted && $RUNNER_OS == macOS ]] || exit 2
old=dev.actaviva.app
new=moe.kiwi.actaviva
state="$HOME/Library/Application Support"
root=$(mktemp -d "$RUNNER_TEMP/actaviva-upgrade.XXXXXX")
app="$root/Applications/ActaViva.app"
logs="$PWD/upgrade-diagnostics"
mkdir -p "$logs" "$root/Applications" "$root/mount"
log() { echo "$*" | tee -a "$logs/install.log"; }
finish() {
    result=$?
    trap - ERR
    set +e
    if [[ -n ${mounted:-} ]]; then hdiutil detach -quiet "$root/mount"; fi
    rm -rf "$root"
    exit "$result"
}
trap finish EXIT
trap 'log "Failed at line $LINENO (exit $?)"' ERR
[[ ! -e $state/$old && ! -e $state/$new && ! -e $state/ActaViva ]]
export ACTAVIVA_HOME="$root/library" ACTAVIVA_VOICEPRINTS="$root/voices"
mkdir "$ACTAVIVA_HOME" "$ACTAVIVA_VOICEPRINTS"
printf '%s' '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}' > "$ACTAVIVA_HOME/settings.json"
dd if=/dev/urandom of="$root/expected" bs=128 count=1 2>/dev/null
cp "$root/expected" "$ACTAVIVA_HOME/library.probe"
xcrun swiftc scripts/macos-launch.swift -o "$root/launch"

install_and_launch() {
    local image=$1 id=$2 plist="$app/Contents/Info.plist"
    log "Install $id from disk image"
    hdiutil attach -quiet -readonly -nobrowse -noautoopen -mountpoint "$root/mount" "$image"
    mounted=yes
    # Replace the entire bundle as Finder does. Do not merge old resources
    # or force a scheme handler with lsregister or defaults.
    rm -rf "$app"
    ditto "$root/mount/ActaViva.app" "$app"
    hdiutil detach -quiet "$root/mount"
    mounted=
    [[ $(find "$root/Applications" -iname '*.app' -prune) == "$app" ]]
    [[ $(plutil -extract CFBundleIdentifier raw -o - "$plist") == "$id" ]]
    plutil -extract CFBundleURLTypes json -o - "$plist" | jq -e '
        [.[].CFBundleURLSchemes[]] | contains(["actaviva", "jide"])' >/dev/null
    local exe="$app/Contents/MacOS/$(plutil -extract CFBundleExecutable raw -o - "$plist")"
    if [[ $id == "$old" ]]; then
        [[ $(plutil -extract CFBundleShortVersionString raw -o - "$plist") == 0.8.4 ]]
        previous=$(shasum -a 256 < "$exe")
    else
        [[ $(shasum -a 256 < "$exe") != "$previous" ]]
    fi
    rm -f "$ACTAVIVA_HOME/.pipeline.lock"
    log "Launch and quit $id"
    "$root/launch" "$app" "$id" | tee -a "$logs/install.log"
    cmp "$root/expected" "$ACTAVIVA_HOME/library.probe"
    jq -e '.main.width > 0 and .main.height > 0' "$state/$id/window-state.json" >/dev/null
}

images=()
while IFS= read -r image; do images+=("$image"); done < <(find candidate -type f -name 'ActaViva-*-macos-arm64.dmg')
[[ ${#images[@]} == 1 ]]
install_and_launch previous/actaviva-0.8.4-arm64.dmg "$old"
[[ ! -e $state/$new ]]
jq '.upgradeProbe = .main' "$state/$old/window-state.json" > "$root/state.json"
cp "$root/state.json" "$state/$old/window-state.json"
install_and_launch "${images[0]}" "$new"
[[ ! -e $state/$old/window-state.json ]]
jq -e --slurpfile before "$root/state.json" '.upgradeProbe == $before[0].main' "$state/$new/window-state.json" >/dev/null
log 'Verified application replacement, window state migration and library contents'
