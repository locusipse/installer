#!/bin/sh
# build-explorer.sh SRC VERSION OUT PLATFORM...
#
# Build Centurion Explorer from the checkout SRC once (it is JavaScript), then
# write OUT/centurion-explorer-VERSION-PLATFORM.tar.gz for each PLATFORM:
#
#   bin/centurion-explorer   the launcher (explorer-launcher.sh)
#   app/                     dist/, src/style.css, package.json and the
#                            production node_modules
#   node/                    the pinned Node.js runtime for PLATFORM
#
# Runs on the macOS host and needs Node.js 22 or later there to build. Node
# archives are downloaded from nodejs.org once into build/cache and checked
# against versions.env.
set -eu
# shellcheck source=common.sh
. "$(dirname "$0")/common.sh"

[ $# -ge 4 ] || die "usage: build-explorer.sh SRC VERSION OUT PLATFORM..."
src=$(cd "$1" && pwd)
version=$2
out=$3
shift 3
mkdir -p "$out"
out=$(cd "$out" && pwd)
cache="$INSTALLER_ROOT/build/cache"
work="$INSTALLER_ROOT/build/explorer-$version"
mkdir -p "$cache"
rm -rf "$work"
mkdir -p "$work/app"

say "building Explorer $version from $src"
(cd "$src" && npm ci && npm run build)
cp -R "$src/dist" "$src/package.json" "$src/package-lock.json" "$work/app/"
mkdir -p "$work/app/src"
cp "$src/src/style.css" "$work/app/src/"
(cd "$work/app" && npm ci --omit=dev --ignore-scripts)

for platform in "$@"; do
	check_platform "$platform"
	case $platform in
	darwin-arm64) node_platform=darwin-arm64; sum=$NODE_SHA256_DARWIN_ARM64 ;;
	linux-arm64) node_platform=linux-arm64; sum=$NODE_SHA256_LINUX_ARM64 ;;
	linux-x86_64) node_platform=linux-x64; sum=$NODE_SHA256_LINUX_X86_64 ;;
	*) die "no Node.js pin for $platform" ;;
	esac
	file="node-v$NODE_VERSION-$node_platform.tar.gz"
	if [ ! -f "$cache/$file" ]; then
		say "downloading $file"
		curl -fsSL -o "$cache/$file.part" "https://nodejs.org/dist/v$NODE_VERSION/$file"
		mv "$cache/$file.part" "$cache/$file"
	fi
	got=$(sha256 "$cache/$file")
	[ "$got" = "$sum" ] || die "checksum mismatch for $file: expected $sum, got $got"

	stage="$work/stage-$platform"
	rm -rf "$stage"
	mkdir -p "$stage/bin" "$stage/node/bin"
	tar -xzf "$cache/$file" -C "$work" "node-v$NODE_VERSION-$node_platform/bin/node" \
		"node-v$NODE_VERSION-$node_platform/LICENSE"
	mv "$work/node-v$NODE_VERSION-$node_platform/bin/node" "$stage/node/bin/node"
	mv "$work/node-v$NODE_VERSION-$node_platform/LICENSE" "$stage/node/LICENSE"
	rm -rf "${work:?}/node-v$NODE_VERSION-$node_platform"
	cp -R "$work/app" "$stage/app"
	cp "$RELEASE_DIR/explorer-launcher.sh" "$stage/bin/centurion-explorer"
	chmod 755 "$stage/bin/centurion-explorer"

	archive="$out/centurion-explorer-$version-$platform.tar.gz"
	# COPYFILE_DISABLE keeps macOS tar from adding ._ files for extended
	# attributes: each file in bin/ would become a program on PATH.
	COPYFILE_DISABLE=1 tar -czf "$archive" -C "$stage" bin app node
	say "wrote $archive ($(sha256 "$archive"))"
done
