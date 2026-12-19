package main

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pkg/sftp"
)

// File copy and paste between panes. The path of a file is taken from the
// text under the right click (or from the selection), resolved against the
// directory of the shell (reported with OSC 7) and checked through SFTP.
// Terminal text comes from the remote side, so it is only used as data: it
// is never sent to a shell and every path goes through SFTP calls.

// trackCwdSnippet makes bash and zsh report the current directory (OSC 7)
// at every prompt. It starts with a space so it stays out of the history.
const trackCwdSnippet = ` if [ -n "$ZSH_VERSION" ]; then precmd() { printf '\033]7;file://%s%s\007' "$HOST" "$PWD"; }; else PROMPT_COMMAND='printf "\033]7;file://%s%s\007" "$HOSTNAME" "$PWD"'; fi; clear` + "\r"

// fileRef is a remote file picked with "Copy file".
type fileRef struct {
	src  *Pane
	path string
	size int64
}

func (f *fileRef) name() string { return path.Base(f.path) }

type statusMsg string

type fileCopiedMsg struct {
	ref *fileRef
	err error
}

// parseCwd extracts the path of an OSC 7 file:// URL.
func parseCwd(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "file" || !strings.HasPrefix(u.Path, "/") {
		return ""
	}
	return path.Clean(u.Path)
}

func (p *Pane) setCwd(s string) { p.cwd.Store(s) }

// Cwd returns the directory reported by the shell, or "".
func (p *Pane) Cwd() string {
	s, _ := p.cwd.Load().(string)
	return s
}

// sftpClient returns the SFTP client of the pane, opening it on first use.
func (p *Pane) sftpClient() (*sftp.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sftp != nil {
		return p.sftp, nil
	}
	if p.client == nil || p.state != PaneConnected {
		return nil, errors.New(T("file.notconnected"))
	}
	c, err := sftp.NewClient(p.client)
	if err != nil {
		return nil, errors.New(T("file.nosftp"))
	}
	p.sftp = c
	return c, nil
}

// baseDir is the directory file names are resolved against.
func (p *Pane) baseDir(c *sftp.Client) string {
	if d := p.Cwd(); d != "" {
		return d
	}
	d, err := c.Getwd()
	if err != nil {
		return "/"
	}
	return d
}

// tokenAt returns the run of non-blank characters at pos.
func (p *Pane) tokenAt(pos Pos) string {
	sb, w, _ := p.geom()
	blank := func(x int) bool {
		s := cellText(p.cellAbs(sb, pos.Line, x))
		r := []rune(s)
		return len(r) == 0 || unicode.IsSpace(r[0])
	}
	if pos.Col < 0 || pos.Col >= w || blank(pos.Col) {
		return ""
	}
	a, b := pos.Col, pos.Col
	for a > 0 && !blank(a-1) {
		a--
	}
	for b < w-1 && !blank(b+1) {
		b++
	}
	return p.SelText(&Sel{Has: true, Start: Pos{pos.Line, a}, End: Pos{pos.Line, b}})
}

// pathCandidates lists the names to try for a piece of terminal text:
// the text as is, without quotes, and without the markers `ls -F` adds.
func pathCandidates(tok string) []string {
	tok = strings.TrimSpace(tok)
	if i := strings.IndexByte(tok, '\n'); i >= 0 {
		tok = strings.TrimSpace(tok[:i])
	}
	if tok == "" || len(tok) > 1024 || strings.ContainsFunc(tok, unicode.IsControl) {
		return nil
	}
	var out []string
	add := func(s string) {
		if s == "" {
			return
		}
		for _, o := range out {
			if o == s {
				return
			}
		}
		out = append(out, s)
	}
	add(tok)
	noMark := strings.TrimRight(tok, "*@|=>/")
	add(noMark)
	add(strings.Trim(noMark, "'\""))
	add(strings.Trim(tok, "'\""))
	return out
}

