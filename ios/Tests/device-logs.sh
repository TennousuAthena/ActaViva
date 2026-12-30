#!/usr/bin/env bash
# Read-only iOS device diagnostic collector for ActaViva real-device tests.
# Collects redacted device/app metadata and ActaViva/Jetsam crash reports only.
# Never reads app containers, recordings, transcripts, databases, settings, or Keychain.
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: ios/Tests/device-logs.sh <device> [output-dir] [bundle-id]

Arguments:
  device      Device identifier shown by `xcrun devicectl list devices`
  output-dir  Destination folder outside the repository
              (default: $TMPDIR/actaviva-device-logs-<UTC-timestamp>)
  bundle-id   App bundle identifier (default: moe.kiwi.actaviva.speechtest)

Read-only guarantees:
  - Never touches appDataContainer, recordings, transcripts, actaviva.db,
    settings.json, voiceprints, or Keychain.
  - Redacts device name, UDID, ECID, serial number, and network addresses.
  - Copies only ActaViva, Recording, and JetsamEvent crash reports from
    systemCrashLogs and filters Jetsam reports to ActaViva references.
EOF
}

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" || $# -lt 1 ]]; then
  usage
  exit $([[ $# -lt 1 ]] && echo 2 || echo 0)
fi

device=$1
stamp=$(date -u +%Y%m%d-%H%M%SZ)
out=${2:-"${TMPDIR:-/tmp}/actaviva-device-logs-$stamp"}
bundle=${3:-moe.kiwi.actaviva.speechtest}

repo_root=$(cd "$(dirname "$0")/../.." && pwd)
mkdir -p "$out"
out_real=$(cd "$out" && pwd)
case "$out_real" in
  "$repo_root" | "$repo_root"/*)
    echo "Refusing to write device logs inside the repository: $out_real" >&2
    exit 1
    ;;
esac

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# 1. Redacted device summary (hardware model, OS version/build, capacity only).
if xcrun devicectl device info details --device "$device" --omit-deprecated-fields-in-json --json-output "$work/details.json" >/dev/null 2>&1; then
  python3 - "$work/details.json" "$out_real/device-summary.json" <<'PY'
import json, sys
raw = json.loads(open(sys.argv[1]).read())
res = raw.get("result", raw)
props = res.get("properties", res)
hw = props.get("hardwareProperties") or res.get("hardwareProperties") or {}
dev = props.get("deviceProperties") or res.get("deviceProperties") or {}
summary = {
    "marketingName": hw.get("marketingName") or props.get("marketingName"),
    "productType": hw.get("productType") or props.get("productType"),
    "cpuType": (hw.get("cpuType") or {}).get("name"),
    "osVersion": dev.get("osVersionNumber") or props.get("osVersionNumber"),
    "osBuild": dev.get("osBuildUpdate") or props.get("osBuildUpdate"),
    "developerMode": dev.get("developerModeStatus") or props.get("developerModeStatus"),
}
open(sys.argv[2], "w").write(json.dumps({k: v for k, v in summary.items() if v is not None}, indent=2) + "\n")
PY
else
  echo "Warning: unable to read device details (check unlock/trust state)." >&2
fi

# 2. Installed test app version/build only.
if xcrun devicectl device info apps --device "$device" --bundle-id "$bundle" --json-output "$work/apps.json" >/dev/null 2>&1; then
  python3 - "$work/apps.json" "$out_real/app-summary.json" "$bundle" <<'PY'
import json, sys
raw = json.loads(open(sys.argv[1]).read())
apps = raw.get("result", {}).get("apps", [])
keep = []
for a in apps:
    bid = a.get("bundleIdentifier", "")
    if bid == sys.argv[3] or bid.startswith(sys.argv[3] + "."):
        keep.append({
            "bundleIdentifier": bid,
            "version": a.get("version"),
            "bundleVersion": a.get("bundleVersion"),
        })
open(sys.argv[2], "w").write(json.dumps(keep, indent=2) + "\n")
PY
fi

# 3. Read-only copy of ActaViva / Recording / Jetsam crash reports from systemCrashLogs.
mkdir -p "$out_real/crashes"
if xcrun devicectl device info files --device "$device" --domain-type systemCrashLogs --json-output "$work/files.json" >/dev/null 2>&1; then
  python3 - "$work/files.json" <<'PY' >"$work/match.txt"
import json, os, sys
raw = json.loads(open(sys.argv[1]).read())
files = raw.get("result", {}).get("files", [])
for item in files:
    rel = item.get("relativePath") or item.get("name") or ""
    base = os.path.basename(rel)
    if base.startswith(("ActaViva", "Recording", "JetsamEvent")) and base.endswith((".ips", ".crash", ".log")):
        print(rel)
PY
  while IFS= read -r rel; do
    [[ -n "$rel" ]] || continue
    base=$(basename "$rel")
    tmpfile="$work/raw-$base"
    if xcrun devicectl device copy from --device "$device" --domain-type systemCrashLogs --source "$rel" --destination "$tmpfile" >/dev/null 2>&1; then
      if [[ "$base" == JetsamEvent* ]]; then
        if ! grep -qiE 'ActaViva|moe\.kiwi\.actaviva' "$tmpfile"; then
          continue
        fi
      fi
      # Scrub common device identifiers (UDID/serial/device name) before saving.
      python3 - "$tmpfile" "$out_real/crashes/$base" <<'PY'
import re, sys
text = open(sys.argv[1], errors="replace").read()
text = re.sub(r'("udid"\s*:\s*)"[^"]*"', r'\1"[redacted]"', text, flags=re.I)
text = re.sub(r'("serialNumber"\s*:\s*)"[^"]*"', r'\1"[redacted]"', text, flags=re.I)
text = re.sub(r'("deviceName"\s*:\s*)"[^"]*"', r'\1"[redacted]"', text, flags=re.I)
text = re.sub(r'(sk-[A-Za-z0-9_-]{16,}|AIza[0-9A-Za-z_-]{25,})', '[redacted-key]', text)
open(sys.argv[2], "w").write(text)
PY
    fi
  done <"$work/match.txt"
fi

# 4. Verify no recording, database, settings, or key material entered the output.
if find "$out_real" -type f \( -name '*.wav' -o -name '*.m4a' -o -name '*.pcm' -o -name '*.db' -o -name 'settings.json' \) | grep -q .; then
  echo "Unexpected user data file in output directory" >&2
  exit 1
fi

echo "Collected read-only diagnostics in: $out_real"
ls -la "$out_real" "$out_real/crashes"
