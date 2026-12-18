# sshtui

A tmux-like SSH connection manager for the terminal, written in Go: tabs, split panes that behave like
windows, saved hosts with encrypted passwords, and sessions that remember their layout.
Español: [README.es.md](README.es.md).

![Workspace with three panes and two tabs](docs/screenshots/workspace.png)

## Install

* Arch Linux (AUR): `yay -S sshtui` (or `paru -S sshtui`).
* Linux, macOS, Windows: download the archive for your system from
  [Releases](https://github.com/STR4NG3R/sshtui/releases), extract it and run `sshtui`
  (`sshtui.exe` on Windows). `checksums.txt` has the SHA-256 of every archive.

## Build and run

You need a Go toolchain matching `go.mod` (Go 1.27.5 or newer). Nothing else is required to build.

```sh
cd ~/sshtui
make build          # produces ./sshtui   (same as: go build -o sshtui .)
./sshtui            # opens the host manager
```

Other targets:

```sh
./demo.sh           # try it safely: local fake SSH server, sample hosts, temporary config
make test           # go test -race ./...  (includes an in-process SSH server)
make dist           # cross-compile into dist/: linux and macOS (amd64/arm64), windows
```

Flags: `--lang en|es`, `--restore` (reopen the last session), `--session NAME`, `--version`.

The demo does not touch your real config or `~/.ssh`. Its "servers" are bash shells on your machine running
in a temporary sandbox directory, with a few fake commands (`deploy`, `psql`, `status`, `logs/access.log`).
The screenshots below come from it; `docs/screenshots.sh` regenerates them (needs tmux and Pillow).

## Features

### Host manager

![Host manager](docs/screenshots/hosts.png)

Add, edit and delete hosts with `a`, `e` and `d`; `Enter` opens the host in a new tab. A host has a name,
address, port, user, and optionally a password and/or a private key path. The SSH client is native Go, so you
do not need `ssh` or `sshpass`. Authentication tries the given key, the default keys in `~/.ssh`, then the
saved password (also used for keyboard-interactive prompts and as the key passphrase).

### Tabs and split panes

The first screenshot shows tab "production" with three panes and tab "staging" in the tab bar.

* Split left | right (`Ctrl+B %`) or top / bottom (`Ctrl+B "`), or with the buttons at the bottom left.
  When splitting you pick the host for the new pane; the first entry is "same host as the current pane".
* Each pane has a title bar like a window: a status dot (connected, connecting, dead), the host name, and
  three buttons: `✥` move, `□` zoom, `✕` close.
* Drag a divider (the `│` line, or the title bar of the lower pane) to resize; `Ctrl+B Ctrl+arrows` also works.
* Click a pane or a tab to focus it. The mouse wheel scrolls the pane history.
* A dead connection shows the reason; press `r` to reconnect.

### Moving panes

![Dragging a pane onto another one](docs/screenshots/move.png)

Press `✥` and drag onto another pane: the source turns orange, the target green, and on release they swap
places. Connections keep running. From the keyboard: `Ctrl+B {` and `Ctrl+B }`.

### Copy, paste and the right-click menu

![Right-click menu over a selection](docs/screenshots/menu.png)

* Drag to select text in any pane; it is copied when you release the button. Double click selects a word,
  triple click a line.
* Right click opens the menu: copy selection, copy the visible screen, paste, copy mode, split, zoom, close,
  reconnect, vault, easy mode, new tab, save session, hosts. Keyboard: `Ctrl+B .`.
* Middle click or `Ctrl+B ]` pastes.
* The system clipboard is used (macOS, Windows, and Linux with `xclip`, `xsel` or `wl-clipboard`). Without one,
  or when sshtui itself runs over SSH, it also sends OSC 52, which most terminals support.
* If the remote program uses the mouse (vim with `mouse=a`, tmux, htop, mc), clicks, drags and wheel go to it.
  Hold Shift to select locally instead.

### Vim-like modes

![Copy mode with a visual selection](docs/screenshots/copymode.png)

The current mode is shown at the bottom right.

| Mode | How to enter | Keys |
|---|---|---|
| INSERT | default | everything goes to the remote, including Esc |
| NORMAL | `Ctrl+Space` or `Ctrl+B m` | `h j k l` focus, `H J K L` resize, `v` / `s` split, `c` new tab, `n p 1-9` tabs, `<` `>` move pane, `x` close, `z` zoom, `y` copy mode, `P` paste, `w` save session, `o` load session, `u` vault, `Space` menu. `i`, `Enter` or `Esc` return to INSERT |
| COPY / VISUAL | `Ctrl+B [` or `y` in NORMAL | `h j k l w b 0 ^ $ g G`, `Ctrl+u/d`, `v` select, `V` select lines, `y` copy (copies the line if nothing is selected), `q` exit |

### Easy mode

The single bottom line (on by default, `Ctrl+B e` hides the buttons) has `| Split`, `─ Split`, `+ Tab`,
status messages, the vault button and `(x) Close session`. Closing the session ends all connections after a
confirmation and keeps the layout as "last session".

### Sessions

![Saved sessions](docs/screenshots/sessions.png)

`Ctrl+B s` saves the current tabs, splits, sizes, focus and the host of each pane under a name. The layout is
also saved automatically as "Last session" whenever it changes and on `Ctrl+B d` (detach). Load one with
`Ctrl+B l`, from the sessions list (`s` in the host manager), or at start with `--restore` / `--session NAME`.
Sessions never contain passwords.

### Languages

![Help in Spanish](docs/screenshots/help-es.png)

English (default) and Spanish. Use `--lang es`, press `L`, or set `LANG`; the choice is remembered.
`Ctrl+B ?` shows the help as a scrollable list.

### Password vault

* Passwords are stored encrypted (AES-256-GCM) in `hosts.json` (mode 0600).
* Linux/macOS: the key is a root-owned file, `/etc/sshtui/<uid>.key`, read through `sudo` when you save a host
  password, connect to a host that has one, or load a session. You are asked once per run and the key stays
  in memory only. If you lose that file the stored passwords cannot be recovered.
* Windows has no sudo, so a master password (scrypt) is used, created on first use.
* The vault button (or `Ctrl+B k`) locks the vault again: the key is wiped from memory and the sudo timestamp
  is cleared (`sudo -k`). Open connections keep running.
* This protects against other processes of your user reading the files, not against root.

### Host keys

Host keys are checked against `~/.ssh/known_hosts`. Unknown hosts are added on first connection
(trust on first use); a changed key is rejected. sshtui asks the server for the key types already recorded,
so a host known only by its Ed25519 key is not reported as changed when it also has an ECDSA key.

## Keys (prefix Ctrl+B)

| Key | Action |
|---|---|
| `c` / `n` / `p` / `1-9` | new tab / next / previous / go to |
| `,` / `&` | rename / close tab |
| `%` or `\|` | split left \| right |
| `"` or `-` | split top / bottom |
| arrows, `o` | move focus / next pane |
| `{` / `}` | move pane to previous / next position |
| Ctrl+arrows or Alt+arrows | resize |
| `z` / `x` / `r` | zoom / close pane / reconnect |
| `[` / `]` / `.` | copy mode / paste / context menu |
| `m` / `e` / `k` | NORMAL mode / easy mode / lock or unlock vault |
| `s` / `l` / `h` | save session / load session / hosts |
| `L` / `d` / `?` | language / detach and quit (saves) / help |
| `Ctrl+B` | (twice) send Ctrl+B to the remote |

## What the project contains

| Path | Purpose |
|---|---|
| `main.go` | Flags, language selection, starts the TUI |
| `model.go`, `handlers.go`, `views.go` | Bubble Tea model: tabs, modes, host manager, forms, rendering |
| `pane.go` | One SSH connection and virtual terminal (x/vt) per pane, host-key check, rendering |
| `layout.go` | Split tree (left/right, top/bottom), resizing, focus navigation |
| `mouse.go`, `menu.go` | Mouse handling, selection, right-click menu, forwarding clicks to remote apps |
| `easy.go` | Easy-mode footer buttons, closing the session, vault lock |
| `selection.go`, `clip.go` | Vim-like copy mode, clipboard (system, OSC 52, internal buffer) |
| `keys.go` | Keyboard to terminal-sequence translation |
| `store.go` | Hosts, sessions and config as JSON files |
| `vault*.go` | Password encryption, unlock via sudo (Unix) or master password (Windows) |
| `i18n.go` | English and Spanish texts |
| `cmd/demoserver`, `demo/`, `demo.sh` | Demo SSH server, sample hosts, session and sandbox |
| `docs/` | Screenshots and the script that generates them |
| `.github/workflows/` | CI (tests on Linux, macOS, Windows) and release (binaries, GitHub release, AUR) |
| `packaging/aur/PKGBUILD` | AUR package template, filled in by the release workflow |
| `*_test.go` | Unit and integration tests |

## Files

Config directory (override with `SSHTUI_HOME`): `~/.config/sshtui/` (Linux),
`~/Library/Application Support/sshtui/` (macOS), `%AppData%\sshtui\` (Windows).
It holds `config.json`, `hosts.json` and `sessions.json`.

Troubleshooting the mouse: `SSHTUI_DEBUG_MOUSE=/tmp/mouse.log ./sshtui` logs every mouse event.

## Releasing

Push a tag and the `release` workflow does the rest:

```sh
git tag v0.1.0
git push origin v0.1.0
```

It runs the tests, builds `linux`, `darwin` and `windows` binaries for amd64 and arm64, publishes them with
`checksums.txt` as a GitHub release, then updates the AUR package `sshtui` (it builds the package with
`makepkg` in an Arch container first). The AUR step needs the repository secret `AUR_SSH_PRIVATE_KEY`
(the private key registered in your AUR account); without it the step is skipped.
