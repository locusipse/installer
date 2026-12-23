#!/bin/sh
# build-centurion.sh SRC VERSION PLATFORM OUT
#
# Build centurion's `dist` preset from the checkout SRC for PLATFORM and write
# OUT/centurion-VERSION-PLATFORM.tar.gz, holding bin/ (every program the
# build installs; it must hold centurion and centuriond), share/ (the plugin,
# share/centurion/, when the build installs one) and, on macOS, lib/ with the
# LLVM runtime it needs.
#
# Runs on the macOS host for darwin-arm64, and inside the toolchain image for
# the Linux platforms (`make dist-centurion` arranges both). JOBS bounds the
# build's parallelism (default 4).
set -eu
# shellcheck source=common.sh
. "$(dirname "$0")/common.sh"

[ $# -eq 4 ] || die "usage: build-centurion.sh SRC VERSION PLATFORM OUT"
src=$(cd "$1" && pwd)
version=$2
platform=$3
out=$4
check_platform "$platform"
mkdir -p "$out"
out=$(cd "$out" && pwd)
jobs=${JOBS:-4}

build="$src/build/release-$platform"
stage="$src/build/stage-$platform"
rm -rf "$stage"

say "configuring centurion $version for $platform in $build"
# On Linux, link with LLVM's lld: GNU ld runs out of memory on centurion's
# static link inside a Docker VM of 12 GB.
case $platform in
linux-*) linker="-DCMAKE_LINKER_TYPE=LLD" ;;
*) linker="" ;;
esac
# shellcheck disable=SC2086 # $linker is empty or one word
(cd "$src" && cmake --preset dist -B "$build" $linker)
say "building with $jobs jobs"
cmake --build "$build" --parallel "$jobs"
cmake --install "$build" --prefix "$stage"
[ -d "$stage/bin" ] || die "the build installed no programs"
for program in centurion centuriond; do
	[ -f "$stage/bin/$program" ] && [ -x "$stage/bin/$program" ] ||
		die "the build did not install bin/$program, and the archive must carry it"
done

case $platform in
darwin-*)
	llvm=${LLVM_ROOT:-$(brew --prefix llvm)}
	llvm=$(cd "$llvm" && pwd -P)
	mkdir -p "$stage/lib"
	# Ship the LLVM runtime beside the programs (cmake/llvm-toolchain.cmake
	# explains why it isn't linked statically on macOS), and point every
	# reference at @rpath, with @executable_path/../lib as the rpath.
	queue=$(ls "$stage/bin"/*)
	done_list=""
	while [ -n "$queue" ]; do
		next=""
		for f in $queue; do
			case " $done_list " in *" $f "*) continue ;; esac
			done_list="$done_list $f"
			strip -S "$f" 2>/dev/null || true
			otool -L "$f" | awk 'NR > 1 { print $1 }' | while read -r dep; do
				name=${dep##*/}
				case $dep in
				"$llvm"/* | /opt/homebrew/* | /usr/local/opt/* | @rpath/libc++* | @rpath/libunwind*) ;;
				*) continue ;;
				esac
				if [ ! -f "$stage/lib/$name" ]; then
					real=$(find "$llvm/lib" -name "$name" | head -n 1)
					[ -n "$real" ] || die "cannot find $name under $llvm/lib"
					cp -L "$real" "$stage/lib/$name"
					chmod 644 "$stage/lib/$name"
					install_name_tool -id "@rpath/$name" "$stage/lib/$name"
				fi
				install_name_tool -change "$dep" "@rpath/$name" "$f"
			done
			for lib in "$stage/lib"/*; do
				[ -e "$lib" ] || continue
				case " $done_list $next " in *" $lib "*) ;; *) next="$next $lib" ;; esac
			done
		done
		queue=$next
	done
	for f in "$stage/bin"/*; do
		otool -l "$f" | awk '/LC_RPATH/ { getline; getline; print $2 }' | while read -r rp; do
			install_name_tool -delete_rpath "$rp" "$f"
		done
		install_name_tool -add_rpath "@executable_path/../lib" "$f"
	done
	for f in "$stage/lib"/* "$stage/bin"/*; do
		[ -e "$f" ] || continue
		codesign --force --sign - "$f"
		if otool -L "$f" | awk 'NR > 1' | grep -qE "$llvm|/opt/homebrew|/usr/local/opt"; then
			die "$f still refers to the build machine's LLVM"
		fi
	done
	;;
linux-*)
	for f in "$stage/bin"/*; do
		llvm-strip --strip-debug "$f"
		if readelf -d "$f" | grep NEEDED | grep -qE 'libc\+\+|libunwind'; then
			die "$f links the C++ runtime dynamically; the dist preset should link it statically"
		fi
	done
	;;
esac

# Each program must at least start.
for f in "$stage/bin"/*; do
	"$f" --version >/dev/null 2>&1 || "$f" --help >/dev/null 2>&1 ||
		die "$f does not start"
done

archive="$out/centurion-$version-$platform.tar.gz"
dirs=bin
[ -d "$stage/lib" ] && dirs="$dirs lib"
[ -d "$stage/share" ] && dirs="$dirs share"
# COPYFILE_DISABLE keeps macOS tar from adding ._ files for extended
# attributes: each file in bin/ would become a program on PATH.
# shellcheck disable=SC2086
COPYFILE_DISABLE=1 tar -czf "$archive" -C "$stage" $dirs
say "wrote $archive ($(sha256 "$archive"))"
