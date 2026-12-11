#!/usr/bin/env bash
# usage: docs/verification/check.sh <folder> [cfg=<name>] [without=<fix>] [invariant=<rule>] [property=<rule>|none] [set=<NAME>=<value>]
# Runs TLC on the folder's spec with fixed.cfg (or cfg=current). "without" drops one name from the Fixes set, which
# shows the bug path that fix closes; "invariant" and "property" check one rule alone; "set" changes one constant.
set -euo pipefail
JAR=${TLA_JAR:-$HOME/tools/tla/tla2tools.jar}
here=$(cd "$(dirname "$0")" && pwd)
dir=$here/$1; shift
cfgname=fixed
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
cp "$dir"/*.tla "$tmp"/
spec=$(basename "$(ls "$dir"/*.tla | head -1)" .tla)
for arg in "$@"; do case $arg in cfg=*) cfgname=${arg#cfg=} ;; esac; done
cfg=$tmp/$spec.cfg; cp "$dir/$cfgname.cfg" "$cfg"
for arg in "$@"; do
  case $arg in
    without=*) sed -i -E "s/\"${arg#without=}\",? ?//; s/, \}/}/" "$cfg" ;;
    invariant=*) sed -i -E '/^INVARIANT /d' "$cfg"; echo "INVARIANT ${arg#invariant=}" >> "$cfg" ;;
    property=none) sed -i -E '/^PROPERTY /d' "$cfg" ;;
    property=*) sed -i -E '/^PROPERTY /d' "$cfg"; echo "PROPERTY ${arg#property=}" >> "$cfg" ;;
    set=*) kv=${arg#set=}; sed -i -E "s/^( *)${kv%%=*} = .*/\1${kv%%=*} = ${kv#*=}/" "$cfg" ;;
  esac
done
cd "$tmp" && exec java -XX:+UseParallelGC -cp "$JAR" tlc2.TLC -difftrace -workers "${TLC_WORKERS:-4}" -metadir "$tmp/states" -config "$spec.cfg" "$spec.tla"
