#!/bin/sh
# Build the tagged Forma executable with the two public assets of the
# independently tagged Forma Explorer. No project or run data is packaged.
set -eu
# shellcheck source=common.sh
. "$(dirname "$0")/common.sh"

[ "$#" -ge 6 ] || die "usage: build-forma.sh SRC TAG VIEWER VIEWER_TAG OUT PLATFORM..."
src=$(cd "$1" && pwd)
version=$(version_of "$2")
viewer=$(cd "$3" && pwd)
view_version=$(version_of "$4")
mkdir -p "$5"
out=$(cd "$5" && pwd)
shift 5
work=$(mktemp -d "${TMPDIR:-/tmp}/forma-release.XXXXXX")
trap 'rm -rf "$work"' EXIT INT TERM
(cd "$viewer" && npm ci --no-fund --no-audit && npm run build)
# Copy the source to avoid including stale ignored files in the embed.
mkdir -p "$work/src"
cp -R "$src/cmd" "$src/internal" "$src/schema" "$src/vendor" "$src/go.mod" "$src/go.sum" "$work/src/"
assets="$work/src/internal/cli/explorer_dist"
rm -rf "$assets"
mkdir -p "$assets" "$work/stage/bin"
for name in index.html prototype.js; do
	test -s "$viewer/dist/$name" || die "missing Forma Explorer asset $name"
	cp "$viewer/dist/$name" "$assets/"
done
for platform in "$@"; do
	check_platform "$platform"
	os=${platform%%-*}
	arch=${platform#*-}
	case $arch in x86_64) arch=amd64 ;; esac
	(cd "$work/src" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -mod=vendor -trimpath -tags explorer -ldflags "-X github.com/locusipse/forma/internal/cli.Version=$version" -o "$work/stage/bin/forma" ./cmd/forma)
	archive="$out/forma-$version-$platform.tar.gz"
	COPYFILE_DISABLE=1 tar -czf "$archive" -C "$work/stage" bin
	say "wrote $archive ($(sha256 "$archive"))"
done
printf '%s\n' "$view_version" >"$out/forma-explorer.version"
