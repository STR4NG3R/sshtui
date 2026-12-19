package main

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pkg/sftp"
)

// Edit a remote file with the local editor: download to a private temp
// file, run $VISUAL / $EDITOR, and upload the result if it changed. The
// upload checks that the file did not change on the server meanwhile, goes
// through a temporary file plus rename (so a dropped connection never leaves
// a truncated file) and keeps the mode and, when possible, the owner.

const (
	maxEditSize  = 5 << 20 // bytes
	maxClipSize  = 1 << 20
	editTempName = ".sshtui-edit-"
)

// remoteState is what the file looked like when it was downloaded.
type remoteState struct {
	mtime time.Time
	size  int64
}

type editSession struct {
	pane   *Pane
	path   string // real remote path (symlinks resolved)
	dir    string // local temp dir
	tmp    string // local temp file
	orig   remoteState
	hash   [sha256.Size]byte
	mode   os.FileMode
	editor string
	sudo   bool // the file was only readable with sudo
}

type editReadyMsg struct {
	es  *editSession
	err error
}

type editDoneMsg struct {
	es  *editSession
	err error
}

func (es *editSession) cleanup() { _ = os.RemoveAll(es.dir) }

// localEditor returns the editor command line.
func localEditor() []string {
	for _, k := range []string{"VISUAL", "EDITOR"} {
		if f := strings.Fields(os.Getenv(k)); len(f) > 0 {
			return f
		}
	}
	if isWindows() {
		return []string{"notepad"}
	}
	for _, n := range []string{"nano", "vim", "vi"} {
		if p, err := exec.LookPath(n); err == nil {
			return []string{p}
		}
	}
	return nil
}

func hashFile(name string) (h [sha256.Size]byte, err error) {
	f, err := os.Open(name)
	if err != nil {
		return h, err
	}
	defer f.Close()
	s := sha256.New()
	if _, err = io.Copy(s, f); err != nil {
		return h, err
	}
	copy(h[:], s.Sum(nil))
	return h, nil
}

// editFileCmd resolves the text and downloads the file. A file the user
// cannot read is downloaded with sudo (after asking for the password).
func (m *model) editFileCmd(p *Pane, tok string) tea.Cmd {
	cands := pathCandidates(tok)
	editor := localEditor()
	return func() tea.Msg {
		if len(editor) == 0 {
			return editReadyMsg{err: errors.New(T("edit.noeditor"))}
		}
		c, err := p.sftpClient()
		if err != nil {
			return editReadyMsg{err: err}
		}
		full, fi, err := resolvePath(c, p, cands)
		if err != nil {
			return editReadyMsg{err: err}
		}
		if real, err := c.RealPath(full); err == nil {
			full = real
		}
		if fi.Size() > maxEditSize {
			return editReadyMsg{err: errors.New(T("edit.toobig", humanSize(maxEditSize)))}
		}
		newSession := func(fetch func(local string) error) tea.Msg {
			dir, err := os.MkdirTemp("", "sshtui-edit-")
			if err != nil {
				return editReadyMsg{err: err}
			}
			es := &editSession{pane: p, path: full, dir: dir, tmp: filepath.Join(dir, localName(path.Base(full))),
				orig: remoteState{fi.ModTime(), fi.Size()}, mode: fi.Mode().Perm(), editor: strings.Join(editor, "\x00")}
			if err := fetch(es.tmp); err != nil {
				es.cleanup()
				return err
			}
			if es.hash, err = hashFile(es.tmp); err != nil {
				es.cleanup()
				return editReadyMsg{err: err}
			}
			return editReadyMsg{es: es}
		}
		res := newSession(func(local string) error { return download(c, full, local) })
		if err, ok := res.(error); ok {
			if !isPermission(err) {
				return editReadyMsg{err: err}
			}
			return needSudoMsg{p: p, what: full, retry: func(pw string) tea.Msg {
				res := newSession(func(local string) error {
					b, err := p.sudoRead(pw, full, maxEditSize)
					if err != nil {
						return err
					}
					return os.WriteFile(local, b, 0o600)
				})
				if err, ok := res.(error); ok {
					return sudoResult(p, err)
				}
				r := res.(editReadyMsg)
				if r.err != nil {
					return r
				}
				r.es.sudo = true
				return r
			}}
		}
		return res
	}
}

func download(c *sftp.Client, remote, local string) error {
	in, err := c.Open(remote)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(local, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// onEditReady runs the editor, handing the terminal over to it.
func (m *model) onEditReady(msg editReadyMsg) tea.Cmd {
	if msg.err != nil {
		m.setStatus(T("file.failed", msg.err))
		return nil
	}
	es := msg.es
	args := strings.Split(es.editor, "\x00")
	cmd := exec.Command(args[0], append(args[1:], es.tmp)...)
	m.setStatus(T("edit.editing", path.Base(es.path)))
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editDoneMsg{es: es, err: err} })
}

// onEditDone runs after the editor exits. Bubble Tea restores the alt
// screen and bracketed paste but not mouse reporting, so turn it on again.
func (m *model) onEditDone(msg editDoneMsg) tea.Cmd {
	return tea.Batch(tea.EnableMouseAllMotion, m.afterEdit(msg))
}

