#!/bin/sh
# doctor.sh [CENTURION_TAG] [EXPLORER_TAG] [FORMA_TAG] [FORMA_EXPLORER_TAG]
#
# Check that this machine can build and publish a release, without building
# anything: the macOS toolchain, Docker and the Linux toolchain images, disk,
# GitHub access, and the tags if given. Prints one line per check (PASS,
# WARN or FAIL, then what to do) and exits 1 if any check fails.
set -eu
# shellcheck source=common.sh
. "$(dirname "$0")/common.sh"

fails=0
pass() { printf 'PASS  %-22s %s\n' "$1" "$2"; }
warn() { printf 'WARN  %-22s %s\n' "$1" "$2"; }
fail() { printf 'FAIL  %-22s %s\n' "$1" "$2"; fails=$((fails + 1)); }
have() { command -v "$1" >/dev/null 2>&1; }

# The host: darwin-arm64 is built natively.
if [ "$(uname -s)-$(uname -m)" = Darwin-arm64 ]; then
	pass host "macOS on Apple silicon"
else
	fail host "darwin-arm64 is built natively; run this on an Apple silicon Mac"
fi

want_go=$(awk '$1 == "toolchain" { sub(/^go/, "", $2); print $2 }' "$INSTALLER_ROOT/go.mod")
if have go; then
	# go.mod's toolchain line makes go fetch the pinned compiler if needed.
	pass go "$(go version | awk '{ print $3 }'); go.mod pins go$want_go"
else
	fail go "not installed (brew install go); go.mod pins go$want_go"
fi

if have cmake; then
	v=$(cmake --version | awk 'NR == 1 { print $3 }')
	if printf '%s\n%s\n' "$HOST_CMAKE_MIN" "$v" | sort -V -C; then
		pass cmake "$v"
	else
		fail cmake "$v is older than $HOST_CMAKE_MIN (brew upgrade cmake)"
	fi
else
	fail cmake "not installed (brew install cmake)"
fi

if have brew && [ -x "$(brew --prefix llvm 2>/dev/null)/bin/clang++" ]; then
	v=$("$(brew --prefix llvm)/bin/clang++" --version | awk 'NR == 1 { for (i = 1; i <= NF; i++) if ($i ~ /^[0-9]+\./) { print $i; exit } }')
	case $v in
	"$HOST_LLVM_MAJOR".*) pass llvm "Homebrew LLVM $v" ;;
	*) fail llvm "Homebrew LLVM $v; need major $HOST_LLVM_MAJOR" ;;
	esac
else
	fail llvm "Homebrew LLVM not found (brew install llvm)"
fi

for tool in ninja otool install_name_tool codesign strip git curl tar; do
	if have "$tool"; then pass "$tool" "$(command -v "$tool")"; else fail "$tool" "not installed"; fi
done

if have zig && [ "$(zig version)" = "$ZIG_VERSION" ]; then
	pass zig "$ZIG_VERSION (libghostty-vt for the macOS session library)"
else
	fail zig "need exactly $ZIG_VERSION, found $(zig version 2>/dev/null || echo none)"
fi

if have node && have npm; then
	v=$(node --version | sed 's/^v//')
	case ${v%%.*} in
	2[2-9] | [3-9][0-9]) pass node "$v builds Explorer; it ships with Node.js $NODE_VERSION" ;;
	*) fail node "$v; Explorer builds with Node.js 22 or later" ;;
	esac
else
	fail node "node and npm are needed to build Explorer"
fi

# Docker, for the Linux platforms.
if have docker && docker info >/dev/null 2>&1; then
	pass docker "$(docker info --format '{{.ServerVersion}} on {{.Architecture}}')"
	mem=$(docker info --format '{{.MemTotal}}')
	gb=$((mem / 1073741824))
	if [ "$gb" -ge "$MIN_DOCKER_MEMORY_GB" ]; then
		pass docker-memory "${gb} GB"
	else
		warn docker-memory "${gb} GB; C++ module builds want ${MIN_DOCKER_MEMORY_GB} GB or JOBS=2"
	fi
	if docker buildx version >/dev/null 2>&1; then
		pass buildx "$(docker buildx version | awk '{ print $2 }')"
	else
		fail buildx "docker buildx is needed for make toolchain-image"
	fi
	for p in $PLATFORMS; do
		case $p in linux-*) ;; *) continue ;; esac
		ref=$(toolchain_ref "$p")
		if docker image inspect "$ref" >/dev/null 2>&1; then
			pass "image $p" "$ref"
		else
			warn "image $p" "$ref is not built yet (make toolchain-image)"
		fi
	done
	warn rosetta "linux-x86_64 runs under emulation: check Docker Desktop > Settings > General > 'Use Rosetta'"
else
	fail docker "Docker is not running (start Docker Desktop)"
fi

# Disk, where the build tree goes.
mkdir -p "$INSTALLER_ROOT/build"
free_kb=$(df -Pk "$INSTALLER_ROOT/build" | awk 'NR == 2 { print $4 }')
free_gb=$((free_kb / 1048576))
if [ "$free_gb" -ge "$MIN_FREE_DISK_GB" ]; then
	pass disk "${free_gb} GB free"
else
	warn disk "${free_gb} GB free; a full release wants about ${MIN_FREE_DISK_GB} GB"
fi

# GitHub.
if have gh && gh auth status >/dev/null 2>&1; then
	pass gh "signed in"
	for repo in "$CENTURION_REPO" "$EXPLORER_REPO" "$FORMA_REPO" "$FORMA_EXPLORER_REPO" "$INSTALLER_REPO"; do
		if gh api "repos/$repo" --jq .permissions.push 2>/dev/null | grep -qx true; then
			pass "access $repo" "can publish releases"
		else
			fail "access $repo" "this account cannot push to $repo"
		fi
	done
else
	fail gh "install the GitHub CLI and run 'gh auth login'"
fi
base=${GIT_BASE:-git@github.com:}
if git ls-remote "$base$CENTURION_REPO.git" HEAD >/dev/null 2>&1; then
	pass git-clone "$base works for cloning"
else
	fail git-clone "cannot reach $base$CENTURION_REPO.git (set GIT_BASE=https://github.com/ to use HTTPS)"
fi

# Tags, when asked about.
check_tag() {
	if [ -z "$2" ]; then
		return
	fi
	if git ls-remote --exit-code "$base$1.git" "refs/tags/$2" >/dev/null 2>&1; then
		pass "tag $1" "$2 is pushed"
	else
		fail "tag $1" "$2 is not pushed"
	fi
}
check_tag "$CENTURION_REPO" "${1:-}"
check_tag "$EXPLORER_REPO" "${2:-}"
check_tag "$FORMA_REPO" "${3:-}"
check_tag "$FORMA_EXPLORER_REPO" "${4:-}"

if [ "$fails" -gt 0 ]; then
	printf '%s check(s) failed\n' "$fails"
	exit 1
fi
printf 'ready to build a release\n'
