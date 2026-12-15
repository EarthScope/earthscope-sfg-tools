#!/usr/bin/env bash
# Ingest every campaign of a network directory into an SFG Iceberg catalog.
#
# The directory is laid out <network>/<station>/<campaign>/, e.g.
# cascadia-gorda/GCC1/2025_A_1126/. For each campaign this runs:
#
#   1. sfg ingest of raw/ and qc/ (raw instrument files and QC PIN files)
#      into the Level 0 database, with the scope <network>/<station>/<campaign>;
#   2. sfg ingest of the PRIDE kin files (kin_*, with the res_* file beside
#      each) in intermediate/ into gnss_antenna_positions_ppp of the Level 1
#      database.
#
# Ingest replaces each file's own rows, so the script can be run again.
# A campaign that fails is reported and the rest still run.
#
# Usage:
#   scripts/ingest_network.sh [NETWORK_DIR]
#
# Environment:
#   WAREHOUSE         S3 root of the Glue catalog   (s3://test-sfg-api/sfg-dev/)
#   REGION            its AWS region                (us-east-2)
#   L0_DATABASE       Level 0 database              (dev_gnssa_l0)
#   L1_DATABASE       Level 1 database              (dev_gnssa_l1)
#   PRIDE_LOG_SOURCE  the stream the PRIDE solutions were computed from, e.g.
#                     NOV770.RANGECMP5B; recorded in each row's stream. Unset
#                     records none.
#   ONLY              limit to one station or campaign: GCC1 or GCC1/2025_A_1126
#   WORKERS           files parsed at once          (0: one per CPU)
#   OUT               where the configuration, Results and logs go
#                     (./ingest-<network>-<timestamp>)
#   SFG               the sfg binary                (sfg on PATH, else the repo's build)
#   DRY_RUN=1         print each command, resolved by sfg plan, and run nothing
#
# AWS credentials come from the default chain (AWS_PROFILE, SSO, ...).

set -uo pipefail

ROOT=${1:-/Volumes/DunbarSSD/Project/SeafloorGeodesy/SFGMain/cascadia-gorda}
WAREHOUSE=${WAREHOUSE:-s3://test-sfg-api/sfg-dev/}
REGION=${REGION:-us-east-2}
L0_DATABASE=${L0_DATABASE:-dev_gnssa_l0}
L1_DATABASE=${L1_DATABASE:-dev_gnssa_l1}
PRIDE_LOG_SOURCE=${PRIDE_LOG_SOURCE:-}
ONLY=${ONLY:-}
WORKERS=${WORKERS:-0}
DRY_RUN=${DRY_RUN:-}
CATALOG=ingest

ROOT=${ROOT%/}
[ -d "$ROOT" ] || { echo "error: $ROOT is not a directory" >&2; exit 2; }
NETWORK=$(basename "$ROOT")
OUT=${OUT:-ingest-$NETWORK-$(date +%Y%m%dT%H%M%S)}

if [ -z "${SFG:-}" ]; then
  repo=$(cd "$(dirname "$0")/.." && pwd)
  build="$repo/src/go/build/sfg_$(uname -s | tr '[:upper:]' '[:lower:]')_$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"
  if command -v sfg >/dev/null 2>&1; then SFG=sfg; else SFG=$build; fi
fi
command -v "$SFG" >/dev/null 2>&1 || { echo "error: no sfg binary ($SFG): build it with 'make' in src/go, or set SFG" >&2; exit 2; }

mkdir -p "$OUT" || exit 2
OUT=$(cd "$OUT" && pwd)

# The catalog: the Glue databases under WAREHOUSE, each named explicitly, so
# nothing is written to a database of another name.
CONFIG=$OUT/sfg.yaml
cat > "$CONFIG" <<EOF
default: $CATALOG
catalogs:
  $CATALOG:
    type: glue
    region: $REGION
    warehouse: $WAREHOUSE
    databases:
      $L0_DATABASE: {schema: gnssa_l0}
      $L1_DATABASE: {schema: gnssa_l1}
EOF

echo "network   $NETWORK ($ROOT)"
echo "catalog   $WAREHOUSE ($REGION): $L0_DATABASE, $L1_DATABASE"
echo "output    $OUT"
[ -n "$DRY_RUN" ] && echo "dry run: nothing is written"
echo

ok=0 partial=0 failed=0 skipped=0
summary=$OUT/summary.txt
: > "$summary"

# ingest LABEL NAME ARGS...: one sfg ingest, its Result in NAME.json and its
# log in NAME.log.
ingest() {
  local label=$1 name=$2
  shift 2
  if [ -n "$DRY_RUN" ]; then
    "$SFG" plan --command ingest --config "$CONFIG" --strict "$@" || { failed=$((failed + 1)); echo "usage    $label" | tee -a "$summary"; }
    return
  fi
  local start=$SECONDS code=0
  "$SFG" ingest --config "$CONFIG" --strict --result "$OUT/$name.json" "$@" > "$OUT/$name.log" 2>&1 || code=$?
  local took=$((SECONDS - start)) status
  case $code in
    0) status=ok; ok=$((ok + 1)) ;;
    3) status=partial; partial=$((partial + 1)) ;;
    *) status="failed($code)"; failed=$((failed + 1)) ;;
  esac
  printf '%-10s %-44s %5ss  %s\n' "$status" "$label" "$took" "$name.log" | tee -a "$summary"
  [ "$code" -eq 0 ] || grep -E 'level=ERROR| ERROR ' "$OUT/$name.log" | head -5 | sed 's/^/           /'
}

