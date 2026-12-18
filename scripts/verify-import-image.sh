#!/usr/bin/env bash
# Exercises the offline import image's render entrypoint with networking disabled.
# Usage: scripts/verify-import-image.sh <image-ref>
set -euo pipefail

image="${1:?usage: $0 <image-ref>}"
engine="${CONTAINER_ENGINE:-docker}"
# Extra run arguments, e.g. CONTAINER_RUN_ARGS="--user $(id -u):$(id -g)" for rootful docker,
# whose outputs would otherwise be owned by root and unreadable to the caller.
read -ra run_as <<<"${CONTAINER_RUN_ARGS:-}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

fail() { echo "verify-import-image: $*" >&2; exit 1; }

# render <case> <crontab>: renders into $work/<case>, stderr into $work/<case>.err
render() {
  mkdir -p "$work/$1"
  printf '%s\n' "$2" | "$engine" run --rm -i --network none "${run_as[@]}" -v "$work/$1:/output" "$image" 2>"$work/$1.err" \
    || { cat "$work/$1.err" >&2; fail "$1: render failed"; }
}

render zone $'CRON_TZ=America/New_York\n0 9 * * * /bin/true'
grep -q 'invalid time zone' "$work/zone.err" && fail "zone: valid zone reported as invalid"
grep -q 'tz: America/New_York' "$work/zone/timertab.yaml" || fail "zone: tz missing from timertab.yaml"
grep -rq 'OnCalendar=.* America/New_York' "$work/zone"/*.timer || fail "zone: OnCalendar lacks the zone"

render unknown $'CRON_TZ=Not/AZone\n0 9 * * * /bin/true'
grep -q 'invalid time zone' "$work/unknown.err" || fail "unknown: no invalid-zone warning"

render local '0 9 * * * /bin/true'
grep -q 'tz:' "$work/local/timertab.yaml" && fail "local: unexpected tz in timertab.yaml"
grep -rqx 'OnCalendar=\*-\*-\* 09:00:00' "$work/local"/*.timer || fail "local: unexpected OnCalendar"

echo "verify-import-image: ok"
