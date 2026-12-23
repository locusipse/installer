#!/bin/sh
# Install Centurion and its bundled tools into ~/.centurion.
#
#   curl -fsSL https://github.com/locusipse/installer/releases/latest/download/install.sh | sh
#
# This script is only a bootstrap: undoing a half-finished install is hard to
# get right and to test in shell, so a program does the installing. The
# script works out this machine's platform, downloads the installer program
# centurion-update-<platform> and SHA256SUMS from the installer release,
# refuses the program if its checksum does not match, and runs
# `centurion-update install` with the options it was given:
#
#   --home DIR       install here instead of $CENTURION_HOME or ~/.centurion
#   --release NAME   install this release instead of the latest
#   --from-dir DIR   read the program, release.txt and the archives from DIR
#   --modify-path    add the public command directory to PATH in the shell's startup file
#   --check          say whether a different release exists; change nothing
#   --uninstall      remove the installed programs and the share/ links; keep
#                    data/ and config.toml
#   -h, --help       print this help
#
# Pass options after `sh -s --` when piping. The program stays in
# DIR/bin/centurion-update and updates the installation from then on.
#
# POSIX sh only: it needs uname, sha256sum or shasum, and gh or curl.
set -eu

installer_repo=${CENTURION_INSTALLER_REPO:-locusipse/installer}
release=""
from_dir=""
home=${CENTURION_HOME:-${HOME}/.centurion}
uninstall=0
tmp=""

say() { printf 'centurion-install: %s\n' "$*" >&2; }
die() { say "error: $*"; exit 1; }

# shellcheck disable=SC2329 # run by the trap below
cleanup() { if [ -n "$tmp" ]; then rm -rf "$tmp"; fi; }
trap cleanup EXIT INT TERM

usage() {
	cat <<'USAGE'
Install Centurion and its bundled tools into ~/.centurion.

  install.sh [--home DIR] [--release NAME] [--from-dir DIR] [--modify-path]
  install.sh --check [--home DIR] [--release NAME] [--from-dir DIR]
  install.sh --uninstall [--home DIR]

It downloads the installer program, checks its checksum and runs
`centurion-update install` with these options. After installing, run
ctrn update for a unified release or DIR/bin/centurion-update for a legacy release.
USAGE
}

# Read the options this script needs; all of them go to the program.
n=$#
i=0
while [ "$i" -lt "$n" ]; do
	a=$1
	shift
	i=$((i + 1))
	case $a in
	--release | --from-dir | --home)
		[ "$i" -lt "$n" ] || die "$a needs a value"
		v=$1
		shift
		i=$((i + 1))
		case $a in
		--release) release=$v ;;
		--from-dir) from_dir=$v ;;
		--home) home=$v ;;
		esac
		set -- "$@" "$a" "$v"
		;;
	-h | --help)
		usage
		exit 0
		;;
	--uninstall)
		uninstall=1
		set -- "$@" "$a"
		;;
	*) set -- "$@" "$a" ;;
	esac
done

# Uninstalling needs no download: the installed program does it. An
# installation the shell installer made has a script there instead, and is
# uninstalled by a downloaded program.
installed=${home%/}/bin/centurion-update
if [ "$uninstall" -eq 1 ] && [ -x "$installed" ] &&
	! grep -qs '^# centurion-update, written by install.sh' "$installed"; then
	exec "$installed" "$@"
fi

case $release in
*[!A-Za-z0-9._+-]* | .*) die "bad release name: $release" ;;
esac

# The platform the program runs on: always this machine's.
platform() {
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

# fetch FILE: put one file of the installer release in $tmp.
fetch() {
	if [ -n "$from_dir" ]; then
		[ -f "$from_dir/$1" ] || die "$from_dir/$1 not found"
		cp "$from_dir/$1" "$tmp/$1"
	elif [ "$installer_repo" != locusipse/installer ] && have_gh; then
		if [ -n "$release" ]; then
			gh release download "v$release" -R "$installer_repo" -p "$1" -D "$tmp" --clobber ||
				die "could not download $1 from $installer_repo v$release"
		else
			gh release download -R "$installer_repo" -p "$1" -D "$tmp" --clobber ||
				die "could not download $1 from the latest $installer_repo release"
		fi
	elif command -v curl >/dev/null 2>&1; then
		if [ -n "$release" ]; then
			url="https://github.com/$installer_repo/releases/download/v$release/$1"
		else
			url="https://github.com/$installer_repo/releases/latest/download/$1"
		fi
		curl -fsSL -o "$tmp/$1" "$url" ||
			die "could not download $url (private repositories need 'gh auth login')"
	else
		die "install the GitHub CLI and run 'gh auth login', or install curl"
	fi
}

program=centurion-update-$(platform)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/centurion-install.XXXXXX")
fetch SHA256SUMS
fetch "$program"
want=$(awk -v f="$program" '$2 == f || $2 == "*" f { print $1; exit }' "$tmp/SHA256SUMS")
[ -n "$want" ] || die "SHA256SUMS lists no $program; refusing to run it"
got=$(sha256 "$tmp/$program")
[ "$got" = "$want" ] || die "checksum mismatch for $program: expected $want, got $got"
chmod 755 "$tmp/$program"

status=0
"$tmp/$program" install "$@" || status=$?
exit "$status"
