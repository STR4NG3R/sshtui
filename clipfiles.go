package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Files in the local (system) clipboard, so a remote file can be pasted in a
// file manager such as Thunar, Nautilus or Dolphin, and files copied there
// can be pasted into a remote folder.
//
// Linux: wl-copy / wl-paste (Wayland) or xclip (X11). GTK file managers read
// x-special/gnome-copied-files, KDE reads text/uri-list.
// macOS: osascript. Windows: PowerShell.

// clipCacheDir holds the local copies of remote files put in the clipboard.
func clipCacheDir() string {
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "sshtui", "clipboard")
}

func inClipCache(p string) bool {
	rel, err := filepath.Rel(clipCacheDir(), p)
	return err == nil && !strings.HasPrefix(rel, "..")
}

func localClipAvailable() bool {
	return useSystemClipboard() && !inSSHSession()
}

func runClip(timeout time.Duration, stdin []byte, env []string, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	cmd.Env = append(os.Environ(), env...)
	return cmd.Output()
}

func wayland() bool { return os.Getenv("WAYLAND_DISPLAY") != "" }

func have(name string) bool { _, err := exec.LookPath(name); return err == nil }

func kde() bool { return strings.Contains(strings.ToUpper(os.Getenv("XDG_CURRENT_DESKTOP")), "KDE") }

func fileURI(p string) string { return (&url.URL{Scheme: "file", Path: p}).String() }

// setClipboardFiles puts local files in the system clipboard as files.
func setClipboardFiles(paths []string) error {
	switch runtime.GOOS {
	case "darwin":
		_, err := runClip(5*time.Second, nil, nil, "osascript",
			"-e", "on run argv", "-e", "set the clipboard to (POSIX file (item 1 of argv))", "-e", "end run", paths[0])
		return err
	case "windows":
		_, err := runClip(10*time.Second, nil, []string{"SSHTUI_CLIP=" + paths[0]}, "powershell", "-NoProfile", "-Command",
			"Set-Clipboard -LiteralPath $env:SSHTUI_CLIP")
		return err
	}
	uris := make([]string, len(paths))
	for i, p := range paths {
		uris[i] = fileURI(p)
	}
	typ, data := "x-special/gnome-copied-files", "copy\n"+strings.Join(uris, "\n")
	if kde() {
		typ, data = "text/uri-list", strings.Join(uris, "\r\n")+"\r\n"
	}
	switch {
	case wayland() && have("wl-copy"):
		_, err := runClip(5*time.Second, []byte(data), nil, "wl-copy", "--type", typ)
		return err
	case have("xclip"):
		_, err := runClip(5*time.Second, []byte(data), nil, "xclip", "-selection", "clipboard", "-t", typ, "-i")
		return err
	}
	return errors.New(T("clip.notool"))
}

// clipboardFiles returns the local files in the system clipboard.
func clipboardFiles() []string {
	if !localClipAvailable() {
		return nil
	}
	const to = 700 * time.Millisecond
	var out []byte
	switch runtime.GOOS {
	case "darwin":
		out, _ = runClip(to*3, nil, nil, "osascript", "-e", "try", "-e",
			"POSIX path of (the clipboard as «class furl»)", "-e", "end try")
		return cleanPaths(strings.Split(string(out), "\n"))
	case "windows":
		out, _ = runClip(to*5, nil, nil, "powershell", "-NoProfile", "-Command",
			"Get-Clipboard -Format FileDropList | ForEach-Object { $_.FullName }")
		return cleanPaths(strings.Split(string(out), "\n"))
	}
	var types []byte
	read := func(t string) []byte { return nil }
	switch {
	case wayland() && have("wl-paste"):
		types, _ = runClip(to, nil, nil, "wl-paste", "--list-types")
		read = func(t string) []byte {
			b, _ := runClip(to, nil, nil, "wl-paste", "--no-newline", "--type", t)
			return b
		}
	case have("xclip"):
		types, _ = runClip(to, nil, nil, "xclip", "-selection", "clipboard", "-t", "TARGETS", "-o")
		read = func(t string) []byte {
			b, _ := runClip(to, nil, nil, "xclip", "-selection", "clipboard", "-t", t, "-o")
			return b
		}
	default:
		return nil
	}
	ts := strings.Fields(string(types))
	for _, t := range []string{"text/uri-list", "x-special/gnome-copied-files"} {
		for _, have := range ts {
			if have == t {
				return parseURIList(string(read(t)))
			}
		}
	}
	return nil
}

