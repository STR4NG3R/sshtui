package main

import (
	"errors"
	"os"
	"path"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pkg/sftp"
)

// Cut and delete of remote files and folders. Both ask first: delete says
// what will be removed (files and bytes) and that it cannot be undone; a
// paste after cut says the original will be removed.

// askMsg opens a yes/no question in the UI; onYes runs if confirmed.
type askMsg struct {
	text  string
	onYes func() tea.Cmd
}

func (m *model) onAsk(msg askMsg) {
	m.menu = nil
	m.status = ""
	m.confirm = confirmState{text: cleanText(msg.text), onYes: msg.onYes, onNo: func() { m.setStatus(T("file.cancelled")) }}
	m.mode = modeConfirm
}

// cutFileCmd marks a file or folder to be moved on the next paste.
func (m *model) cutFileCmd(p *Pane, tok string) tea.Cmd {
	cp := m.copyFileCmd(p, tok)
	return func() tea.Msg {
		msg := cp().(fileCopiedMsg)
		if msg.ref != nil {
			msg.ref.cut = true
		}
		return msg
	}
}

// displayPath shortens paths under the remote home to "~/...".
func displayPath(c *sftp.Client, p string) string {
	if home, err := c.Getwd(); err == nil && home != "/" {
		if p == home {
			return "~"
		}
		if strings.HasPrefix(p, home+"/") {
			return "~" + strings.TrimPrefix(p, home)
		}
	}
	return p
}

// systemDirs are folders whose direct subfolders belong to the system
// (/etc/ssh, /usr/lib, /var/lib...) or to other users (/home/x).
var systemDirs = map[string]bool{
	"etc": true, "usr": true, "var": true, "boot": true, "bin": true, "sbin": true,
	"lib": true, "lib32": true, "lib64": true, "libx32": true, "opt": true, "srv": true,
	"root": true, "proc": true, "sys": true, "dev": true, "run": true, "snap": true,
	"home": true, "Users": true, "System": true, "Library": true, "Applications": true,
	"private": true, "Volumes": true, "nix": true,
}

// resolveLinks follows the symlinks in every component of the absolute
// folder dir. SFTP servers differ: OpenSSH's realpath resolves links, others
// only clean the path, so it is done here with Lstat and ReadLink.
func resolveLinks(c *sftp.Client, dir string) string {
	parts := strings.Split(strings.Trim(path.Clean(dir), "/"), "/")
	cur := "/"
	for hops := 0; len(parts) > 0 && hops < 64; {
		next := parts[0]
		parts = parts[1:]
		if next == "" || next == "." {
			continue
		}
		cand := path.Join(cur, next)
		fi, err := c.Lstat(cand)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			cur = cand
			continue
		}
		hops++
		target, err := c.ReadLink(cand)
		if err != nil {
			cur = cand
			continue
		}
		if !path.IsAbs(target) {
			target = path.Join(cur, target)
		}
		parts = append(strings.Split(strings.Trim(path.Clean(target), "/"), "/"), parts...)
		cur = "/"
	}
	return path.Join(append([]string{cur}, parts...)...)
}

// protectedPath refuses removing or moving paths where that is almost
// surely a mistake: "/", any top-level folder, folders right under the
// system folders above, the home folder and its parents. Symlinks in the
// parent folder are resolved first, so "~/link-to-root/etc" is "/etc".
func protectedPath(c *sftp.Client, p string, isDir bool) bool {
	orig := path.Clean(p)
	real := path.Join(resolveLinks(c, path.Dir(orig)), path.Base(orig))
	home := ""
	if h, err := c.Getwd(); err == nil {
		home = resolveLinks(c, h)
	}
	// Check the path as typed and as resolved, and the resolved one without
	// the macOS system prefixes (/etc is /private/etc, /home is
	// /System/Volumes/Data/home there).
	cands := []string{orig, real}
	for _, pre := range []string{"/private", "/System/Volumes/Data"} {
		if s, ok := strings.CutPrefix(real, pre+"/"); ok {
			cands = append(cands, "/"+s)
		}
	}
	for _, q := range cands {
		if systemPath(q, isDir) || home != "" && (home == q || strings.HasPrefix(home+"/", q+"/")) {
			return true
		}
	}
	return false
}

