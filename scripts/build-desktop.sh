#!/bin/sh
# Build the macOS app. Run from any directory; see docs/DESKTOP.md for prerequisites.
set -eu

if [ "$(uname -s)" != Darwin ]; then
  echo "The desktop app currently supports macOS only." >&2
  exit 1
fi
for tool in go npm wails; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "Missing $tool; see docs/DESKTOP.md for desktop build setup." >&2
    exit 1
  fi
done

desktop_dir=$(CDPATH= cd -- "$(dirname -- "$0")/../desktop" && pwd)
cd "$desktop_dir"
export CGO_CFLAGS="${CGO_CFLAGS:-} -mmacosx-version-min=13.0"
export CGO_LDFLAGS="${CGO_LDFLAGS:-} -mmacosx-version-min=13.0"
# api.ts uses Wails' runtime bridge directly; generated TypeScript is unnecessary.
wails build -skipbindings "$@"

# The app carries its own ais for other machines, so "Install ais" sends one
# that matches the app exactly and the machine needs no internet. Each build
# has its own id, the folder it is installed in there.
version=$(sed -n 's/.*"productVersion": *"\([^"]*\)".*/\1/p' wails.json)
commit=$(git rev-parse --short HEAD 2>/dev/null || echo local)
build="$version-$commit"
hosts="$desktop_dir/build/bin/ais-desktop.app/Contents/Resources/ais"
rm -rf "$hosts"
for target in linux/amd64 linux/arm64 darwin/arm64 darwin/amd64; do
  os=${target%/*}
  arch=${target#*/}
  mkdir -p "$hosts/$os-$arch"
  (cd .. && CGO_ENABLED=0 GOOS=$os GOARCH=$arch CGO_CFLAGS= CGO_LDFLAGS= \
    go build -trimpath -ldflags "-s -w -X main.version=$build" \
    -o "$hosts/$os-$arch/ais" ./cmd/ais)
done
echo "$build" > "$hosts/build"

# Adding files after wails build breaks the bundle's seal, so sign it again,
# ad hoc as wails does, and check the result.
app="$desktop_dir/build/bin/ais-desktop.app"
codesign --force --deep --sign - "$app"
codesign --verify --deep --strict "$app"
