#!/bin/sh
# centurion-explorer: start Centurion Explorer with the Node.js runtime that
# ships beside it. Installed by build-explorer.sh as bin/centurion-explorer.
#
# Settings, each exported only when its environment variable is not already
# set (the home is $CENTURION_HOME, else ~/.centurion; installer spec, "The
# Explorer launcher"):
#   PORT                         [explorer] port in config.toml, else 4317
#   EXPLORER_CENTURION_DATABASE  [daemon] database made absolute against the
#                                home, else <home>/data/centurion.db
#   EXPLORER_SOCKET              that database's path plus .sock
#   EXPLORER_DAEMON_COMMAND      <home>/bin/centuriond
#   EXPLORER_DAEMON_IDLE_EXIT    [daemon] idle_exit, else 5m
set -eu

self=$0
while [ -L "$self" ]; do
	link=$(readlink "$self")
	case $link in
	/*) self=$link ;;
	*) self=$(dirname "$self")/$link ;;
	esac
done
root=$(cd "$(dirname "$self")/.." && pwd)
home=${CENTURION_HOME:-$HOME/.centurion}

# config SECTION KEY prints the value of KEY in [SECTION] of config.toml:
# a quoted string without its quotes, or a bare value without its comment.
config() {
	awk -v want_section="$1" -v want_key="$2" '
		/^[[:space:]]*\[/ { section = $0; sub(/#.*$/, "", section); gsub(/[[:space:]\[\]]/, "", section); next }
		section == want_section {
			line = $0
			sub(/^[[:space:]]+/, "", line)
			n = length(want_key)
			if (substr(line, 1, n) != want_key) next
			rest = substr(line, n + 1)
			if (rest !~ /^[[:space:]]*=/) next
			sub(/^[[:space:]]*=[[:space:]]*/, "", rest)
			if (substr(rest, 1, 1) == "\"") {
				rest = substr(rest, 2)
				sub(/".*$/, "", rest)
			} else {
				sub(/[[:space:]]*#.*$/, "", rest)
				sub(/[[:space:]]+$/, "", rest)
			}
			print rest
			exit
		}
	' "$home/config.toml" 2>/dev/null || true
}

if [ -z "${PORT:-}" ]; then
	PORT=$(config explorer port | tr -cd '0-9')
	PORT=${PORT:-4317}
fi
if [ -z "${EXPLORER_CENTURION_DATABASE:-}" ]; then
	database=$(config daemon database)
	case $database in
	"") database=$home/data/centurion.db ;;
	/*) ;;
	*) database=$home/$database ;;
	esac
	EXPLORER_CENTURION_DATABASE=$database
fi
if [ -z "${EXPLORER_SOCKET:-}" ]; then
	EXPLORER_SOCKET=$EXPLORER_CENTURION_DATABASE.sock
fi
EXPLORER_DAEMON_COMMAND=${EXPLORER_DAEMON_COMMAND:-$home/bin/centuriond}
if [ -z "${EXPLORER_DAEMON_IDLE_EXIT:-}" ]; then
	EXPLORER_DAEMON_IDLE_EXIT=$(config daemon idle_exit)
	EXPLORER_DAEMON_IDLE_EXIT=${EXPLORER_DAEMON_IDLE_EXIT:-5m}
fi
export PORT EXPLORER_CENTURION_DATABASE EXPLORER_SOCKET EXPLORER_DAEMON_COMMAND \
	EXPLORER_DAEMON_IDLE_EXIT

exec "$root/node/bin/node" "$root/app/dist/server.js" "$@"
