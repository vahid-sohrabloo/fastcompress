#!/usr/bin/env bash
# ci-groups.sh - the test groups of .github/workflows/ci.yml and the areas that select them.
#
#   ci-groups.sh -areas [FILE...]   print the areas (deflate zstd lz4) the changed files touch (FILE
#                                   arguments, else one path per line on stdin)
#   ci-groups.sh -matrix AREAS      print the test job's matrix (JSON) for AREAS (space separated)
#   ci-groups.sh -fuzz AREAS        print the fuzz-coverage job's matrix (JSON) for AREAS
#   ci-groups.sh -pkgs AREA...      print the packages (./dir) of the areas (deflate zstd lz4 shared)
#   ci-groups.sh -regex GROUP       print a zstd partition's -run regex (zstd3: the -skip regex)
#   ci-groups.sh -check             go test -list ./zstd: every test in exactly one partition
#
# Areas: a package belongs to deflate, zstd or lz4 when only that codec uses it; internal/cpu,
# internal/creftest, internal/guardmem, internal/hist, internal/xxhash and any package not listed
# below are shared. A changed file selects the area of the package directory it is in (testdata
# included); ref/ldref and ref/libdeflate select deflate, ref/cref and ref/zstd zstd, ref/lz4ref and
# ref/lz4 lz4, api/ deflate (apicheck); bench/cmd/X the area of the codec it imports. Root-level
# docs (*.md, LICENSE, NOTICE, .gitignore), the rest of bench/ (separate modules, not tested here)
# and fcgzhttp/ (a job of its own) select nothing. Anything else (shared packages, go.mod,
# .github/, scripts/, ref/fetch.sh, unknown paths) selects every area.
#
# Groups: deflate: lazy nopt rest equiv dec other (scripts/deflate-groups.sh), flate (the other
# DEFLATE packages and the API check), race-deflate (X64); zstd: zstd1 zstd2 zstd3 (partitions of
# ./zstd without TestAsmEquiv), zstdasm (TestAsmEquiv asm=off and asm=on), zstdasm2 (X64: its BMI2-
# and AVX2-off modes), race-zstd1 race-zstd2 (X64), pkgs (the shared packages and the other zstd
# packages); lz4: lz4, lz4noasm; any area: short (X64: 386 -short and the remaining -race -short).
set -euo pipefail
cd "$(dirname "$0")/.."

DEFLATE_PKGS="internal/deflate internal/deflatetest internal/adler32 internal/appendbuf flate gzip zlib bench/cmd/skipbench"
ZSTD_PKGS="zstd huff0 internal/bitstream internal/fse internal/huf bench/cmd/gobench"
LZ4_PKGS="lz4 bench/cmd/lz4bench"
AREAS="deflate zstd lz4"

# zstd partitions (top-level tests of ./zstd, TestAsmEquiv excluded: zstdasm runs it). zstd3 is the
# -skip of the others and of TestAsmEquiv, so the three cover the package.
zstd_regex() {
  case "$1" in
    zstd1) echo '^(TestEncodeAllZstdLevelCref|TestCrefMTStream|TestCrefStreamExtDict|TestHugePagesOutput|TestCompress2Cref|TestDictCref)$' ;;
    zstd2) echo '^(TestCompress2BlockSplitCref|TestCompress2UltraCref|TestCrefMTEncodeAll|TestStreamAsyncIdentical|TestCompress2ReuseMultiBlock)$' ;;
    zstd3) echo "^TestAsmEquiv\$|$(zstd_regex zstd1)|$(zstd_regex zstd2)" ;;
    *) echo "unknown zstd partition: $1" >&2; return 2 ;;
  esac
}

area_of_pkg() {
  local p=$1 a
  for a in $DEFLATE_PKGS; do [ "$p" = "$a" ] && { echo deflate; return; }; done
  for a in $ZSTD_PKGS; do [ "$p" = "$a" ] && { echo zstd; return; }; done
  for a in $LZ4_PKGS; do [ "$p" = "$a" ] && { echo lz4; return; }; done
  echo shared
}