for station_dir in "$ROOT"/*/; do
  station=$(basename "$station_dir")
  for campaign_dir in "$station_dir"[0-9][0-9][0-9][0-9]_*/; do
    [ -d "$campaign_dir" ] || continue
    campaign_dir=${campaign_dir%/}
    campaign=$(basename "$campaign_dir")
    case "$station/$campaign" in "$ONLY"*) ;; *) continue ;; esac
    scope=$NETWORK/$station/$campaign
    name=${station}_$campaign

    # Level 0: the raw files, and the QC PIN files under qc/.
    paths=()
    for sub in raw qc; do
      if [ -d "$campaign_dir/$sub" ] && [ -n "$(find "$campaign_dir/$sub" -type f -not -name '.*' -print -quit)" ]; then
        paths+=("$campaign_dir/$sub")
      fi
    done
    if [ ${#paths[@]} -eq 0 ]; then
      skipped=$((skipped + 1))
      printf '%-10s %-44s %s\n' skipped "$scope level 0" "no files in raw/ or qc/" | tee -a "$summary"
    else
      ingest "$scope level 0" "${name}_l0" --catalog "$CATALOG" --database "$L0_DATABASE" \
        --scope "$scope" --workers "$WORKERS" "${paths[@]}"
    fi

    # Level 1: the PRIDE kin files in intermediate/ (not test_kin_*, nor the
    # kin_position.tdb arrays of the station's TileDB directory).
    kin=()
    while IFS= read -r f; do kin+=("$f"); done < <(find "$campaign_dir" -type f -name 'kin_*' -not -path '*/TileDB/*' | sort)
    if [ ${#kin[@]} -gt 0 ]; then
      pride=(--catalog "$CATALOG" --database "$L1_DATABASE" --table gnss_antenna_positions_ppp --scope "$scope")
      [ -n "$PRIDE_LOG_SOURCE" ] && pride+=(--log-source "$PRIDE_LOG_SOURCE")
      ingest "$scope pride (${#kin[@]} kin)" "${name}_pride" "${pride[@]}" --workers "$WORKERS" "${kin[@]}"
    fi
  done
done

echo
if [ -n "$DRY_RUN" ]; then
  echo "dry run done: $failed command(s) refused"
else
  echo "done: $ok ok, $partial partial, $failed failed, $skipped skipped (summary: $summary)"
fi
[ "$failed" -eq 0 ]
