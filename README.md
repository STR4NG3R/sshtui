# sshtui

A tmux-like SSH connection manager for the terminal, written in Go: tabs, split panes that behave like
windows, saved hosts with encrypted passwords, and sessions that remember their layout.
Español: [README.es.md](README.es.md).

![Workspace with three panes and two tabs](docs/screenshots/workspace.png)

## Install

### Linux and macOS (script)

```sh
curl -fsSL https://raw.githubusercontent.com/STR4NG3R/sshtui/main/install.sh | sh
```

The script detects your OS and CPU (amd64 or arm64), downloads the latest release, verifies it against
`checksums.txt` and installs `sshtui` to `/usr/local/bin` (asking for sudo if needed). Options:

```sh
# a specific version, into a directory that needs no sudo
curl -fsSL https://raw.githubusercontent.com/STR4NG3R/sshtui/main/install.sh \
  | SSHTUI_VERSION=0.1.0 SSHTUI_INSTALL_DIR=~/.local/bin sh
```

If you prefer to read the script first: `curl -fsSLO https://raw.githubusercontent.com/STR4NG3R/sshtui/main/install.sh`,
check it, then run `sh install.sh`.

### Arch Linux (pacman package)

The package is not in the AUR yet, but you can build it with the PKGBUILD from this repository so pacman
manages it:

```sh
git clone https://github.com/STR4NG3R/sshtui.git
cd sshtui/packaging/aur
sed -i 's/^pkgver=.*/pkgver=0.1.0/' PKGBUILD   # the release you want
updpkgsums                                     # from pacman-contrib
makepkg -si                                    # builds, runs the tests, installs
```

Uninstall with `sudo pacman -R sshtui`. For a new version, change `pkgver` and run `updpkgsums && makepkg -si` again.

### Windows, or manual download

Download the archive for your system from [Releases](https://github.com/STR4NG3R/sshtui/releases)
(`.zip` for Windows, `.tar.gz` otherwise), extract it and run `sshtui` (`sshtui.exe` on Windows).
`checksums.txt` has the SHA-256 of every archive.

### Optional: clipboard on Linux

Copy and paste to the system clipboard need `wl-clipboard` (Wayland) or `xclip` / `xsel` (X11).
Without them sshtui falls back to OSC 52 and an internal buffer.

Your hosts and sessions live in `~/.config/sshtui`; installing or removing sshtui does not touch them.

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

Flags: `--lang en|es`, `--restore` (reopen the last session), `--session NAME`, `--scrollback N` (lines of
history per pane, 100-100000, default 5000; remembered), `--control` (allow `sshtui send-keys` and the other
control commands), `--headless` and `--size WxH`, `--version`. `sshtui help` lists the control commands.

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

### Files: copy, cut, paste, delete, edit

![Hovering a file name after ls](docs/screenshots/hover.png)

After an `ls`, move the mouse over a name: files and folders of the shell's folder are underlined (names with
spaces too, quoted or not) and the status bar says what you can do. Double click a folder to `cd` into it.
Right click a name for the file actions:

![File actions in the right-click menu](docs/screenshots/filemenu.png)

* **Copy** / **Cut** a file or folder, then right click in any pane, on the same or another host, and choose
  **Paste** / **Move**. Moving on the same server is a rename; between servers it copies and removes the original
  only after the copy succeeded. Moving always asks first.
* **Delete** asks first and says what will be removed (for a folder, how many files and bytes). Symlinks are
  removed, never followed. `/`, top-level folders such as `/etc` and your home folder are refused.

![Delete warning](docs/screenshots/delete.png)

A selection also works instead of the name under the mouse. Files are streamed
through SFTP over your sshtui connections, into the folder of that pane. An existing file is never replaced:
the copy is named `name (1).ext`. Folders are copied with everything inside (symlinks are skipped); the status bar shows how many files and bytes will be transferred.

sshtui learns the folder of the shell from OSC 7, or from a bash prompt like `user@host:~/dir$`. When the prompt
does not show the full folder (for example the default zsh prompt on macOS, `vh@mac ~ %`), sshtui types a one-line
bash/zsh snippet at the empty prompt the first time you hover a pane. The snippet adds to `PROMPT_COMMAND` /
`precmd_functions` without replacing them, starts with a space to stay out of the history, and erases itself from the
screen. "Track current folder" in the menu does the same by hand. The paste entry shows the target folder.
The server needs the SFTP subsystem.

"Copy file or folder under cursor" also puts a local copy in your system clipboard as a file, so you can paste
it in Thunar, Nautilus, Dolphin or Finder. The other way works too: copy files in your file manager, right click in
a pane and choose "Paste … into …" to upload them to that folder. Local copies are kept in the user cache folder
(`~/.cache/sshtui/clipboard`, only the latest one). Copying a folder downloads all of it first. On Linux this needs `wl-clipboard` (Wayland) or `xclip` (X11).

