#!/bin/sh
# source.sh REPO TAG DEST
#
# Put a clean checkout of REPO (owner/name) at tag TAG, with its submodules,
# in DEST, and print DEST. A release is always built from a pushed tag, never
# from a working copy. An existing DEST already at that tag is reused.
# Vendored packages sometimes ship a .gitattributes of their own that converts
# line endings (zstd's marks its Visual Studio files `eol=crlf`), so Git lists
# files as modified right after a clone. Every repository in the checkout that
# has a vendor/ directory gets `vendor/** -text` in its info/attributes, which
# outranks every .gitattributes file, before the checkout is judged clean.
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

# mark_vendor_text DIR: add the rule to the info/attributes of the repository
# at DIR when it has a vendor/ directory, once.
mark_vendor_text() {
	[ -d "$1/vendor" ] || return 0
	attributes=$(cd "$1" && git rev-parse --git-path info/attributes)
	case $attributes in /*) ;; *) attributes=$1/$attributes ;; esac
	if [ -f "$attributes" ] && grep -qxF 'vendor/** -text' "$attributes"; then
		return 0
	fi
	mkdir -p "$(dirname "$attributes")"
	printf '%s\n' 'vendor/** -text' >>"$attributes"
}

# mark_vendor_text_all DIR: the same for DIR and each submodule below it.
mark_vendor_text_all() {
	mark_vendor_text "$1"
	git -C "$1" submodule --quiet foreach --recursive pwd |
		while IFS= read -r sub; do
			mark_vendor_text "$sub"
		done
}

if [ -d "$dest/.git" ] || [ -f "$dest/.git" ]; then
	want=$(git ls-remote "$url" "refs/tags/$tag^{}" | awk '{ print $1 }')
	[ -n "$want" ] || want=$(git ls-remote "$url" "refs/tags/$tag" | awk '{ print $1 }')
	have=$(git -C "$dest" rev-parse HEAD)
	mark_vendor_text_all "$dest"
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
mark_vendor_text_all "$dest"
printf '%s\n' "$dest"
