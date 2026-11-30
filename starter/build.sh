#!/bin/sh
set -eu

if [ "$#" -eq 0 ]; then
  echo 'Usage: starter/build.sh <goos/goarch> [<goos/goarch> ...]' >&2
  exit 2
fi
for target do
  case "$target" in
    darwin/amd64|darwin/arm64|linux/amd64|linux/arm64|windows/amd64|windows/arm64) ;;
    *) echo "Unsupported target: $target" >&2; exit 2 ;;
  esac
done

repo=$(CDPATH= cd -P -- "$(dirname -- "$0")/.." && pwd -P)
version=$(cat "$repo/starter/VERSION")
case "$version" in
  ''|*[!0-9.]*) echo 'Invalid starter/VERSION' >&2; exit 2 ;;
esac
out="$repo/dist/atlas-starter/v$version"
mkdir -p "$out"
stage=$(mktemp -d "$out/.build.XXXXXX")
trap 'rm -rf "$stage"' EXIT
trap 'exit 1' HUP INT TERM
mkdir "$stage/telemetry"
printf 'off\n' > "$stage/telemetry/mode"

# Compile from a fresh directory containing only these source inputs.
while IFS= read -r file; do
  dir=$(dirname "$file")
  source_dir=$(CDPATH= cd -P -- "$repo/$dir" && pwd -P)
  if [ "$source_dir" != "$repo/$dir" ] || [ ! -f "$repo/$file" ] || [ -L "$repo/$file" ]; then
    echo "Expected a regular source file: $file" >&2
    exit 1
  fi
  mkdir -p "$stage/source/$dir"
  cp "$repo/$file" "$stage/source/$file"
done <<'SOURCE_FILES'
cli/go.mod
cli/go.sum
cli/cmd/atlas/main.go
cli/internal/atlas/check.go
cli/internal/atlas/init.go
cli/internal/atlas/init_publish_darwin.go
cli/internal/atlas/init_publish_linux.go
cli/internal/atlas/init_publish_other.go
cli/internal/atlas/init_publish_windows.go
cli/internal/atlas/metadata.go
cli/internal/atlas/model.go
cli/internal/atlas/ops.go
cli/internal/atlas/projects.go
cli/internal/atlas/render.go
cli/internal/atlas/root.go
cli/internal/atlas/store.go
cli/internal/atlas/t3.go
cli/internal/atlas/starter/AGENTS.md
cli/internal/atlas/starter/templates/effort.md
cli/internal/atlas/starter/templates/project.md
starter/README.md
starter/THIRD-PARTY-NOTICES.txt
SOURCE_FILES

for target do
  goos=${target%/*}
  goarch=${target#*/}
  binary=atlas
  if [ "$goos" = windows ]; then
    binary=atlas.exe
  fi
  archive="atlas-starter-v$version-$goos-$goarch.zip"
  if [ -d "$out/$archive" ] || [ -L "$out/$archive" ]; then
    echo "Invalid archive destination: $out/$archive" >&2
    exit 1
  fi
  bundle=$(mktemp -d "$stage/bundle.XXXXXX")
  cp "$stage/source/starter/README.md" "$stage/source/starter/THIRD-PARTY-NOTICES.txt" "$bundle/"

  # Local toolchain and module cache only. Keep VCS and build paths out.
  GOENV=off GOFLAGS= GOWORK=off GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off \
    GONOPROXY=none GOVCS='*:off' GOCACHEPROG= TEST_TELEMETRY_DIR="$stage/telemetry" \
    GO_TELEMETRY_CHILD= GO_TELEMETRY_CHILD_UPLOAD= \
    GOEXPERIMENT= CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" GOAMD64=v1 GOARM64=v8.0 \
    go -C "$stage/source/cli" build -mod=readonly -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.version=v$version" -o "$bundle/$binary" ./cmd/atlas
  if [ ! -s "$bundle/$binary" ]; then
    echo "Build did not produce an executable for $target" >&2
    exit 1
  fi

  # Archive only the executable, instructions and third-party notices.
  (cd "$bundle" && ZIPOPT= ZIP= zip -Xq "$stage/$archive" "$binary" README.md THIRD-PARTY-NOTICES.txt)
  mv "$stage/$archive" "$out/"
  printf '%s\n' "$out/$archive"
done