// systemPath: "/", a top-level folder, or a folder right under one of the
// systemDirs.
func systemPath(p string, isDir bool) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if p == "/" || len(parts) <= 1 {
		return true
	}
	return isDir && len(parts) == 2 && systemDirs[parts[0]]
}

// deleteFileCmd measures the file or folder and asks before deleting it.
func (m *model) deleteFileCmd(p *Pane, tok string) tea.Cmd {
	cands := pathCandidates(tok)
	host := p.Title
	return func() tea.Msg {
		c, err := p.sftpClient()
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		full, _, err := resolvePath(c, p, cands, true)
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		fi, err := c.Lstat(full) // a symlink is removed, not what it points to
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		if protectedPath(c, full, fi.IsDir()) {
			return statusMsg(T("del.protected", full))
		}
		var what string
		if fi.IsDir() {
			send(statusMsg(T("file.scanning", path.Base(full))))
			files, size, err := treeSize(remoteFS{c}, full)
			switch {
			case isPermission(err):
				what = T("del.unreadable", displayPath(c, full))
			case err != nil:
				return statusMsg(T("file.failed", err))
			default:
				what = dirDesc(displayPath(c, full), files, size)
			}
		} else {
			what = displayPath(c, full) + " (" + humanSize(fi.Size()) + ")"
		}
		return askMsg{text: T("del.confirm", what, host), onYes: func() tea.Cmd {
			return func() tea.Msg {
				send(statusMsg(T("del.deleting", path.Base(full))))
				err := removeTree(c, full)
				if isPermission(err) {
					return needSudoMsg{p: p, what: full, retry: func(pw string) tea.Msg {
						if err := p.sudoRun(pw, nil, "rm", "-rf", "--", full); err != nil {
							return sudoResult(p, err)
						}
						return statusMsg(T("del.done", full))
					}}
				}
				if err != nil {
					return statusMsg(T("file.failed", err))
				}
				return statusMsg(T("del.done", full))
			}
		}}
	}
}

// removeTree deletes p and, for a folder, everything in it. It uses Lstat
// so symlinks are removed themselves and never followed.
func removeTree(c *sftp.Client, p string) error {
	fi, err := c.Lstat(p)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return c.Remove(p)
	}
	ents, err := c.ReadDir(p)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if err := removeTree(c, path.Join(p, e.Name())); err != nil {
			return err
		}
	}
	return c.RemoveDirectory(p)
}

// sameServer tells whether two panes see the same file system, so a move
// can be a rename instead of copy + delete.
func sameServer(a, b *Pane) bool {
	return a == b || (a.HostID != "" && a.HostID == b.HostID)
}

// askMoveCmd warns before a paste that removes the original.
func (m *model) askMoveCmd(ref *fileRef, dst *Pane) tea.Cmd {
	return func() tea.Msg {
		dc, err := dst.sftpClient()
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		dir := dst.baseDir(dc)
		if sc, err := ref.src.sftpClient(); err == nil && protectedPath(sc, ref.path, ref.isDir) {
			return statusMsg(T("move.protected", ref.path))
		}
		if sameServer(ref.src, dst) && (dir == ref.path || strings.HasPrefix(dir, ref.path+"/")) {
			return statusMsg(T("move.intoself"))
		}
		if sameServer(ref.src, dst) && path.Dir(ref.path) == dir {
			return statusMsg(T("move.samedir"))
		}
		return askMsg{text: T("move.confirm", ref.describe(), ref.src.Title, displayPath(dc, dir), dst.Title),
			onYes: func() tea.Cmd { return m.moveCmd(ref, dst) }}
	}
}