// parseURIList reads text/uri-list or gnome-copied-files data.
func parseURIList(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || l == "copy" || l == "cut" || strings.HasPrefix(l, "#") {
			continue
		}
		u, err := url.Parse(l)
		if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") {
			continue
		}
		out = append(out, filepath.FromSlash(u.Path))
	}
	return cleanPaths(out)
}

func cleanPaths(in []string) []string {
	var out []string
	for _, p := range in {
		p = strings.TrimSpace(p)
		if p != "" && filepath.IsAbs(p) {
			out = append(out, filepath.Clean(p))
		}
	}
	return out
}

// exportCmd downloads the remote file or folder to the cache and puts it in
// the system clipboard, so a file manager can paste it.
func (m *model) exportCmd(ref *fileRef) tea.Cmd {
	if !localClipAvailable() {
		return nil
	}
	return func() tea.Msg {
		c, err := ref.src.sftpClient()
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		base := clipCacheDir()
		_ = os.RemoveAll(base) // only the latest copy is kept
		var rnd [6]byte
		_, _ = rand.Read(rnd[:])
		dir := filepath.Join(base, hex.EncodeToString(rnd[:]))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return statusMsg(T("file.failed", err))
		}
		send(statusMsg(T("clip.downloading", ref.describe())))
		pr := startProgress(ref.name(), ref.size)
		local, err := copyTree(remoteFS{c}, ref.path, safeNameFS{}, dir, pr)
		pr.end()
		if err == nil {
			err = setClipboardFiles([]string{local})
		}
		if err != nil {
			_ = os.RemoveAll(dir)
			return statusMsg(T("clip.exportfailed", err))
		}
		return statusMsg(T("clip.exported", ref.describe()))
	}
}

// safeNameFS is localFS with remote names made safe for the local disk.
type safeNameFS struct{ localFS }

func (safeNameFS) Join(a ...string) string {
	for i := 1; i < len(a); i++ {
		a[i] = localName(a[i])
	}
	return filepath.Join(a...)
}

// localName makes a remote file name safe as a local one.
func localName(n string) string {
	n = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, n)
	if n == "" || n == "." || n == ".." {
		n = "file"
	}
	return n
}

// uploadLocalCmd copies local files and folders into the folder of pane dst.
func (m *model) uploadLocalCmd(paths []string, dst *Pane) tea.Cmd {
	return func() tea.Msg {
		c, err := dst.sftpClient()
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		dir := dst.baseDir(c)
		var files int
		var total int64
		for _, p := range paths {
			f, b, err := treeSize(localFS{}, p)
			if err != nil {
				return statusMsg(T("file.failed", err))
			}
			files, total = files+f, total+b
		}
		send(statusMsg(T("clip.uploading", len(paths), files, humanSize(total), dir)))
		pr := startProgress(filepath.Base(paths[0]), total)
		defer pr.end()
		var last string
		for i, p := range paths {
			pr.name = filepath.Base(p)
			target, err := copyTree(localFS{}, p, remoteFS{c}, dir, pr)
			if needsSudo(err) {
				rest := paths[i:]
				return needSudoMsg{p: dst, what: dir, retry: func(pw string) tea.Msg {
					var last string
					for _, lp := range rest {
						pr := startProgress(filepath.Base(lp), total)
						fi, _ := os.Lstat(lp)
						target, err := dst.sudoPlace(pw, dir, fi != nil && fi.IsDir(), func(stage string) (string, error) {
							return copyTree(localFS{}, lp, remoteFS{c}, stage, pr)
						})
						pr.end()
						if err != nil {
							return sudoResult(dst, err)
						}
						last = path.Base(target)
					}
					if len(paths) == 1 {
						return statusMsg(T("file.pasted", last, dir))
					}
					return statusMsg(T("clip.uploaded", len(paths), dir))
				}}
			}
			if err != nil {
				return statusMsg(T("file.failed", err))
			}
			last = path.Base(target)
		}
		if len(paths) == 1 {
			return statusMsg(T("file.pasted", last, dir))
		}
		return statusMsg(T("clip.uploaded", len(paths), dir))
	}
}
