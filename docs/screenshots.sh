#!/bin/sh
# Regenerates docs/screenshots/*.png from the demo (needs tmux, python3-pillow).
set -e
cd "$(dirname "$0")/.."
OUT=docs/screenshots
COLS=120 ROWS=32
D=$(mktemp -d)
cp demo/hosts.json demo/sessions.json "$D"/
cp -r demo/sandbox "$D/sandbox"
go build -o "$D/sshtui" . && go build -o "$D/demoserver" ./cmd/demoserver
"$D/demoserver" -dir "$D/sandbox" & SRV=$!
S=sshtui-shots
SOCK="$D/tmux.sock"
T() { tmux -S "$SOCK" "$@"; }
trap '[ -n "$KEEP" ] && cp "$D"/*.ansi "$KEEP"/; T kill-server 2>/dev/null; kill $SRV 2>/dev/null; rm -rf "$D"' EXIT INT TERM
sleep 1

K() { T send-keys -t $S "$@"; }
mouse() { T send-keys -t $S -l "$(printf '\033[<%s;%s;%s%s' "$1" "$2" "$3" "$4")"; }
shot() { sleep "${2:-0.8}"; T capture-pane -e -N -p -t $S > "$D/$1.ansi"; python3 docs/ansi2png.py "$D/$1.ansi" "$OUT/$1.png" $COLS $ROWS; echo "  $OUT/$1.png"; }
run() { K "$1" Enter; sleep 0.4; }   # type a command in the focused pane
fresh() { K C-l; sleep 0.2; }

start() {
	T kill-server 2>/dev/null || true
	T -f /dev/null new-session -d -s $S -x $COLS -y $ROWS \
		"SSHTUI_NOCLIP=1 SSHTUI_HOME=$D HOME=$D $D/sshtui --lang $1"
	T set -t $S status off
	sleep 1
}

mkdir -p $OUT
echo "Capturing:"
start en
shot hosts

# Tab 1: web-prod | (db-primary / logs)
K Enter; sleep 1.5; fresh; run deploy
K C-b %; sleep .3; K Down Enter; sleep 1.5; fresh; run psql
K C-b '"'; sleep .3; K Down Down Down Enter; sleep 1.5; fresh; run 'tail -n 8 logs/access.log'
K C-b ,; K C-u; K "production" Enter
# Tab 2: staging
K C-b c; sleep .3; K Down Down Down Enter; sleep 1.5; fresh; run status
K C-b ,; K C-u; K "staging" Enter
K C-b 1; sleep .3
shot workspace

# Mouse selection + right-click menu on the left pane
mouse 0 4 5 M; mouse 32 30 6 M; mouse 0 30 6 m; sleep .3
mouse 2 34 9 M; mouse 2 34 9 m
shot menu
K Escape

# Moving a pane: drag the ✥ of the left pane onto the bottom-right pane
LEFTW=$(( (COLS - 1) / 2 ))
mouse 0 $((LEFTW - 7)) 2 M; mouse 32 90 24 M
shot move 0.5
mouse 0 90 24 m; sleep .3

# Copy mode with a visual selection
K C-b '['; K k k k 0 v j j '$'
shot copymode
K Escape

# Help, in Spanish
K C-b L; sleep .3; K C-b '?'
shot help-es
K q; K C-b L

# Sessions list
K C-b l
shot sessions
K Escape

# Files: hover over a name after ls, the file menu, and the delete warning
K C-b c; sleep .3; K Enter; sleep 1.5; fresh; run 'cd config && ls -l'
K C-b ,; K C-u; K "files" Enter
mouse 35 50 6 M; sleep .3; mouse 35 52 6 M
shot hover
mouse 2 52 6 M; mouse 2 52 6 m
shot filemenu
K Down Down Down Down Down Enter   # "Delete file or folder..."
shot delete 1.2
K n
echo done