# area_of_file prints the areas a changed file selects: one area, "all", or nothing.
area_of_file() {
  local f=$1 d
  case "$f" in
    *.md|LICENSE|NOTICE|.gitignore) [[ $f != */* ]] && return ;;
  esac
  case "$f" in
    fcgzhttp/*) return ;;
    bench/cmd/*) ;;
    bench/*) return ;;
    api/*|ref/ldref/*|ref/libdeflate/*) echo deflate; return ;;
    ref/cref/*|ref/zstd/*) echo zstd; return ;;
    ref/lz4ref/*|ref/lz4/*) echo lz4; return ;;
  esac
  # The package directory: the longest prefix that is a package of the module.
  d=$(dirname "$f")
  while [ "$d" != . ]; do
    if [ -n "${PKG[$d]:-}" ]; then
      case $(area_of_pkg "$d") in shared) echo all ;; *) area_of_pkg "$d" ;; esac
      return
    fi
    d=$(dirname "$d")
  done
  echo all
}

declare -A PKG=()
# Package directories: those with a tracked .go file outside testdata (the changes job has no Go
# toolchain).
load_pkgs() {
  local d
  for d in $(git ls-files '*.go' | xargs -r dirname | grep -Ev '(^|/)testdata(/|$)' | sort -u); do PKG[$d]=1; done
}

pkgs_of() { # pkgs_of AREA...: the module's packages in those areas, as ./dir
  local d a
  for d in $(go list -f '{{.Dir}}' ./...); do
    d=${d#"$PWD"/}
    for a in "$@"; do [ "$(area_of_pkg "$d")" = "$a" ] && echo "./$d"; done
  done
  return 0
}

has() { case " $1 " in *" $2 "*) return 0 ;; esac; return 1; }

matrix() { # matrix AREAS: {"include":[{"runner":..,"group":..},...]}, longest groups first
  local areas=" $1 " x=ubuntu-latest a=ubuntu-24.04-arm out=() r
  # Estimated minutes on ubuntu-latest, setup included (from the per-package times of a full run
  # and, for ./zstd, the per-test times of a local run); the order is the start order.
  local rows=(
    "deflate other both"        # 43 (measured)
    "lz4 lz4noasm both"         # 37
    "zstd race-zstd2 x"         # 37
    "deflate race-deflate x"    # 36
    "zstd zstd1 both"           # 35
    "zstd zstd2 both"           # 35
    "zstd zstd3 both"           # 35
    "lz4 lz4 both"              # 30
    "zstd zstdasm both"         # 30
    "any short x"               # 29
    "zstd zstdasm2 x"           # 27
    "deflate nopt both"         # 23 (measured)
    "deflate rest both"         # 17 (measured)
    "deflate dec both"          # 17 (measured)
    "deflate flate both"        # 16
    "zstd race-zstd1 x"         # 14
    "deflate lazy both"         # 8 (measured)
    "zstd pkgs both"            # 6
    "deflate equiv both"        # 2 (measured)
  )
  local row ar grp on
  for row in "${rows[@]}"; do
    read -r ar grp on <<<"$row"
    if [ "$ar" = any ]; then [ -n "${1// /}" ] || continue; else has "$areas" "$ar" || continue; fi
    for r in $x $a; do
      [ "$on" = x ] && [ "$r" = "$a" ] && continue
      out+=("{\"runner\":\"$r\",\"group\":\"$grp\"}")
    done
  done
  local IFS=,
  echo "{\"include\":[${out[*]}]}"
}

case "${1:-}" in
  -areas)
    shift
    load_pkgs
    files=("$@")
    [ ${#files[@]} -gt 0 ] || mapfile -t files
    sel=""
    for f in "${files[@]}"; do
      [ -n "$f" ] || continue
      for a in $(area_of_file "$f"); do
        [ "$a" = all ] && a=$AREAS
        for x in $a; do has "$sel" "$x" || sel="$sel $x"; done
      done
    done
    res=""
    for a in $AREAS; do has "$sel" "$a" && res="$res $a"; done
    echo "${res# }"
    ;;
  -matrix) matrix "${2:-}" ;;
  -fuzz)
    out=()
    for a in $AREAS; do has " ${2:-} " "$a" && out+=("\"$a\""); done
    IFS=, ; echo "{\"area\":[${out[*]}]}"
    ;;
  -pkgs) shift; pkgs_of "$@" ;;
  -regex) zstd_regex "$2" ;;
  -check)
    all=$(go test -list . ./zstd | grep -E '^(Test|Fuzz|Example)' | sort)
    bad=0
    for t in $all; do
      n=0 in=""
      for g in zstd1 zstd2; do grep -qE "$(zstd_regex $g)" <<<"$t" && { n=$((n+1)); in="$in $g"; }; done
      [ "$t" = TestAsmEquiv ] && { n=$((n+1)); in="$in zstdasm"; }
      grep -qE "$(zstd_regex zstd3)" <<<"$t" || { n=$((n+1)); in="$in zstd3"; }
      [ "$n" = 1 ] || { echo "$t: in $n partitions:$in" >&2; bad=1; }
    done
    for g in zstd1 zstd2; do
      for name in $(zstd_regex $g | grep -oE '[A-Za-z0-9_]+' | grep '^Test'); do
        grep -qx "$name" <<<"$all" || { echo "$g: no test $name" >&2; bad=1; }
      done
    done
    exit $bad
    ;;
  *) sed -n '2,/^set -euo/p' "$0" | sed '$d'; exit 2 ;;
esac
