# Driving sshtui from scripts and AI agents

sshtui can be controlled from the command line the way tmux is: list panes,
send keys, read the screen, open hosts and split panes. Every command is
`sshtui <command>`; the names and flags follow tmux where tmux has them.

## Start an instance

```sh
sshtui start-server            # headless, in the background; prints the socket path
sshtui --control               # or: the normal TUI, also controllable (you watch what the agent does)
```

`start-server` accepts `--size WxH` (default 200x50), `--restore` and `--session NAME`.
Stop it with `sshtui kill-server`. If several instances run, the client refuses to guess:
pick one with `--socket PATH` or `SSHTUI_SOCKET` (see `sshtui list-instances`).

## Targets

`-t` takes `%ID` (stable pane id), `TAB` (number or name), or `TAB.PANE` (both 1-based,
as shown on screen). Without `-t`: the focused pane of the active tab. Flags go before
the other arguments, as in tmux; put `--` before text that starts with `-`
(`sshtui send-keys -l -- -rf`).

## Commands

| Command | What it does |
|---|---|
| `list-hosts` | saved hosts: name, user@addr:port, id |
| `new-tab [-n name] HOST` | open a host in a new tab; prints `%ID TAB.PANE` |
| `split-window [-t T] [-h\|-v] [HOST]` | split (`-h` left/right); default host: the same |
| `list-panes [-a]` | `%ID TAB.PANE host state cwd WxH [active] [idle] [fullscreen]` |
| `list-tabs`, `list-sessions` | tabs; saved layouts |
| `capture-pane [-t T] [-S -N\|-] [-e]` | screen text; `-S -100` adds 100 history lines, `-S -` all (up to 20000); `-e` keeps colors (screen only) |
| `send-keys [-t T] [-l] KEY...` | text, or key names: `Enter Escape Tab BSpace Space Up Down Left Right Home End PageUp PageDown F1..F12`, `C-c`, `M-x`, `S-Tab`; `-l` sends every word as text |
| `wait [-t T] [-p] [-r RE \| TEXT] [-T SEC] [-S ...]` | wait until the text/regex is on screen, or (`-p`) the shell is back at an empty prompt; exit 1 on timeout |
| `run [-t T] [-T SEC] COMMAND` | type a one-line command, wait for the prompt, print only its output |
| `select-pane`, `select-tab`, `rename-tab`, `kill-pane`, `kill-tab`, `reconnect` | as in tmux |
| `save-session NAME`, `load-session NAME` | layouts |

Add `--json` before the command for machine-readable output
(`sshtui --json list-panes`, `sshtui --json capture-pane`). Errors go to stderr with
exit status 1 (2 for usage errors).

## A typical agent loop

```sh
sshtui start-server
sshtui new-tab web-prod                 # %1  1.1
sshtui wait -t %1 -p -T 20              # connected, shell at its prompt
sshtui run -t %1 'df -h /'              # output of the command only
sshtui send-keys -t %1 'tail -f /var/log/syslog' Enter
sshtui wait -t %1 -r 'error|fail' -T 60
sshtui send-keys -t %1 C-c
sshtui capture-pane -t %1 -S -200       # last 200 lines of history + screen
sshtui kill-server
```

`wait -p` returns at once if the shell is already at its prompt. `run` refuses to start unless
it is, prints what appeared between the command line and the new prompt (long lines come back
wrapped at the pane width), and times out on commands that never return (use `send-keys` for those).

`run` and `wait -p` need a shell prompt that ends in `$`, `#`, `%`, `❯`, `➜`, `λ` or `»`
followed by a space. For full-screen programs (vim, htop, `list-panes` shows
`fullscreen`), use `send-keys` and `capture-pane`.

## Security

Anything that can open the socket can type into every connected shell, including
root shells, and read their screens. The socket lives in a private folder
(`$XDG_RUNTIME_DIR/sshtui`, or `/tmp/sshtui-UID`, mode 0700; socket 0600). Server and client
refuse a folder that is a symlink, belongs to another user or is not 0700, and on Linux the
client checks that the server runs as your user. Only your user can use it, but that is weaker than the TUI alone: the vault protects saved passwords
from other processes of your user, the control socket gives those processes your
sessions. This is why `--control` is off by default.

The control API never shows saved passwords or the sudo password. In the TUI, the status
bar tells when an agent sends keys, opens, splits or closes panes. While a dialog is open
on screen (a form, a confirmation, the sudo prompt), commands that act are refused with
"busy" and nothing is done; reading still works.

On Windows the socket is in your temp folder, which Windows keeps private to your user;
the owner and mode checks above are not done there.

Headless mode has no terminal to ask for sudo: hosts with a saved password need the
vault key, which `start-server` reads only if sudo needs no password at that moment
(run `sudo -v` first), and file actions that need sudo fail. Hosts with SSH keys just work.
