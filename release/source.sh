#!/bin/sh
# source.sh REPO TAG DEST
#
# Put a clean checkout of REPO (owner/name) at tag TAG, with its submodules,
# in DEST, and print DEST. A release is always built from a pushed tag, never
# from a working copy. An existing DEST already at that tag is reused.
# GIT_BASE overrides where repositories are cloned from (default
# git@github.com:, for example https://github.com/).
set -eu
# shellcheck source=common.sh
. "$(dirname "$0")/common.sh"

[ $# -eq 3 ] || die "usage: source.sh REPO TAG DEST"
repo=$1
tag=$2
dest=$3
version_of "$tag" >/dev/null
base=${GIT_BASE:-git@github.com:}
url="$base$repo.git"

if [ -d "$dest/.git" ] || [ -f "$dest/.git" ]; then
	want=$(git ls-remote "$url" "refs/tags/$tag^{}" | awk '{ print $1 }')
	[ -n "$want" ] || want=$(git ls-remote "$url" "refs/tags/$tag" | awk '{ print $1 }')
	have=$(git -C "$dest" rev-parse HEAD)
	if [ "$have" = "$want" ] && [ -z "$(git -C "$dest" status --porcelain)" ]; then
		say "reusing $dest at $tag"
		printf '%s\n' "$dest"
		exit 0
	fi
	die "$dest exists but is not a clean checkout of $tag; remove it first"
fi

say "cloning $repo $tag into $dest"
mkdir -p "$(dirname "$dest")"
git clone --quiet --depth 1 --branch "$tag" --recurse-submodules --shallow-submodules "$url" "$dest" >&2
printf '%s\n' "$dest"
