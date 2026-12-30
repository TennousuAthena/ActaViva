#!/usr/bin/env bash
# Build disposable libraries with the original 0.8.4 and 0.9.0 writers,
# then run the ordinary simulator audio tests against them and the archive.
set -euo pipefail
cd "$(dirname "$0")/../../.."
device=${1:?Name a disposable simulator}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
for rev in e231d2e 0cc040d; do
  root="$work/$rev"
  mkdir "$root"
  git archive "$rev" go.mod go.sum internal/core internal/i18n internal/sqlite | tar -C "$root" -xf -
  cat >"$root/main.go" <<'GO'
package main

import (
    "os"
    "actaviva/internal/core"
)

func main() {
    if err := core.Open(); err != nil { panic(err) }
    defer core.Close()
    _, err := core.ImportLines(core.F{"id": "prior", "title": "Legacy " + os.Args[1], "status": "ready", "duration": 2, "kind": "meeting"},
        []core.Line{{Start: 0, End: 2, Speaker: 0, Text: "Blue paper boat"}})
    if err != nil { panic(err) }
}
GO
  (cd "$root"; ACTAVIVA_HOME="$work/compat-$rev" ACTAVIVA_VOICEPRINTS="$work/compat-$rev/voiceprints" GOPROXY=off \
    go run -tags 'harmony sqlite_fts5 sqlite_omit_load_extension' . "$rev")
  test -s "$work/compat-$rev/actaviva.db"
done
ACTAVIVA_COMPAT_FIXTURES="$work" bash ios/Tests/Audio/run.sh "$device"
