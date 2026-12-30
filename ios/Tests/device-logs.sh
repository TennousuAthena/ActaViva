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
  - Checks that output-dir (resolving symlinks) is outside the repository
    before creating any directory.
  - Redacts device name, UDID (40-hex and 8-16 hex), ECID, serial number,
    crashReporterKey, IPv4/IPv6/MAC addresses, and API key patterns while
    preserving Mach-O image UUIDs, memory addresses, and version numbers.
  - Copies only ActaViva, Recording, and JetsamEvent crash reports from
    systemCrashLogs. JetsamEvent reports are pared down to report header,
    memory summary, and ActaViva/Recording process entries only; unparseable
    Jetsam reports are skipped and never saved raw.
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
out_real=$(python3 - "$repo_root" "$out" <<'PY'
import os, sys
repo = os.path.realpath(sys.argv[1])
target = os.path.realpath(os.path.abspath(sys.argv[2]))
if target == repo or target.startswith(repo + os.sep):
    sys.stderr.write(f"Refusing to write device logs inside the repository: {target}\n")
    sys.exit(1)
print(target)
PY
)
mkdir -p "$out_real"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# 1. Redacted device summary (hardware model, OS version/build, developer mode only).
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
      python3 - "$tmpfile" "$out_real/crashes/$base" "$base" <<'PY'
import ipaddress, json, re, sys

src, dst, base = sys.argv[1], sys.argv[2], sys.argv[3]
raw_text = open(src, errors="replace").read()

JSON_REDACT_RE = re.compile(
    r'("(?:udid|ecid|serialNumber|deviceName|crashReporterKey|wifiAddress|macAddress|ipAddress|hostName|localHostName)"\s*:\s*)(?:"[^"]*"|-?\d+)',
    re.I,
)
LINE_REDACT_RE = re.compile(
    r'(?im)^(\s*(?:UDID|Unique Device ID|ECID|Serial Number|Device Name|CrashReporter Key)\s*[:=]\s*).*$'
)
UDID_40_RE = re.compile(r'(?<![0-9A-Fa-fXx])[0-9A-Fa-f]{40}(?![0-9A-Fa-f])')
UDID_MODERN_RE = re.compile(r'(?<![0-9A-Fa-f-])[0-9A-Fa-f]{8}-[0-9A-Fa-f]{16}(?![0-9A-Fa-f-])')
MAC_RE = re.compile(r'(?<![0-9A-Fa-f:-])(?:[0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}(?![0-9A-Fa-f:-])')
IPV6_CAND_RE = re.compile(r'(?<![0-9A-Fa-f:])([0-9A-Fa-f:]{2,39}(?:%[A-Za-z0-9_.-]+)?)(?![0-9A-Fa-f:])')
IPV4_CAND_RE = re.compile(r'(?<![0-9A-Za-z._-])(\d{1,3}(?:\.\d{1,3}){3})(?![0-9A-Za-z._-])')
VERSION_PREFIX_RE = re.compile(
    r'(?:"(?:version|bundleVersion|CFBundleVersion|CFBundleShortVersionString|osVersion|os_version|buildVersion|shortVersion)"\s*:\s*"?|(?:\bversion\b|\bbuild\b)\s*[:=]?\s*|(?<![A-Za-z])[vV])$',
    re.I,
)
SECRET_RE = re.compile(r'(?:sk-[A-Za-z0-9_-]{16,}|AIza[0-9A-Za-z_-]{25,}|ghp_[0-9A-Za-z]{20,}|Bearer [A-Za-z0-9._-]{16,})')