// moveCmd moves ref into the folder of dst: a rename on the same server,
// otherwise a copy followed by deleting the original once the copy worked.
func (m *model) moveCmd(ref *fileRef, dst *Pane) tea.Cmd {
	return func() tea.Msg {
		sc, err := ref.src.sftpClient()
		if err != nil {
			return statusMsg(T("file.srclost", err))
		}
		dc, err := dst.sftpClient()
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		dir := dst.baseDir(dc)
		if sameServer(ref.src, dst) {
			target, err := renameUnique(dc, ref, dir)
			if err == nil {
				return movedMsg{ref: ref, text: T("move.done", path.Base(target), dir)}
			}
			if isPermission(err) {
				return needSudoMsg{p: dst, what: ref.path, retry: func(pw string) tea.Msg {
					target := freeName(dc, dir, ref.name(), ref.isDir)
					if err := dst.sudoRun(pw, nil, "sh", "-c", moveScript, "sh", ref.path, target); err != nil {
						return sudoResult(dst, err)
					}
					return movedMsg{ref: ref, text: T("move.done", path.Base(target), dir)}
				}}
			}
			// another file system (EXDEV) or no rename support: copy + delete
		}
		send(statusMsg(T("file.sending", ref.describe(), dir)))
		pr := startProgress(ref.name(), ref.size)
		target, err := copyTree(remoteFS{sc}, ref.path, remoteFS{dc}, dir, pr)
		pr.end()
		if needsSudo(err) {
			return needSudoMsg{p: dst, what: dir, retry: func(pw string) tea.Msg {
				pr := startProgress(ref.name(), ref.size)
				target, err := dst.sudoPlace(pw, dir, ref.isDir, func(stage string) (string, error) {
					return copyTree(remoteFS{sc}, ref.path, remoteFS{dc}, stage, pr)
				})
				pr.end()
				if err != nil {
					return sudoResult(dst, err)
				}
				return removeSource(ref, sc, target, dir)
			}}
		}
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		return removeSource(ref, sc, target, dir)
	}
}

// renameUnique renames into dir under a free name. It checks the name
// first because SFTP rename refuses existing targets on some servers and
// replaces them on others (posix-rename).
func renameUnique(c *sftp.Client, ref *fileRef, dir string) (string, error) {
	for i := 0; i < 1000; i++ {
		target := path.Join(dir, uniqueName(ref.name(), i, ref.isDir))
		if _, err := c.Lstat(target); err == nil {
			continue
		}
		return target, c.Rename(ref.path, target)
	}
	return "", errors.New(T("file.toomany"))
}

// removeSource deletes the original after a move copied it, with sudo if
// the source folder needs it.
func removeSource(ref *fileRef, sc *sftp.Client, target, dir string) tea.Msg {
	err := removeTree(sc, ref.path)
	if isPermission(err) {
		return needSudoMsg{p: ref.src, what: ref.path, retry: func(pw string) tea.Msg {
			if err := ref.src.sudoRun(pw, nil, "rm", "-rf", "--", ref.path); err != nil {
				if errors.Is(err, errBadSudo) {
					return sudoResult(ref.src, err)
				}
				return movedMsg{ref: ref, text: T("move.keptsrc", path.Base(target), dir, err)}
			}
			return movedMsg{ref: ref, text: T("move.done", path.Base(target), dir)}
		}}
	}
	if err != nil {
		return movedMsg{ref: ref, text: T("move.keptsrc", path.Base(target), dir, err)}
	}
	return movedMsg{ref: ref, text: T("move.done", path.Base(target), dir)}
}

type movedMsg struct {
	ref  *fileRef
	text string
}

func (m *model) onMoved(msg movedMsg) {
	if m.fileClip == msg.ref {
		m.fileClip = nil // the original is gone; it cannot be pasted again
	}
	m.setStatus(msg.text)
}
