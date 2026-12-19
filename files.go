package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pkg/sftp"
)

// File copy and paste between panes. The path of a file is taken from the
// text under the right click (or from the selection), resolved against the
// directory of the shell (reported with OSC 7) and checked through SFTP.
// Terminal text comes from the remote side, so it is only used as data: it
// is never sent to a shell and every path goes through SFTP calls.

// fileRef is a remote file picked with "Copy file".
type fileRef struct {
	src   *Pane
	path  string
	size  int64 // bytes (for a folder, of all its files)
	isDir bool
	files int  // regular files inside a folder
	cut   bool // move on paste
}

// describe says what will be transferred: "app.conf (1.2 KiB)" or
// "logs (3 files, 4.0 MiB)".
func (f *fileRef) describe() string {
	if f.isDir {
		return dirDesc(f.name(), f.files, f.size)
	}
	return fmt.Sprintf("%s (%s)", f.name(), humanSize(f.size))
}

func (f *fileRef) name() string { return path.Base(f.path) }

type statusMsg string

type fileCopiedMsg struct {
	ref *fileRef
	err error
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
	go cleanStale(c)
	return c, nil
}

// baseDir is the directory file names are resolved against: the one the
// shell reported (OSC 7), else the one shown in the prompt, else home.
func (p *Pane) baseDir(c *sftp.Client) string {
	if d := p.Cwd(); d != "" {
		return d
	}
	home, err := c.Getwd()
	if err != nil {
		home = "/"
	}
	if d := p.promptCwd(); d != "" {
		if d == "~" || strings.HasPrefix(d, "~/") {
			return path.Join(home, strings.TrimPrefix(d, "~"))
		}
		return d
	}
	return home
}

// promptRe matches the usual bash prompts: "user@host:~/dir$ " (Debian,
// Ubuntu) and "[user@host ~/dir]$ " (Fedora, RHEL with a full path).
var promptRe = regexp.MustCompile(`^(?:\S+@[\w.-]+:|\[\S+@[\w.-]+ )(~[^\s\]]*|/[^\s\]]*)\]?[$#%>]`)

// promptCwd reads the directory from the prompt on the cursor line. The
// shell must be waiting at its prompt; the result is only a guess, which is
// why OSC 7 is preferred.
func (p *Pane) promptCwd() string {
	em := p.emu()
	if em.IsAltScreen() {
		return ""
	}
	sb, _, _ := p.geom()
	cy := em.CursorPosition().Y
	line := p.SelText(&Sel{Has: true, Start: Pos{sb + cy, 0}, End: Pos{sb + cy, 0}, Line: true})
	mt := promptRe.FindStringSubmatch(strings.TrimSpace(line))
	if mt == nil {
		return ""
	}
	if strings.HasPrefix(mt[1], "/") {
		return path.Clean(mt[1])
	}
	return mt[1]
}

// dirHint describes where a paste in this pane goes, for the menu.
func (p *Pane) dirHint() string {
	if d := p.Cwd(); d != "" {
		return d
	}
	if d := p.promptCwd(); d != "" {
		return d
	}
	return "~ " + T("file.untracked")
}

// tokenAt returns the run of non-blank characters at pos.
func (p *Pane) tokenAt(pos Pos) string {
	_, _, tok := p.tokenRange(pos)
	return tok
}

// tokenRange returns the columns and text of the non-blank run at pos.
func (p *Pane) tokenRange(pos Pos) (a, b int, tok string) {
	sb, w, h := p.geom()
	if pos.Line < 0 || pos.Line >= sb+h {
		return 0, 0, ""
	}
	blank := func(x int) bool {
		r := []rune(cellText(p.cellAbs(sb, pos.Line, x)))
		return len(r) == 0 || unicode.IsSpace(r[0])
	}
	if pos.Col < 0 || pos.Col >= w || blank(pos.Col) {
		return 0, 0, ""
	}
	a, b = pos.Col, pos.Col
	for a > 0 && !blank(a-1) {
		a--
	}
	for b < w-1 && !blank(b+1) {
		b++
	}
	return a, b, p.SelText(&Sel{Has: true, Start: Pos{pos.Line, a}, End: Pos{pos.Line, b}})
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

// resolvePath finds which candidate exists as a regular file (or, with
// allowDir, as a folder).
func resolvePath(c *sftp.Client, p *Pane, cands []string, allowDir ...bool) (string, os.FileInfo, error) {
	dirOK := len(allowDir) > 0 && allowDir[0]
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
			if dirOK {
				return full, fi, nil
			}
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
		full, fi, err := resolvePath(c, p, cands, true)
		if err != nil {
			return fileCopiedMsg{err: err}
		}
		ref := &fileRef{src: p, path: full, size: fi.Size(), isDir: fi.IsDir(), files: 1}
		if ref.isDir {
			send(statusMsg(T("file.scanning", ref.name())))
			if ref.files, ref.size, err = treeSize(remoteFS{c}, full); err != nil {
				return fileCopiedMsg{err: err}
			}
		}
		return fileCopiedMsg{ref: ref}
	}
}

// pasteFileCmd copies the picked file or folder into the folder of pane
// dst. An existing file is never replaced: the copy gets a numeric suffix.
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
		dir := dst.baseDir(dc)
		send(statusMsg(T("file.sending", ref.describe(), dir)))
		pr := startProgress(ref.name(), ref.size)
		target, err := copyTree(remoteFS{sc}, ref.path, remoteFS{dc}, dir, pr)
		pr.end()
		if needsSudo(err) {
			return needSudoMsg{p: dst, what: dir, retry: func(pw string) tea.Msg {
				pr := startProgress(ref.name(), ref.size)
				defer pr.end()
				target, err := dst.sudoPlace(pw, dir, ref.isDir, func(stage string) (string, error) {
					return copyTree(remoteFS{sc}, ref.path, remoteFS{dc}, stage, pr)
				})
				if err != nil {
					return sudoResult(dst, err)
				}
				return statusMsg(T("file.pasted", path.Base(target), dir))
			}}
		}
		if err != nil {
			return statusMsg(T("file.failed", err))
		}
		return statusMsg(T("file.pasted", path.Base(target), dir))
	}
}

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

// dirDesc is "name (N files, size)" with the right singular / plural.
func dirDesc(name string, files int, size int64) string {
	if files == 1 {
		return T("file.dirdesc1", name, humanSize(size))
	}
	return T("file.dirdesc", name, files, humanSize(size))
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

func (m *model) onFileCopied(msg fileCopiedMsg) tea.Cmd {
	if msg.err != nil {
		m.setStatus(T("file.failed", msg.err))
		return nil
	}
	m.fileClip = msg.ref
	if msg.ref.cut {
		// Not exported: a file manager would copy it and the original
		// would never be removed.
		m.setStatus(T("file.cutdone", msg.ref.describe()))
		return nil
	}
	m.setStatus(T("file.copied", msg.ref.describe()))
	return m.exportCmd(msg.ref)
}