// resolvePath finds which candidate exists as a regular file.
func resolvePath(c *sftp.Client, p *Pane, cands []string) (string, os.FileInfo, error) {
	base := p.baseDir(c)
	isDir := false
	for _, cand := range cands {
		full := cand
		switch {
		case cand == "~" || strings.HasPrefix(cand, "~/"):
			home, err := c.Getwd()
			if err != nil {
				continue
			}
			full = path.Join(home, strings.TrimPrefix(cand, "~"))
		case !path.IsAbs(cand):
			full = path.Join(base, cand)
		}
		fi, err := c.Stat(full)
		if err != nil {
			continue
		}
		if fi.IsDir() {
			isDir = true
			continue
		}
		if !fi.Mode().IsRegular() {
			continue
		}
		return full, fi, nil
	}
	if isDir {
		return "", nil, errors.New(T("file.isdir"))
	}
	return "", nil, errors.New(T("file.notfound"))
}

// copyFileCmd resolves the text and reports the file found.
func (m *model) copyFileCmd(p *Pane, tok string) tea.Cmd {
	cands := pathCandidates(tok)
	return func() tea.Msg {
		c, err := p.sftpClient()
		if err != nil {
			return fileCopiedMsg{err: err}
		}
		full, fi, err := resolvePath(c, p, cands)
		if err != nil {
			return fileCopiedMsg{err: err}
		}
		return fileCopiedMsg{ref: &fileRef{src: p, path: full, size: fi.Size()}}
	}
}

// pasteFileCmd copies the picked file into the directory of pane dst.
// An existing file is never replaced: the copy gets a numeric suffix.
func (m *model) pasteFileCmd(ref *fileRef, dst *Pane) tea.Cmd {
	return func() tea.Msg {
		sc, err := ref.src.sftpClient()
		if err != nil {
			return statusMsg(T("file.srclost", err))
		}
		dc, err := dst.sftpClient()
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		in, err := sc.Open(ref.path)
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		defer in.Close()
		dir := dst.baseDir(dc)
		out, target, err := createUnique(dc, dir, ref.name())
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		var done atomic.Int64
		stop := make(chan struct{})
		go func() {
			t := time.NewTicker(300 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					send(statusMsg(T("file.progress", ref.name(), humanSize(done.Load()), humanSize(ref.size))))
				}
			}
		}()
		_, err = io.Copy(out, io.TeeReader(in, countWriter{&done}))
		close(stop)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = dc.Remove(target)
			return statusMsg(T("file.failed", err))
		}
		return statusMsg(T("file.pasted", path.Base(target), dir))
	}
}

type countWriter struct{ n *atomic.Int64 }

func (c countWriter) Write(b []byte) (int, error) { c.n.Add(int64(len(b))); return len(b), nil }

// createUnique creates dir/name, or dir/name (N) when it already exists.
func createUnique(c *sftp.Client, dir, name string) (*sftp.File, string, error) {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; i < 1000; i++ {
		n := name
		if i > 0 {
			n = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		target := path.Join(dir, n)
		f, err := c.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
		if err == nil {
			return f, target, nil
		}
		if _, serr := c.Lstat(target); serr != nil {
			return nil, "", err // not "already exists": permissions, etc.
		}
	}
	return nil, "", errors.New(T("file.toomany"))
}

func humanSize(n int64) string {
	const k = 1024
	if n < k {
		return fmt.Sprintf("%d B", n)
	}
	v, u := float64(n), []string{"KiB", "MiB", "GiB", "TiB"}
	i := -1
	for v >= k && i < len(u)-1 {
		v /= k
		i++
	}
	return fmt.Sprintf("%.1f %s", v, u[i])
}

func (m *model) onFileCopied(msg fileCopiedMsg) {
	if msg.err != nil {
		m.setStatus(T("file.failed", msg.err))
		return
	}
	m.fileClip = msg.ref
	m.setStatus(T("file.copied", msg.ref.name(), humanSize(msg.ref.size)))
}

// trackCwd types the snippet that makes the shell report its directory.
func (m *model) trackCwd(p *Pane) tea.Cmd {
	p.Write([]byte(trackCwdSnippet))
	m.setStatus(T("file.tracking"))
	return nil
}
