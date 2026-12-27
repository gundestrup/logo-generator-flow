#!/bin/sh
# Build the release archives into dist/ (replaced on every run):
#   logo-generator_<ver>_<os>_<arch>.tar.gz   (.zip on Windows)
#   checksums.txt      SHA-256 of every archive
#   release-notes.md   the CHANGELOG section of VERSION
# Then unpack the archive for this machine and render a site from it.
# Used by .github/workflows/release.yml; run it locally with `make dist`.
set -eu
cd "$(dirname "$0")/.."

fail() { echo "package-release: $1" >&2; exit 1; }

targets="darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64"

# Explicit list, never a glob: assets/ and configs/ can hold private files.
files="LICENSE README.md
configs/acme.json
assets/templates/logo.svg
assets/images/mark.svg assets/images/photo.png assets/images/badge.svg"

command -v zip >/dev/null || fail "zip not found"
v=$(tr -d '\r\n' < VERSION)

rm -rf dist
mkdir dist
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

awk -v head="## [$v]" '
  index($0, head) == 1 { found = 1; next }
  found && /^## \[/ { exit }
  found { print }
' CHANGELOG.md > dist/release-notes.md
grep -q '[^[:space:]]' dist/release-notes.md || fail "CHANGELOG.md has no notes for $v"

for target in $targets; do
  os=${target%/*}
  arch=${target#*/}
  name="logo-generator_${v}_${os}_${arch}"
  exe=
  [ "$os" != windows ] || exe=.exe

  # The Makefile owns the build flags.
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch make -s build BIN="$tmp/$name/logo-generator$exe"
  for f in $files; do
    mkdir -p "$tmp/$name/$(dirname "$f")"
    cp "$f" "$tmp/$name/$f"
  done

  if [ "$os" = windows ]; then
    (cd "$tmp" && zip -qrX "$name.zip" "$name")
    mv "$tmp/$name.zip" dist/
  else
    # COPYFILE_DISABLE and --no-xattrs keep macOS metadata out.
    COPYFILE_DISABLE=1 tar --no-xattrs -czf "dist/$name.tar.gz" -C "$tmp" "$name"
  fi
  echo "packaged $name"
done

(cd dist && shasum -a 256 logo-generator_* > checksums.txt)

# Smoke test: only the unpacked files, no converters needed.
name="logo-generator_${v}_$(go env GOHOSTOS)_$(go env GOHOSTARCH)"
[ -f "dist/$name.tar.gz" ] || fail "no archive for this machine to test ($name)"
mkdir "$tmp/smoke"
tar -xzf "dist/$name.tar.gz" -C "$tmp/smoke"
cd "$tmp/smoke/$name"
got=$(./logo-generator -version)
[ "$got" = "logo-generator $v" ] || fail "-version printed '$got', want $v"
sed 's/"formats": \[.*\]/"formats": ["svg"]/' configs/acme.json > svg-only.json
./logo-generator -configs svg-only.json
grep -q "Acme Corporation" output/acme/logo.svg || fail "smoke render is missing its text"
echo "package-release: OK ($v)"
