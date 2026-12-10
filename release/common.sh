# Shared helpers for the release scripts. Sourced, not run.
# shellcheck shell=sh
# The variables set here are used by the scripts that source this file.
# shellcheck disable=SC2034

RELEASE_DIR=$(cd "$(dirname "$0")" && pwd)
INSTALLER_ROOT=$(cd "$RELEASE_DIR/.." && pwd)

# Load the pins as shell variables.
while IFS='=' read -r key value; do
	case $key in
	'' | \#*) continue ;;
	*[!A-Z0-9_]*) continue ;;
	esac
	eval "$key=\$value"
done <"$RELEASE_DIR/versions.env"

say() { printf '%s: %s\n' "${0##*/}" "$*" >&2; }
die() { say "error: $*"; exit 1; }

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	else
		shasum -a 256 "$1" | awk '{print $1}'
	fi
}

# version_of TAG: v1.2.3 -> 1.2.3; anything else is refused.
version_of() {
	case $1 in
	v[0-9]*) v=${1#v} ;;
	*) die "a release tag looks like v1.2.3: $1" ;;
	esac
	case $v in *[!A-Za-z0-9._+-]*) die "bad tag: $1" ;; esac
	printf '%s\n' "$v"
}

check_platform() {
	case " $PLATFORMS " in
	*" $1 "*) ;;
	*) die "unknown platform $1 (known: $PLATFORMS)" ;;
	esac
}

# docker_platform PLATFORM: linux-arm64 -> linux/arm64, linux-x86_64 -> linux/amd64.
docker_platform() {
	case $1 in
	linux-arm64) printf 'linux/arm64\n' ;;
	linux-x86_64) printf 'linux/amd64\n' ;;
	*) die "$1 is not built in a container" ;;
	esac
}

toolchain_ref() {
	printf '%s:%s-%s\n' "$TOOLCHAIN_IMAGE" "$TOOLCHAIN_TAG" "$(docker_platform "$1" | cut -d/ -f2)"
}
