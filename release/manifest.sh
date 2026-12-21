#!/bin/sh
# manifest.sh RELEASE DIST
#
# Write DIST/release.txt (format 1, see the spec) for installer release
# RELEASE from the archives in DIST, named COMPONENT-VERSION-PLATFORM.tar.gz,
# and DIST/SHA256SUMS. Each component's tag is vVERSION in its own
# repository. DIST must also hold the installer program for every platform,
# centurion-update-PLATFORM (`make dist-installer`). Copies install.sh into
# DIST, so DIST is a complete release that `install.sh --from-dir DIST` can
# install.
set -eu
# shellcheck source=common.sh
. "$(dirname "$0")/common.sh"

[ $# -eq 2 ] || die "usage: manifest.sh RELEASE DIST"
release=$1
dist=$(cd "$2" && pwd)
case $release in '' | *[!A-Za-z0-9._+-]* | .*) die "bad release name: $release" ;; esac

out="$dist/release.txt.tmp"
{
	printf '# Centurion release %s, written by release/manifest.sh\n' "$release"
	printf 'format 1\n'
	printf 'release %s\n' "$release"
} >"$out"

found=0
for archive in "$dist"/*.tar.gz; do
	[ -e "$archive" ] || continue
	file=${archive##*/}
	base=${file%.tar.gz}
	component=""
	for c in centurion-explorer centurion forma; do
		case $base in "$c"-*) component=$c; break ;; esac
	done
	[ -n "$component" ] || die "not a component archive: $file"
	rest=${base#"$component"-}
	platform=""
	for p in $PLATFORMS; do
		case $rest in *-"$p") platform=$p; break ;; esac
	done
	[ -n "$platform" ] || die "no known platform in $file"
	version=${rest%-"$platform"}
	case $component in
	forma) repo=$FORMA_REPO ;;
	centurion) repo=$CENTURION_REPO ;;
	centurion-explorer) repo=$EXPLORER_REPO ;;
	esac
	printf 'asset %s %s %s %s v%s %s %s\n' "$component" "$version" "$platform" "$repo" \
		"$version" "$file" "$(sha256 "$archive")" >>"$out"
	found=$((found + 1))
done
[ "$found" -gt 0 ] || die "no archives in $dist"

if grep -q '^asset forma ' "$out" || [ -f "$dist/forma-explorer.version" ]; then
	[ -f "$dist/forma-explorer.version" ] || die "missing Forma Explorer version"
	viewer=$(version_of "v$(cat "$dist/forma-explorer.version")")
	printf 'forma-explorer %s\n' "$viewer" >>"$out"
	for p in $PLATFORMS; do
		for component in centurion centurion-explorer forma; do
			awk -v p="$p" -v c="$component" '$1=="asset" && $2==c && $4==p {n++} END {exit n!=1}' "$out" ||
				die "expected one $component archive for $p"
		done
	done
fi

for p in $PLATFORMS; do
	[ -f "$dist/centurion-update-$p" ] ||
		die "no centurion-update-$p in $dist; run make dist-installer RELEASE=$release"
done

mv "$out" "$dist/release.txt"
cp "$INSTALLER_ROOT/install.sh" "$dist/install.sh"
(
	cd "$dist"
	for f in *.tar.gz centurion-update-* release.txt install.sh; do
		printf '%s  %s\n' "$(sha256 "$f")" "$f"
	done
) >"$dist/SHA256SUMS"
say "wrote $dist/release.txt with $found archives"
