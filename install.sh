#!/bin/sh
# Install Centurion and Centurion Explorer into ~/.centurion.
#
# While the repositories are private, run it through the GitHub CLI:
#
#   gh api -H 'Accept: application/vnd.github.raw' \
#     repos/locusipse/installer/contents/install.sh | sh
#
# Options (pass them after `sh -s --` when piping):
#   --home DIR       install here instead of $CENTURION_HOME or ~/.centurion
#   --release NAME   install this release instead of the latest
#   --from-dir DIR   read release.txt and the archives from DIR, not GitHub
#   --modify-path    add DIR/bin to PATH in the shell's startup file
#   --check          say whether a newer release exists; change nothing
#   --uninstall      remove the installed programs; keep data/ and config.toml
#   -h, --help       print this help
#
# Installing also writes DIR/bin/centurion-update. It fetches the latest
# install.sh from the source recorded in DIR/manifest.json and runs it on
# DIR: `centurion-update` updates to the latest release, `centurion-update
# --release NAME` moves to (or back to) NAME, and `centurion-update --check`
# only reports. The release before the current one is kept, so moving back
# needs no download; older releases are removed.
#
# The layout and both manifests are described in docs/spec.md. POSIX sh
# only: no bash, jq or Python on the target machine.
set -eu

FORMAT=1
installer_repo=${CENTURION_INSTALLER_REPO:-locusipse/installer}
home=${CENTURION_HOME:-${HOME}/.centurion}
release=""
from_dir=""
modify_path=0
action=install
tmp=""
previous_release=""

say() { printf 'centurion-install: %s\n' "$*" >&2; }
die() { say "error: $*"; exit 1; }

usage() {
	cat <<'USAGE'
Install Centurion and Centurion Explorer into ~/.centurion.

  install.sh [--home DIR] [--release NAME] [--from-dir DIR] [--modify-path]
  install.sh --check [--home DIR] [--release NAME] [--from-dir DIR]
  install.sh --uninstall [--home DIR]

After installing, run DIR/bin/centurion-update to update.
USAGE
}

cleanup() { if [ -n "$tmp" ]; then rm -rf "$tmp"; fi; }
trap cleanup EXIT INT TERM

while [ $# -gt 0 ]; do
	case $1 in
	--home) [ $# -ge 2 ] || die "--home needs a directory"; home=$2; shift 2 ;;
	--release) [ $# -ge 2 ] || die "--release needs a name"; release=$2; shift 2 ;;
	--from-dir) [ $# -ge 2 ] || die "--from-dir needs a directory"; from_dir=$2; shift 2 ;;
	--modify-path) modify_path=1; shift ;;
	--check) action=check; shift ;;
	--uninstall) action=uninstall; shift ;;
	-h | --help) usage; exit 0 ;;
	*) die "unknown option: $1 (try --help)" ;;
	esac
done