Two more entries in the same menu: "Copy file contents to clipboard" (text files up to 1 MiB, to your local
clipboard) and "Edit file with local editor". The latter downloads the file to a private temp folder, opens
`$VISUAL` / `$EDITOR`, and uploads it if you changed it. It asks before overwriting when the file changed on the
server meanwhile, uploads through a temporary file and rename, and keeps the mode and owner. If the upload fails,
your edited copy is kept and its path is shown. Files up to 5 MiB.

**Files of root.** When an action fails with "permission denied" (editing `/etc/hosts`, pasting into `/etc`, deleting
or moving there), sshtui asks for the password of the remote user and repeats it with `sudo`. The password is kept in
memory for that pane until it disconnects, never saved, and only sent to sudo's stdin. File data never goes
through sudo's stdin: sshtui stages it with SFTP in a private folder in your remote home (`~/.sshtui-stage`), and
root only copies or moves it. Edited files are rewritten in place, so their owner and mode stay; pasted files get the
owner of the target folder. The user must be allowed to use sudo on that server.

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
  With the control socket on (`--control`, `start-server`), those processes can use your open sessions.

### Host keys

Host keys are checked against `~/.ssh/known_hosts`. Unknown hosts are added on first connection
(trust on first use); a changed key is rejected. sshtui asks the server for the key types already recorded,
so a host known only by its Ed25519 key is not reported as changed when it also has an ECDSA key.

### Control from scripts and AI agents

sshtui can be driven like tmux: `sshtui list-panes`, `send-keys`, `capture-pane`, `new-tab`,
`split-window`, plus `wait` (for a text or for the prompt) and `run` (type a command and print only
its output). Start a headless instance with `sshtui start-server`, or the TUI with `sshtui --control`
to watch what the agent does.

```sh
sshtui start-server
sshtui new-tab web-prod && sshtui wait -p -T 20
sshtui run 'df -h /'
sshtui send-keys 'htop' Enter && sshtui capture-pane
```

Control is off by default: whoever opens the socket can type into all your sessions. See
[docs/agents.md](docs/agents.md) for all commands, targets and the security notes.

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
| `files.go`, `transfer.go`, `ops.go`, `hover.go`, `shell.go`, `sudo.go`, `clipfiles.go`, `edit.go` | File copy/cut/paste/delete over SFTP, hover, folder tracking and double click, sudo, system clipboard files, local editor |
| `ctl.go`, `ctlclient.go`, `ctlkeys.go` | Control socket and the tmux-like client commands (`docs/agents.md`) |
| `easy.go` | Easy-mode footer buttons, closing the session, vault lock |
| `selection.go`, `clip.go` | Vim-like copy mode, clipboard (system, OSC 52, internal buffer) |
| `keys.go` | Keyboard to terminal-sequence translation |
| `store.go` | Hosts, sessions and config as JSON files |
| `vault*.go` | Password encryption, unlock via sudo (Unix) or master password (Windows) |
| `i18n.go` | English and Spanish texts |
| `cmd/demoserver`, `demo/`, `demo.sh` | Demo SSH server, sample hosts, session and sandbox |
| `docs/` | Screenshots and the script that generates them |
| `.github/workflows/` | CI (tests on Linux, macOS, Windows) and release (binaries, GitHub release, AUR) |
| `packaging/aur/PKGBUILD` | Arch package (AUR template, filled in by the release workflow) |
| `install.sh` | `curl \| sh` installer for Linux and macOS |
| `*_test.go` | Unit and integration tests |

## Memory

Measured with `docs/memory.sh` (demo server, terminal 200x50, Linux amd64):

| State | RSS |
|---|---|
| Host manager, no connections | 16 MiB |
| 1 pane connected | 22 MiB |
| 4 panes in 2 tabs | 34 MiB |
| 4 panes with full scrollback, 5000 lines each (default) | 167 MiB |
| 4 panes with full scrollback, `--scrollback 1000` | 72 MiB |

Most of the memory is the scrollback: about 30 MiB per pane when its 5000 lines are full. Panes that print little
stay near 3 MiB each. To use less, lower the history with `--scrollback N` (saved in `config.json` as `"scrollback"`;
it applies to panes opened afterwards). `SSHTUI_ARGS="--scrollback 1000" docs/memory.sh` repeats the measurement.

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
`checksums.txt` as a GitHub release, and can update an AUR package `sshtui` (not published yet; the template is in
`packaging/aur/`). The AUR step only runs when the repository secret `AUR_SSH_PRIVATE_KEY` exists;
otherwise it is skipped with a warning.
