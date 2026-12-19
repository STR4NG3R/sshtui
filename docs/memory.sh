#!/bin/sh
# Measures the memory of sshtui with the demo server (needs tmux, Linux).
# Prints RSS and PSS at a few stages; used for the numbers in the README.
# Extra flags for sshtui: SSHTUI_ARGS="--scrollback 1000" docs/memory.sh
set -e
cd "$(dirname "$0")/.."
COLS=${COLS:-200} ROWS=${ROWS:-50}
D=$(mktemp -d)
cp demo/hosts.json demo/sessions.json "$D"/
cp -r demo/sandbox "$D/sandbox"
go build -o "$D/sshtui" . && go build -o "$D/demoserver" ./cmd/demoserver
"$D/demoserver" -dir "$D/sandbox" & SRV=$!
S=sshtui-mem
SOCK="$D/tmux.sock"
T() { tmux -S "$SOCK" "$@"; }
trap 'T kill-server 2>/dev/null; kill $SRV 2>/dev/null; rm -rf "$D"' EXIT INT TERM
sleep 1
K() { T send-keys -t $S "$@"; }
run() { K "$1" Enter; sleep 0.5; }

T -f /dev/null new-session -d -s $S -x $COLS -y $ROWS \
	"SSHTUI_NOCLIP=1 SSHTUI_HOME=$D HOME=$D exec $D/sshtui --lang en $SSHTUI_ARGS"
T set -t $S status off
sleep 1.5
PID=$(pgrep -f "^$D/sshtui" | head -1)
mem() {
	sleep "${2:-2}"
	rss=$(awk '/^VmRSS/ {print $2}' /proc/$PID/status)
	pss=$(awk '/^Pss:/ {print $2}' /proc/$PID/smaps_rollup)
	awk -v n="$1" -v r="$rss" -v p="$pss" 'BEGIN { printf "%-44s RSS %6.1f MiB   PSS %6.1f MiB\n", n, r/1024, p/1024 }'
}

echo "sshtui memory, terminal ${COLS}x${ROWS} $SSHTUI_ARGS:"
mem "host manager, no connections"
K Enter; sleep 1.5
mem "1 pane connected"
K C-b %; sleep .3; K Down Enter; sleep 1.5
K C-b '"'; sleep .3; K Down Down Enter; sleep 1.5
K C-b c; sleep .3; K Down Down Down Enter; sleep 1.5
mem "4 panes in 2 tabs"
for i in 1 2 3 4; do
	K C-b o 2>/dev/null; run 'seq -f "line %g of filler output for the scrollback buffer" 1 6000'
done
K C-b 1; sleep .3
for i in 1 2 3; do run 'seq -f "line %g of filler output for the scrollback buffer" 1 6000'; K C-b o; done
mem "4 panes, scrollback full" 4
run 'ls -l config'
mem "after a file listing (hover cache)"