case $home in
/*) ;;
*) die "--home must be an absolute path: $home" ;;
esac
home=${home%/}
if [ -n "$from_dir" ]; then
	case $from_dir in
	/*) ;;
	*) from_dir=$(cd "$from_dir" && pwd) || die "no such directory: $from_dir" ;;
	esac
fi

# A name used in a path or in JSON: letters, digits and . _ + - only, and not
# starting with a dot.
safe() {
	case $1 in
	'' | *[!A-Za-z0-9._+-]* | .*) return 1 ;;
	*) return 0 ;;
	esac
}

platform() {
	if [ -n "${CENTURION_PLATFORM:-}" ]; then
		printf '%s\n' "$CENTURION_PLATFORM"
		return
	fi
	os=$(uname -s)
	arch=$(uname -m)
	case $os in
	Darwin) os=darwin ;;
	Linux) os=linux ;;
	*) die "unsupported operating system: $os" ;;
	esac
	case $arch in
	arm64 | aarch64) arch=arm64 ;;
	x86_64 | amd64) arch=x86_64 ;;
	*) die "unsupported architecture: $arch" ;;
	esac
	printf '%s-%s\n' "$os" "$arch"
}

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | awk '{print $1}'
	else
		die "neither sha256sum nor shasum is installed"
	fi
}

have_gh() {
	command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1
}

# fetch REPO TAG FILE DEST_DIR: put one release asset in DEST_DIR. An empty
# TAG means the repository's latest release. Private repositories need an
# authenticated GitHub CLI; public ones can be downloaded with curl.
fetch() {
	f_repo=$1 f_tag=$2 f_file=$3 f_dest=$4
	if [ -n "$from_dir" ]; then
		[ -f "$from_dir/$f_file" ] || die "$from_dir/$f_file not found"
		cp "$from_dir/$f_file" "$f_dest/$f_file"
	elif have_gh; then
		if [ -n "$f_tag" ]; then
			gh release download "$f_tag" -R "$f_repo" -p "$f_file" -D "$f_dest" --clobber ||
				die "could not download $f_file from $f_repo $f_tag"
		else
			gh release download -R "$f_repo" -p "$f_file" -D "$f_dest" --clobber ||
				die "could not download $f_file from the latest $f_repo release"
		fi
	elif command -v curl >/dev/null 2>&1; then
		if [ -n "$f_tag" ]; then
			url="https://github.com/$f_repo/releases/download/$f_tag/$f_file"
		else
			url="https://github.com/$f_repo/releases/latest/download/$f_file"
		fi
		curl -fsSL -o "$f_dest/$f_file" "$url" ||
			die "could not download $url (private repositories need 'gh auth login')"
	else
		die "install the GitHub CLI and run 'gh auth login', or install curl"
	fi
}

source_name() {
	if [ -n "$from_dir" ]; then
		printf 'dir:%s\n' "$from_dir"
	else
		printf 'github:%s\n' "$installer_repo"
	fi
}

json_string() {
	printf '"%s"' "$(printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g')"
}

# fetch_manifest: download release.txt (the latest, or $release) into $tmp,
# check it and write $tmp/assets, one line per asset for this platform:
# "component version repo tag file sha256". Sets $release_name.
fetch_manifest() {
	plat=$1
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/centurion-install.XXXXXX")
	tag=""
	if [ -n "$release" ]; then
		safe "$release" || die "bad release name: $release"
		tag="v$release"
	fi
	fetch "$installer_repo" "$tag" release.txt "$tmp"
	m="$tmp/release.txt"
	first=$(sed -e '/^[[:space:]]*#/d' -e '/^[[:space:]]*$/d' "$m" | head -n 1)
	[ "$first" = "format $FORMAT" ] || die "release manifest is not format $FORMAT: $first"
	release_name=$(awk '$1 == "release" { print $2; exit }' "$m")
	safe "$release_name" || die "release manifest has no valid release name"
	if [ -n "$release" ] && [ "$release" != "$release_name" ]; then
		die "asked for release $release, but the manifest is for $release_name"
	fi
	awk -v plat="$plat" '$1 == "asset" && $4 == plat { print $2, $3, $5, $6, $7, $8 }' "$m" >"$tmp/assets"
	[ -s "$tmp/assets" ] || die "release $release_name has nothing for $plat"
	while read -r c v r t f s; do
		{ safe "$c" && safe "$v" && safe "$t" && safe "$f"; } || die "unsafe asset line for $c"
		case $r in
		*/*/* | /* | */ | '' | *[!A-Za-z0-9._/-]*) die "bad repository for $c: $r" ;;
		*/*) ;;
		*) die "bad repository for $c: $r" ;;
		esac
		case $s in *[!0-9a-f]*) die "bad sha256 for $f" ;; esac
		[ ${#s} -eq 64 ] || die "bad sha256 for $f"
	done <"$tmp/assets"
}

# Unpack every asset into versions/$release_name, verifying each checksum
# before anything is unpacked. A partly unpacked release is never used.
stage_release() {
	dest="$home/versions/$release_name"
	if [ -f "$dest/.complete" ]; then
		say "release $release_name is already unpacked"
		return
	fi
	staging="$home/versions/.staging-$release_name-$$"
	rm -rf "$staging"
	mkdir -p "$staging" "$tmp/download"
	while read -r c v r t f s; do
		say "downloading $c $v ($f)"
		fetch "$r" "$t" "$f" "$tmp/download"
		got=$(sha256 "$tmp/download/$f")
		if [ "$got" != "$s" ]; then
			rm -rf "$staging"
			die "checksum mismatch for $f: expected $s, got $got"
		fi
		mkdir "$staging/$c"
		tar -xzf "$tmp/download/$f" -C "$staging/$c" || { rm -rf "$staging"; die "could not unpack $f"; }
		[ -d "$staging/$c/bin" ] || { rm -rf "$staging"; die "$f has no bin/ directory"; }
	done <"$tmp/assets"
	: >"$staging/.complete"
	rm -rf "$dest"
	mv "$staging" "$dest"
}

# Point current at the release and bin/ at current's programs. Sets
# $previous_release to the release current pointed at before, if another.
link_release() {
	if [ -L "$home/current" ]; then
		previous_release=$(basename "$(readlink "$home/current")")
		[ "$previous_release" = "$release_name" ] && previous_release=""
	fi
	mkdir -p "$home/bin"
	# Check for clashes before changing anything.
	while read -r c v r t f s; do
		for p in "$home/versions/$release_name/$c/bin"/*; do
			[ -e "$p" ] || continue
			n=$(basename "$p")
			[ "$n" = centurion-update ] && die "$c ships a program named centurion-update"
			if [ -e "$home/bin/$n" ] || [ -L "$home/bin/$n" ]; then
				case $(readlink "$home/bin/$n" 2>/dev/null || true) in
				../current/*) ;;
				*) die "$home/bin/$n exists and was not installed here" ;;
				esac
			fi
		done
	done <"$tmp/assets"
	ln -sfn "versions/$release_name" "$home/current"
	for l in "$home/bin"/*; do
		[ -L "$l" ] || continue
		case $(readlink "$l") in ../current/*) rm -f "$l" ;; esac
	done
	while read -r c v r t f s; do
		for p in "$home/current/$c/bin"/*; do
			[ -e "$p" ] || continue
			n=$(basename "$p")
			[ -L "$home/bin/$n" ] && die "two components ship a program named $n"
			ln -s "../current/$c/bin/$n" "$home/bin/$n"
		done
	done <"$tmp/assets"
	write_update_script
}

# Keep the current release and the one before it; remove the rest.
prune_releases() {
	for d in "$home/versions"/*; do
		[ -d "$d" ] || continue
		n=$(basename "$d")
		[ "$n" = "$release_name" ] && continue
		[ -n "$previous_release" ] && [ "$n" = "$previous_release" ] && continue
		rm -rf "$d"
		say "removed old release $n"
	done
}

write_update_script() {
	u="$home/bin/centurion-update"
	if [ -L "$u" ] || { [ -e "$u" ] && ! grep -qs '^# centurion-update, written by install.sh' "$u"; }; then
		die "$u exists and was not written by this installer"
	fi
	cat >"$u.tmp" <<'UPDATE'
#!/bin/sh
# centurion-update, written by install.sh; it is replaced on every install.
# Update this Centurion installation: fetch the latest install.sh from the
# source recorded in manifest.json and run it on this directory. Options go
# to install.sh: --release NAME, --check, --modify-path.
set -eu
home=$(cd "$(dirname "$0")/.." && pwd)
repo=${CENTURION_INSTALLER_REPO:-locusipse/installer}
if [ ! -f "$home/manifest.json" ]; then
	echo "centurion-update: no manifest.json in $home" >&2
	exit 1
fi
source=$(sed -n 's/^  "source": "\(.*\)",$/\1/p' "$home/manifest.json")
tmp=$(mktemp -d "${TMPDIR:-/tmp}/centurion-update.XXXXXX")
trap 'rm -rf "$tmp"' EXIT INT TERM
case $source in
dir:*)
	dir=${source#dir:}
	cp "$dir/install.sh" "$tmp/install.sh"
	set -- --from-dir "$dir" "$@"
	;;
github:*)
	repo=${source#github:}
	if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
		gh release download -R "$repo" -p install.sh -D "$tmp"
	else
		curl -fsSL -o "$tmp/install.sh" "https://github.com/$repo/releases/latest/download/install.sh"
	fi
	;;
*)
	echo "centurion-update: unknown source in manifest.json: $source" >&2
	exit 1
	;;
esac
CENTURION_INSTALLER_REPO=$repo sh "$tmp/install.sh" --home "$home" "$@"
UPDATE
	chmod 755 "$u.tmp"
	mv -f "$u.tmp" "$u"
}

write_config() {
	mkdir -p "$home/data"
	[ -e "$home/config.toml" ] && return
	cat >"$home/config.toml" <<'CONFIG'
# Centurion configuration. The installer writes this file once and never
# overwrites it; edit it freely.

[daemon]
# How long an on-demand centuriond stays up with nothing to do
# (centurion-engine ADR-0026). Running work, armed timers and connected
# Explorer windows keep it up regardless.
idle_exit = "5m"
# The database every command and Explorer use by default, relative to this
# directory. The daemon's socket, lock and log sit beside it.
database = "data/centurion.db"

[explorer]
port = 4317
CONFIG
}

write_installed_manifest() {
	plat=$1
	out="$home/manifest.json.tmp"
	{
		printf '{\n'
		printf '  "format": %s,\n' "$FORMAT"
		printf '  "home": %s,\n' "$(json_string "$home")"
		printf '  "release": "%s",\n' "$release_name"
		printf '  "previous_release": "%s",\n' "$previous_release"
		printf '  "platform": "%s",\n' "$plat"
		printf '  "source": %s,\n' "$(json_string "$(source_name)")"
		printf '  "installed_at": "%s",\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
		printf '  "components": ['
		sep=""
		while read -r c v r t f s; do
			printf '%s\n    {"name": "%s", "version": "%s", "repo": "%s", "tag": "%s", "file": "%s", "sha256": "%s", "bin": [' \
				"$sep" "$c" "$v" "$r" "$t" "$f" "$s"
			bsep=""
			for p in "$home/current/$c/bin"/*; do
				[ -e "$p" ] || continue
				printf '%s"%s"' "$bsep" "$(basename "$p")"
				bsep=", "
			done
			printf ']}'
			sep=","
		done <"$tmp/assets"
		printf '\n  ]\n}\n'
	} >"$out"
	mv -f "$out" "$home/manifest.json"
}

installed_release() {
	[ -f "$home/manifest.json" ] || return 0
	sed -n 's/^  "release": "\(.*\)",$/\1/p' "$home/manifest.json"
}

startup_file() {
	case ${SHELL:-} in
	*/zsh) printf '%s\n' "${ZDOTDIR:-$HOME}/.zshrc" ;;
	*/bash) printf '%s\n' "$HOME/.bashrc" ;;
	*) printf '%s\n' "$HOME/.profile" ;;
	esac
}