func (m *model) afterEdit(msg editDoneMsg) tea.Cmd {
	es := msg.es
	if msg.err != nil {
		es.cleanup()
		m.setStatus(T("edit.editorfailed", msg.err))
		return nil
	}
	h, err := hashFile(es.tmp)
	if err != nil {
		es.cleanup()
		m.setStatus(T("file.failed", err))
		return nil
	}
	if h == es.hash {
		es.cleanup()
		m.setStatus(T("edit.nochanges"))
		return nil
	}
	c, err := es.pane.sftpClient()
	if err != nil {
		m.setStatus(T("edit.keptlocal", err, es.tmp))
		return nil
	}
	if cur, err := c.Stat(es.path); err != nil || !cur.ModTime().Equal(es.orig.mtime) || cur.Size() != es.orig.size {
		m.confirm = confirmState{
			text:  T("edit.conflict", path.Base(es.path)),
			onYes: func() tea.Cmd { return m.uploadCmd(es) },
			onNo:  func() { m.setStatus(T("edit.keptlocal", T("edit.declined"), es.tmp)) },
		}
		m.mode = modeConfirm
		return nil
	}
	return m.uploadCmd(es)
}

func (m *model) uploadCmd(es *editSession) tea.Cmd {
	return func() tea.Msg {
		viaSudo := func() tea.Msg {
			return needSudoMsg{p: es.pane, what: es.path, retry: func(pw string) tea.Msg {
				if err := es.pane.sudoWrite(pw, es.path, es.tmp); err != nil {
					if errors.Is(err, errBadSudo) {
						return sudoResult(es.pane, err)
					}
					return statusMsg(T("edit.keptlocal", err, es.tmp))
				}
				es.cleanup()
				return statusMsg(T("edit.saved", path.Base(es.path)))
			}}
		}
		if es.sudo {
			return viaSudo()
		}
		c, err := es.pane.sftpClient()
		if err == nil {
			err = upload(c, es)
		}
		if isPermission(err) {
			return viaSudo()
		}
		if err != nil {
			return statusMsg(T("edit.keptlocal", err, es.tmp))
		}
		es.cleanup()
		return statusMsg(T("edit.saved", path.Base(es.path)))
	}
}

// upload replaces the remote file with the edited copy.
func upload(c *sftp.Client, es *editSession) error {
	origFi, err := c.Stat(es.path)
	if err != nil {
		return err
	}
	dir := path.Dir(es.path)
	tmp, tmpPath, err := createUnique(c, dir, editTempName+path.Base(es.path))
	if err != nil {
		return writeInPlace(c, es) // folder not writable
	}
	fail := func(err error) error {
		tmp.Close()
		_ = c.Remove(tmpPath)
		return err
	}
	if err := copyLocal(tmp, es.tmp); err != nil {
		return fail(err)
	}
	if err := c.Chmod(tmpPath, origFi.Mode().Perm()); err != nil {
		return fail(err)
	}
	if o, ok := origFi.Sys().(*sftp.FileStat); ok {
		_ = c.Chown(tmpPath, int(o.UID), int(o.GID))
		// Replacing the file would change its owner: write in place instead.
		if nf, err := c.Stat(tmpPath); err == nil {
			if n, ok := nf.Sys().(*sftp.FileStat); ok && (n.UID != o.UID || n.GID != o.GID) {
				_ = fail(nil)
				return writeInPlace(c, es)
			}
		}
	}
	if err := tmp.Close(); err != nil {
		_ = c.Remove(tmpPath)
		return err
	}
	if err := c.PosixRename(tmpPath, es.path); err != nil {
		_ = c.Remove(tmpPath)
		return err
	}
	return nil
}

// writeInPlace truncates and rewrites the file, keeping its owner and inode.
func writeInPlace(c *sftp.Client, es *editSession) error {
	f, err := c.OpenFile(es.path, os.O_WRONLY|os.O_TRUNC)
	if err != nil {
		return err
	}
	if err := copyLocal(f, es.tmp); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func copyLocal(dst io.Writer, local string) error {
	in, err := os.Open(local)
	if err != nil {
		return err
	}
	defer in.Close()
	_, err = io.Copy(dst, in)
	return err
}

// copyContentCmd copies the text of a remote file to the local clipboard.
func (m *model) copyContentCmd(p *Pane, tok string) tea.Cmd {
	cands := pathCandidates(tok)
	return func() tea.Msg {
		c, err := p.sftpClient()
		if err != nil {
			return clipTextMsg{err: err}
		}
		full, fi, err := resolvePath(c, p, cands)
		if err != nil {
			return clipTextMsg{err: err}
		}
		if fi.Size() > maxClipSize {
			return clipTextMsg{err: errors.New(T("edit.toobig", humanSize(maxClipSize)))}
		}
		f, err := c.Open(full)
		if isPermission(err) {
			return needSudoMsg{p: p, what: full, retry: func(pw string) tea.Msg {
				b, err := p.sudoRead(pw, full, maxClipSize)
				if err != nil {
					return sudoResult(p, err)
				}
				return textMsg(b)
			}}
		}
		if err != nil {
			return clipTextMsg{err: err}
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, maxClipSize+1))
		if err != nil {
			return clipTextMsg{err: err}
		}
		return textMsg(b)
	}
}

func textMsg(b []byte) clipTextMsg {
	if strings.IndexByte(string(b), 0) >= 0 {
		return clipTextMsg{err: errors.New(T("edit.binary"))}
	}
	return clipTextMsg{text: string(b)}
}

type clipTextMsg struct {
	text string
	err  error
}
