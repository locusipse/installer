#!/bin/sh
# centurion-explorer: start Centurion Explorer with the Node.js runtime that
# ships beside it. Installed by build-explorer.sh as bin/centurion-explorer.
#
# Defaults, each overridable by its environment variable:
#   EXPLORER_SOCKET  $CENTURION_HOME/data/centurion.db.sock
#   PORT             [explorer] port in $CENTURION_HOME/config.toml, else 4317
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

if [ -z "${PORT:-}" ]; then
	PORT=$(awk '
		/^[[:space:]]*\[/ { section = $0; gsub(/[[:space:]\[\]]/, "", section); next }
		section == "explorer" && $1 == "port" { gsub(/[^0-9]/, "", $3); print $3; exit }
	' "$home/config.toml" 2>/dev/null || true)
	PORT=${PORT:-4317}
fi
EXPLORER_SOCKET=${EXPLORER_SOCKET:-$home/data/centurion.db.sock}
export PORT EXPLORER_SOCKET

exec "$root/node/bin/node" "$root/app/dist/server.js" "$@"