path_line() {
	# The literal $PATH is meant for the startup file.
	# shellcheck disable=SC2016
	printf 'export PATH="%s/bin:$PATH"\n' "$home"
}

install() {
	plat=$(platform)
	fetch_manifest "$plat"
	before=$(installed_release)
	mkdir -p "$home/versions"
	stage_release
	link_release
	write_config
	write_installed_manifest "$plat"
	prune_releases
	if [ -z "$before" ]; then
		say "installed release $release_name for $plat in $home"
	elif [ "$before" = "$release_name" ]; then
		say "release $release_name was already installed; links and manifest refreshed"
	else
		say "moved from release $before to $release_name"
	fi
	case ":${PATH:-}:" in
	*":$home/bin:"*) ;;
	*)
		if [ "$modify_path" -eq 1 ]; then
			rc=$(startup_file)
			if ! grep -qsF "$(path_line)" "$rc"; then
				printf '\n# Added by the Centurion installer\n%s' "$(path_line)" >>"$rc"
				say "added $home/bin to PATH in $rc; open a new shell"
			fi
		else
			say "add $home/bin to your PATH, for example:"
			path_line >&2
		fi
		;;
	esac
}

check() {
	plat=$(platform)
	fetch_manifest "$plat"
	have=$(installed_release)
	if [ -z "$have" ]; then
		say "nothing is installed in $home; release $release_name is available"
	elif [ "$have" = "$release_name" ]; then
		say "release $have is installed and up to date"
	else
		say "release $release_name is available (installed: $have); run centurion-update"
	fi
}

uninstall() {
	[ -e "$home/manifest.json" ] || die "nothing is installed in $home"
	# Stop an on-demand daemon first, if this release's CLI can (ADR-0026).
	if [ -x "$home/bin/centurion" ]; then
		"$home/bin/centurion" serve stop >/dev/null 2>&1 || true
	fi
	for l in "$home/bin"/*; do
		[ -L "$l" ] || continue
		case $(readlink "$l") in ../current/*) rm -f "$l" ;; esac
	done
	rm -f "$home/bin/centurion-update"
	rmdir "$home/bin" 2>/dev/null || true
	rm -rf "$home/current" "$home/versions" "$home/manifest.json"
	say "removed the programs from $home; kept data/ and config.toml"
}

"$action"
