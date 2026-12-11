#!/bin/sh
# publish.sh RELEASE DIST
#
# Publish a release that manifest.sh wrote into DIST:
#
#   1. each component's archives to the GitHub release of its own tag in its
#      own repository (created if missing; the tag must already be pushed);
#   2. release.txt, install.sh, the installer program for each platform
#      (centurion-update-PLATFORM) and SHA256SUMS to release vRELEASE of the
#      installer repository, created at the installer's current commit.
#
# A dry run unless PUBLISH=1: it reads GitHub to check what exists and prints
# the commands that would change it. An asset that is already published with
# different content stops the run: a published file is never replaced.
# PRERELEASE=1 marks new releases as pre-releases.
set -eu
# shellcheck source=common.sh
. "$(dirname "$0")/common.sh"

[ $# -eq 2 ] || die "usage: publish.sh RELEASE DIST"
release=$1
dist=$(cd "$2" && pwd)
manifest="$dist/release.txt"
[ -f "$manifest" ] || die "no release.txt in $dist; run manifest.sh first"
grep -qx "release $release" "$manifest" || die "$manifest is not for release $release"
command -v gh >/dev/null 2>&1 || die "the GitHub CLI (gh) is required"
gh auth status >/dev/null 2>&1 || die "run 'gh auth login' first"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/publish.XXXXXX")
trap 'rm -rf "$tmp"' EXIT INT TERM

run() {
	if [ "${PUBLISH:-0}" = 1 ]; then
		"$@"
	else
		printf 'would run:' >&2
		printf ' %s' "$@" >&2
		printf '\n' >&2
	fi
}

prerelease=""
[ "${PRERELEASE:-0}" = 1 ] && prerelease=--prerelease

# publish_to REPO TAG TITLE TARGET FILE...: make sure release TAG of REPO
# holds exactly these files. TARGET is a commit for a tag that may not exist
# yet, or empty when the tag must already be pushed.
publish_to() {
	p_repo=$1 p_tag=$2 p_title=$3 p_target=$4
	shift 4
	if [ -z "$p_target" ]; then
		gh api "repos/$p_repo/git/ref/tags/$p_tag" >/dev/null 2>&1 ||
			die "$p_repo has no tag $p_tag; push it first"
	fi
	if gh release view "$p_tag" -R "$p_repo" >/dev/null 2>&1; then
		missing=""
		for f in "$@"; do
			name=${f##*/}
			if gh release view "$p_tag" -R "$p_repo" --json assets --jq '.assets[].name' | grep -qx "$name"; then
				rm -f "$tmp/$name"
				gh release download "$p_tag" -R "$p_repo" -p "$name" -D "$tmp" >/dev/null
				[ "$(sha256 "$tmp/$name")" = "$(sha256 "$f")" ] ||
					die "$p_repo $p_tag already has a different $name; publish a new version instead"
				say "$p_repo $p_tag: $name is already published"
			else
				missing="$missing $f"
			fi
		done
		if [ -n "$missing" ]; then
			# shellcheck disable=SC2086
			run gh release upload "$p_tag" -R "$p_repo" $missing
		fi
	else
		if [ -n "$p_target" ]; then
			# shellcheck disable=SC2086
			run gh release create "$p_tag" -R "$p_repo" --target "$p_target" --title "$p_title" \
				--notes "Installer release $release." $prerelease "$@"
		else
			# shellcheck disable=SC2086
			run gh release create "$p_tag" -R "$p_repo" --verify-tag --title "$p_title" \
				--notes "Published by the installer's release/publish.sh for installer release $release." \
				$prerelease "$@"
		fi
	fi
}

# 1. Component archives, one release per repository and tag.
awk '$1 == "asset" { print $5, $6, $2, $3 }' "$manifest" | sort -u >"$tmp/releases"
while read -r repo tag component version; do
	files=$(awk -v r="$repo" -v t="$tag" -v d="$dist" '$1 == "asset" && $5 == r && $6 == t { print d "/" $7 }' "$manifest")
	for f in $files; do
		[ -f "$f" ] || die "$f is listed in release.txt but missing"
		want=$(awk -v n="${f##*/}" '$1 == "asset" && $7 == n { print $8 }' "$manifest")
		[ "$(sha256 "$f")" = "$want" ] || die "${f##*/} does not match release.txt"
	done
	# shellcheck disable=SC2086
	publish_to "$repo" "$tag" "$component $version" "" $files
done <"$tmp/releases"

# 2. The installer release, at the installer's current commit, which must be
# pushed and must hold the install.sh being published.
head=$(git -C "$INSTALLER_ROOT" rev-parse HEAD)
[ -z "$(git -C "$INSTALLER_ROOT" status --porcelain -- install.sh)" ] ||
	die "install.sh has uncommitted changes"
cmp -s "$dist/install.sh" "$INSTALLER_ROOT/install.sh" ||
	die "$dist/install.sh differs from the installer's install.sh; rerun manifest.sh"
git -C "$INSTALLER_ROOT" fetch --quiet origin
[ -n "$(git -C "$INSTALLER_ROOT" branch -r --contains "$head")" ] ||
	die "the installer's commit $head is not pushed"
programs=""
for p in $PLATFORMS; do
	f="$dist/centurion-update-$p"
	[ -f "$f" ] || die "no centurion-update-$p in $dist; run make dist-installer"
	want=$(awk -v n="centurion-update-$p" '$2 == n { print $1 }' "$dist/SHA256SUMS")
	[ "$(sha256 "$f")" = "$want" ] || die "centurion-update-$p does not match SHA256SUMS; rerun manifest.sh"
	programs="$programs $f"
done
# shellcheck disable=SC2086
publish_to "$INSTALLER_REPO" "v$release" "Centurion $release" "$head" \
	"$dist/release.txt" "$dist/install.sh" $programs "$dist/SHA256SUMS"

if [ "${PUBLISH:-0}" = 1 ]; then
	say "published release $release"
else
	say "dry run: nothing was changed; rerun with PUBLISH=1 to publish"
fi
