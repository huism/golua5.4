#!/usr/bin/env bash
# setup-reference.sh — build the official Lua 5.4.9 reference implementation
# OUTSIDE this repository, for development-time differential/conformance
# testing only (project rule: official Lua never enters production code
# paths). Verification record: docs/compatibility/upstream.md.
#
# Usage:
#   ./scripts/setup-reference.sh [--ci] [--ref-dir DIR]
#
# Env overrides:
#   GOLUA54_REF_DIR   base directory for the reference checkout
#                     (default: $HOME/code/lua-ref)
set -euo pipefail

SRC_URL="https://www.lua.org/ftp/lua-5.4.9.tar.gz"
TESTS_URL="https://www.lua.org/tests/lua-5.4.9-tests.tar.gz"
SRC_SHA256="2335b6c582a52654f94612bf10d2f4672805d05329aa6568b1d8cd9e5c6fb8e6"
TESTS_SHA256="7d971845f545ffc09fbb3128a86b2c6524161c70d0fdf0154a16e8c00c343fca"

CI=0
REF_DIR="${GOLUA54_REF_DIR:-$HOME/code/lua-ref}"
while [ $# -gt 0 ]; do
  case "$1" in
    --ci) CI=1; shift ;;
    --ref-dir) REF_DIR="$2"; shift 2 ;;
    *) echo "unknown arg: $1" >&2; exit 2 ;;
  esac
done

command -v curl >/dev/null || { echo "curl required" >&2; exit 1; }
# Portable SHA-256: GNU coreutils sha256sum, else the POSIX-shipped
# shasum -a 256 (macOS; same "hash  path" output format).
if command -v sha256sum >/dev/null 2>&1; then
  SHA_BIN=(sha256sum)
elif command -v shasum >/dev/null 2>&1; then
  SHA_BIN=(shasum -a 256)
else
  echo "sha256sum (or shasum) required" >&2; exit 1
fi

mkdir -p "$REF_DIR/lua-5.4.9-src" "$REF_DIR/lua-5.4.9-tests"

verify() { # file expected-sha
  local actual
  actual=$("${SHA_BIN[@]}" "$1" | awk '{print $1}')
  if [ "$actual" != "$2" ]; then
    echo "SHA256 MISMATCH for $1" >&2
    echo "  expected: $2" >&2
    echo "  actual:   $actual" >&2
    exit 1
  fi
  echo "SHA256 OK: $1"
}

if [ ! -f "$REF_DIR/lua-5.4.9-src/lua-5.4.9.tar.gz" ]; then
  echo "downloading $SRC_URL"
  curl -fsSL --max-time 300 -o "$REF_DIR/lua-5.4.9-src/lua-5.4.9.tar.gz" "$SRC_URL"
fi
verify "$REF_DIR/lua-5.4.9-src/lua-5.4.9.tar.gz" "$SRC_SHA256"

# Extract the source tree (tarball root: lua-5.4.9/). Directory guard keeps
# re-runs no-ops (idempotent discipline). CI failure 2026-12-20: without
# this step a fresh machine reaches "make -C .../lua-5.4.9" on a directory
# that never existed — the local runs masked the gap because an already
# extracted source skips the build guard.
if [ ! -d "$REF_DIR/lua-5.4.9-src/lua-5.4.9" ]; then
  echo "extracting lua-5.4.9 source tarball"
  tar -xzf "$REF_DIR/lua-5.4.9-src/lua-5.4.9.tar.gz" -C "$REF_DIR/lua-5.4.9-src"
fi

if [ ! -f "$REF_DIR/lua-5.4.9-tests/lua-5.4.9-tests.tar.gz" ]; then
  echo "downloading $TESTS_URL"
  curl -fsSL --max-time 300 -o "$REF_DIR/lua-5.4.9-tests/lua-5.4.9-tests.tar.gz" "$TESTS_URL"
fi
verify "$REF_DIR/lua-5.4.9-tests/lua-5.4.9-tests.tar.gz" "$TESTS_SHA256"

# Extract the official test suite (tarball root: lua-5.4.9-tests/) — the
# conformance gate reads REF_TESTS from here.
if [ ! -d "$REF_DIR/lua-5.4.9-tests/lua-5.4.9-tests" ]; then
  echo "extracting official tests tarball"
  tar -xzf "$REF_DIR/lua-5.4.9-tests/lua-5.4.9-tests.tar.gz" -C "$REF_DIR/lua-5.4.9-tests"
fi

# Platform-aware reference binary names: the MSVC Windows build produces
# lua.exe/luac.exe beside the sources (the ELF/Mach-O hosts produce
# extensionless binaries).
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*) REF_SUFFIX=.exe ;;
  *)                    REF_SUFFIX= ;;
esac
REF_SRC_DIR="$REF_DIR/lua-5.4.9-src/lua-5.4.9/src"
REF_LUA="$REF_SRC_DIR/lua$REF_SUFFIX"
REF_LUAC="$REF_SRC_DIR/luac$REF_SUFFIX"

if [ ! -x "$REF_LUA" ]; then
  # The official Makefile's platform targets (src/Makefile): linux for the
  # glibc hosts, macosx for Darwin. Windows builds with the MSVC toolchain
  # — the official Windows compiler (the tarball ships no MSVC project;
  # luaconf.h v5.4.9 auto-enables LUA_USE_WINDOWS for _WIN32) — via
  # scripts/build-reference-msvc.ps1, which mirrors the Makefile's default
  # CFLAGS (-O2 -DLUA_COMPAT_5_3) over the official source lists. Anything
  # else has no official target — fail explicitly rather than guessing
  # (project rule: no fabricated build paths).
  case "$(uname -s)" in
    Linux)
      echo "building official Lua 5.4.9 reference (make linux)"
      make -C "$REF_DIR/lua-5.4.9-src/lua-5.4.9" linux -j"$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 4)"
      ;;
    Darwin)
      echo "building official Lua 5.4.9 reference (make macosx)"
      make -C "$REF_DIR/lua-5.4.9-src/lua-5.4.9" macosx -j"$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 4)"
      ;;
    MINGW*|MSYS*|CYGWIN*)
      echo "building official Lua 5.4.9 reference (MSVC x64)"
      command -v powershell.exe >/dev/null || {
        echo "powershell.exe required for the Windows reference build" >&2; exit 1; }
      command -v cygpath >/dev/null || {
        echo "cygpath required for the Windows reference build" >&2; exit 1; }
      GOLUA54_REF_DIR="$(cygpath -w "$REF_DIR")" \
        powershell.exe -NoProfile -ExecutionPolicy Bypass \
        -File "$(cygpath -w "$(dirname "$0")/build-reference-msvc.ps1")" || exit 1
      ;;
    *) echo "unsupported reference-build host: $(uname -s) (official Makefile targets: linux, macosx; Windows: MSVC via build-reference-msvc.ps1)" >&2; exit 1 ;;
  esac
fi

"$REF_LUA" -v
echo "reference ready:"
echo "  lua:   $REF_LUA"
echo "  luac:  $REF_LUAC"
echo "  tests: $REF_DIR/lua-5.4.9-tests/lua-5.4.9-tests"
if [ "$CI" = "1" ]; then
  echo "GOLUA54_REF_LUA=$REF_LUA" >> "$GITHUB_ENV"
  echo "GOLUA54_REF_LUAC=$REF_LUAC" >> "$GITHUB_ENV"
  echo "GOLUA54_REF_TESTS=$REF_DIR/lua-5.4.9-tests/lua-5.4.9-tests" >> "$GITHUB_ENV"
fi