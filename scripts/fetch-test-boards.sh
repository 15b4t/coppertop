#!/usr/bin/env bash
# Downloads a few permissively licensed open-source KiCad boards into backend/testdata/boards/ so the
# tests that need real board files can run. Each file is pinned to a commit and verified by SHA-256.
# Tests skip themselves when these files are absent, so this is optional.
set -euo pipefail

DEST="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/backend/testdata/boards"
mkdir -p "$DEST"

# name | owner/repo | commit | path in repo | license | sha256
BOARDS=(
  "small|michaelruppe/FSAE|3afdc0aa1ef63f12d4f776804c9f030e03d31d75|TSALv3/TSALv3.kicad_pcb|MIT|aeacc6eb41efb8443bf9b639bbd22c8bff13c8b143b126d24574a1abe4fa549a"
  "medium|Ottercast/OtterCastAudioV2|199395d7249aaf12432e42bff828dd665546d6a4|OtterCastAudioV2.kicad_pcb|MIT|87e560e544e85b03fed5e515beb72b43d72301628f9501c7ef80726eb36c8639"
  "mountaineer|k0swe/mountaineer|0555552a2d3ea741fc4acc02a837dffa03b8e9bb|mountaineer.kicad_pcb|CC-BY-4.0|3f814a4296377d23399886756346a430dffb42bb5001089f9e1ba6543ff6ee97"
)

for entry in "${BOARDS[@]}"; do
  IFS='|' read -r name repo commit path license sum <<<"$entry"
  out="$DEST/$name.kicad_pcb"
  if [ -f "$out" ] && echo "$sum  $out" | sha256sum -c --status; then
    echo "ok       $name (already present)"
    continue
  fi
  url="https://raw.githubusercontent.com/$repo/$commit/${path// /%20}"
  echo "fetching $name ($license) from $repo"
  curl -fsSL "$url" -o "$out.tmp"
  if ! echo "$sum  $out.tmp" | sha256sum -c --status; then
    rm -f "$out.tmp"
    echo "checksum mismatch for $name" >&2
    exit 1
  fi
  mv "$out.tmp" "$out"
done
echo "done: $DEST"
