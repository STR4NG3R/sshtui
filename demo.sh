#!/bin/sh
# Demo: local fake SSH server + temporary config. Does not touch your real
# config or ~/.ssh. The demo "servers" are bash shells on this machine running
# in a temporary sandbox directory.
set -e
cd "$(dirname "$0")"
D=$(mktemp -d)
cp demo/hosts.json demo/sessions.json "$D"/
cp -r demo/sandbox "$D/sandbox"
go build -o "$D/sshtui" . && go build -o "$D/demoserver" ./cmd/demoserver
"$D/demoserver" -dir "$D/sandbox" & SRV=$!
trap 'kill $SRV 2>/dev/null; rm -rf "$D"' EXIT INT TERM
sleep 1
echo "Tip: try 'deploy', 'psql', 'status' or 'tail logs/access.log' in a pane."
SSHTUI_HOME="$D" HOME="$D" "$D/sshtui" "$@"