def scrub_text(text: str) -> str:
    text = JSON_REDACT_RE.sub(r'\1"[redacted]"', text)
    text = LINE_REDACT_RE.sub(r'\1[redacted]', text)
    text = UDID_40_RE.sub('[redacted-udid]', text)
    text = UDID_MODERN_RE.sub('[redacted-udid]', text)
    text = MAC_RE.sub('[redacted-mac]', text)

    def repl_ipv6(m: re.Match) -> str:
        cand = m.group(1)
        if '::' not in cand and cand.count(':') < 4:
            return cand
        addr = cand.split('%', 1)[0]
        try:
            ipaddress.IPv6Address(addr)
            return '[redacted-ip]'
        except ValueError:
            return cand

    text = IPV6_CAND_RE.sub(repl_ipv6, text)

    def repl_ipv4(m: re.Match) -> str:
        cand = m.group(1)
        try:
            ipaddress.IPv4Address(cand)
        except ValueError:
            return cand
        line_start = text.rfind('\n', 0, m.start()) + 1
        prefix = text[line_start:m.start()]
        if VERSION_PREFIX_RE.search(prefix):
            return cand
        return '[redacted-ip]'

    text = IPV4_CAND_RE.sub(repl_ipv4, text)
    text = SECRET_RE.sub('[redacted-key]', text)
    return text


def is_actaviva_name(val: str) -> bool:
    low = (val or "").strip().lower()
    return (
        low == "actaviva"
        or low.startswith("actaviva")
        or low in ("recording", "recordingextension", "samplerecording")
        or low == "moe.kiwi.actaviva"
        or low.startswith("moe.kiwi.actaviva.")
    )


def is_actaviva_proc(proc: object) -> bool:
    if not isinstance(proc, dict):
        return False
    name = str(proc.get("name") or "").strip().lower()
    bid = str(proc.get("bundleID") or proc.get("bundleIdentifier") or "").strip().lower()
    path = str(proc.get("path") or "").strip().lower()
    if bid == "moe.kiwi.actaviva" or bid.startswith("moe.kiwi.actaviva."):
        return True
    if "actaviva.app" in path or "recording.appex" in path:
        return True
    if name == "actaviva" or name.startswith("actaviva"):
        return True
    if name in ("recording", "recordingextension", "samplerecording") and (not bid or bid.startswith("moe.kiwi.actaviva")):
        return True
    return False


def parse_ips(text: str):
    dec = json.JSONDecoder()
    s = text.lstrip()
    if not s:
        return None, None
    first, idx = dec.raw_decode(s)
    rest = s[idx:].lstrip()
    if rest:
        second, end = dec.raw_decode(rest)
        if rest[end:].strip():
            raise ValueError("trailing non-JSON data")
        return first, second
    return None, first


if base.startswith("JetsamEvent"):
    try:
        header, payload = parse_ips(raw_text)
        if header is not None and not isinstance(header, dict):
            raise ValueError("header is not a JSON object")
        if not isinstance(payload, dict) or not isinstance(payload.get("processes"), list):
            raise ValueError("missing processes list")
    except Exception as exc:
        sys.stderr.write(f"Skipping unparseable Jetsam report {base} (raw file not saved): {exc}\n")
        sys.exit(0)

    kept_procs = [p for p in payload["processes"] if is_actaviva_proc(p)]
    if not kept_procs:
        sys.exit(0)

    safe_header = None
    if header is not None:
        safe_header = {}
        for k in ("bug_type", "os_version", "timestamp", "slice_uuid", "build_version", "incident_id", "roots_installed", "app_version"):
            if k in header:
                safe_header[k] = header[k]
        for k in ("app_name", "name"):
            if k in header and is_actaviva_name(str(header[k])):
                safe_header[k] = header[k]

    safe_payload = {}
    for k in ("build", "product", "date", "kernel", "pageSize", "memoryStatus", "vmSummary", "reason", "notes", "incident", "osVersion"):
        if k in payload:
            safe_payload[k] = payload[k]
    if "largestProcess" in payload:
        lp = str(payload["largestProcess"])
        safe_payload["largestProcess"] = lp if is_actaviva_name(lp) else "[other-process]"
    safe_payload["processes"] = kept_procs
    safe_payload["filteredProcessCount"] = len(kept_procs)
    safe_payload["totalProcessCount"] = len(payload["processes"])

    if safe_header is not None:
        out_text = json.dumps(safe_header, ensure_ascii=False) + "\n" + json.dumps(safe_payload, ensure_ascii=False, indent=2) + "\n"
    else:
        out_text = json.dumps(safe_payload, ensure_ascii=False, indent=2) + "\n"
    open(dst, "w").write(scrub_text(out_text))
else:
    open(dst, "w").write(scrub_text(raw_text))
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
