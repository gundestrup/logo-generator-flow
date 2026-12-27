#!/bin/sh
# Drift check: VERSION, the package.json and package-lock.json versions, the
# README badge and the latest dated CHANGELOG section must agree. Optional
# arg: a release tag (vX.Y.Z) that must also match.
set -eu

fail() { echo "version-check: $1" >&2; exit 1; }

v=$(tr -d '\r\n' < VERSION)
case "$v" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) fail "VERSION '$v' is not MAJOR.MINOR.PATCH" ;;
esac

pkg=$(grep '"version"' package.json | head -1 | sed 's/.*"\([0-9][0-9.]*\)".*/\1/')
[ "$v" = "$pkg" ] || fail "VERSION ($v) != package.json ($pkg)"

# The lockfile repeats the version twice before its first dependency.
lock=$(sed '/"node_modules\//,$d' package-lock.json |
  sed -n 's/^ *"version": "\([^"]*\)".*/\1/p' | tr '\n' ' ')
[ "$lock" = "$v $v " ] || fail "VERSION ($v) != package-lock.json ($lock)"

latest=$(grep -oE '^## \[[0-9]+\.[0-9]+\.[0-9]+\]' CHANGELOG.md | head -1 | tr -d '[]# ')
[ "$v" = "$latest" ] || fail "VERSION ($v) != latest CHANGELOG section ($latest)"

badge=$(grep -oE 'version-[0-9]+\.[0-9]+\.[0-9]+' README.md | head -1 | sed 's/version-//')
[ "$v" = "$badge" ] || fail "VERSION ($v) != README badge ($badge)"

if [ $# -ge 1 ]; then
  [ "$1" = "v$v" ] || fail "release tag '$1' != VERSION v$v"
fi
echo "version-check: OK ($v)"
