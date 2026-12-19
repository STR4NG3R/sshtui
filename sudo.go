package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pkg/sftp"
)

// sudo for files the SSH user cannot read or write (/etc/...). When an
// operation fails with "permission denied", sshtui asks for the password of
// the remote user and repeats it through "sudo -S" on an exec channel of the
// same connection. The password goes only on stdin, is kept in memory for
// that pane until it disconnects, and is never saved.
//
// File data never goes through sudo's stdin: content is staged with SFTP in
// a private file or folder in the remote home, and root only copies or moves
// it. That way a cached sudo timestamp or NOPASSWD (when sudo does not read
// the password line) cannot mix the password into a file.

var errBadSudo = errors.New("bad sudo password")

// srcErr marks errors reading the source of a copy: sudo on the target
// would not help with those.
type srcErr struct{ err error }

func (e srcErr) Error() string { return e.err.Error() }
func (e srcErr) Unwrap() error { return e.err }

// isPermission reports a "permission denied" from SFTP or the OS. It only
// looks at error codes: matching the text could be fooled by a file name.
func isPermission(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrPermission) || errors.Is(err, sftp.ErrSSHFxPermissionDenied) {
		return true
	}
	var se *sftp.StatusError
	if !errors.As(err, &se) {
		return false
	}
	if se.FxCode() == sftp.ErrSSHFxPermissionDenied {
		return true
	}
	// Some servers send a generic failure with the OS message, which ends
	// with the error text ("rename a b: permission denied").
	return se.FxCode() == sftp.ErrSSHFxFailure && strings.HasSuffix(strings.ToLower(se.Error()), `: permission denied" (ssh_fx_failure)`)
}

// needsSudo is a permission error on the target side.
func needsSudo(err error) bool {
	var s srcErr
	return isPermission(err) && !errors.As(err, &s)
}

func (p *Pane) sudoPassword() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sudoPw, p.sudoSet
}

func (p *Pane) setSudoPassword(pw string) {
	p.mu.Lock()
	p.sudoPw, p.sudoSet = pw, true
	p.mu.Unlock()
}

func (p *Pane) clearSudo() {
	p.mu.Lock()
	p.sudoPw, p.sudoSet = "", false
	p.mu.Unlock()
}

// sudoRun runs args as root on the pane's server. stdout may be nil.
func (p *Pane) sudoRun(pw string, stdout io.Writer, args ...string) error {
	p.mu.Lock()
	client := p.client
	p.mu.Unlock()
	if client == nil {
		return errors.New(T("file.notconnected"))
	}
	sess, err := client.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()
	// Scripts are written on several lines for reading; the command line
	// must be one line.
	if len(args) > 2 && args[0] == "sh" && args[1] == "-c" {
		args = append([]string(nil), args...)
		args[2] = strings.ReplaceAll(args[2], "\n", "; ")
	}
	q := make([]string, len(args))
	for i, a := range args {
		if !shellSafe(a) {
			return errors.New(T("sudo.badname"))
		}
		q[i] = shellQuote(a)
	}
	var stderr bytes.Buffer
	sess.Stdin = strings.NewReader(pw + "\n")
	if stdout == nil {
		stdout = io.Discard
	}
	sess.Stdout, sess.Stderr = stdout, &stderr
	// "env" because csh does not understand VAR=value before a command.
	err = sess.Run("env LC_ALL=C sudo -S -p '' -- " + strings.Join(q, " "))
	if err == nil {
		return nil
	}
	e := stderr.String()
	for _, l := range strings.Split(e, "\n") {
		// only sudo's own lines: a file name in an rm error could say anything
		if !strings.HasPrefix(l, "sudo:") && l != "Sorry, try again." {
			continue
		}
		for _, s := range []string{"incorrect password", "Sorry, try again", "no password was provided", "a password is required"} {
			if strings.Contains(l, s) {
				return errBadSudo
			}
		}
	}
	if e = strings.TrimSpace(e); e != "" {
		if i := strings.LastIndexByte(e, '\n'); i >= 0 {
			e = e[i+1:]
		}
		return errors.New(e)
	}
	return err
}

// needSudoMsg asks the UI for the sudo password (unless the pane has it)
// and then runs retry with it.
type needSudoMsg struct {
	p     *Pane
	what  string
	retry func(pw string) tea.Msg
}

type sudoBadMsg struct{ p *Pane }

// sudoResult turns an error of a sudo retry into a message.
func sudoResult(p *Pane, err error) tea.Msg {
	if errors.Is(err, errBadSudo) {
		return sudoBadMsg{p}
	}
	return statusMsg(T("file.failed", err))
}

func (m *model) onNeedSudo(msg needSudoMsg) tea.Cmd {
	what := cleanText(msg.what)
	run := func(pw string) tea.Cmd {
		return func() tea.Msg {
			send(statusMsg(T("sudo.running")))
			return msg.retry(pw)
		}
	}
	if pw, ok := msg.p.sudoPassword(); ok {
		return run(pw)
	}
	if m.opts.headless {
		m.setStatus(T("file.failed", T("sudo.headless")))
		return nil
	}
	m.menu = nil
	return m.openInput(T("sudo.prompt", what, cleanText(msg.p.User), cleanText(msg.p.Title)), true, "", func(pw string) tea.Cmd {
		msg.p.setSudoPassword(pw)
		return run(pw)
	})
}

func (m *model) onSudoBad(msg sudoBadMsg) {
	msg.p.clearSudo()
	m.setStatus(T("sudo.bad"))
}

// limitWriter fails once more than n bytes are written.
type limitWriter struct {
	w      io.Writer
	n, max int64
}

func (l *limitWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > l.n {
		return 0, errors.New(T("edit.toobig", humanSize(l.max)))
	}
	l.n -= int64(len(b))
	return l.w.Write(b)
}

// sudoRead returns the content of a remote file read as root.
// Only regular files: a FIFO would block cat forever.
func (p *Pane) sudoRead(pw, file string, max int64) ([]byte, error) {
	if !path.IsAbs(file) {
		return nil, errors.New(T("sudo.badname"))
	}
	var b bytes.Buffer
	err := p.sudoRun(pw, &limitWriter{&b, max, max}, "sh", "-c",
		`[ -f "$1" ] || { echo "not a regular file: $1" >&2; exit 1; }; exec cat -- "$1"`, "sh", file)
	return b.Bytes(), err
}

// stageDir creates a private folder (0700) in the remote home. It fails if
// the mode cannot be set, so root's files are never staged readable.
func stageDir(c *sftp.Client) (string, error) {
	home, err := c.Getwd()
	if err != nil {
		return "", err
	}
	for i := 0; i < 1000; i++ {
		s := path.Join(home, uniqueName(stagePrefix, i, true))
		if err := c.Mkdir(s); err != nil {
			if _, serr := c.Lstat(s); serr != nil {
				return "", err
			}
			continue
		}
		fi, err := c.Lstat(s)
		if cerr := c.Chmod(s, 0o700); cerr != nil || err != nil || !fi.IsDir() {
			_ = c.RemoveDirectory(s)
			return "", errors.New(T("sudo.nostage"))
		}
		if fi, err := c.Lstat(s); err != nil || fi.Mode().Perm() != 0o700 {
			_ = c.RemoveDirectory(s)
			return "", errors.New(T("sudo.nostage"))
		}
		return s, nil
	}
	return "", errors.New(T("file.toomany"))
}

const stagePrefix = ".sshtui-stage"

// cleanStale removes staging folders left by a dropped connection.
func cleanStale(c *sftp.Client) {
	home, err := c.Getwd()
	if err != nil {
		return
	}
	ents, err := c.ReadDir(home)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.IsDir() && strings.HasPrefix(e.Name(), stagePrefix) && time.Since(e.ModTime()) > 24*time.Hour {
			_ = removeTree(c, path.Join(home, e.Name()))
		}
	}
}

// freeName returns dir/name or dir/name (N) that does not exist yet.
func freeName(c *sftp.Client, dir, name string, isDir bool) string {
	for i := 0; i < 1000; i++ {
		t := path.Join(dir, uniqueName(name, i, isDir))
		if _, err := c.Lstat(t); err != nil {
			return t
		}
	}
	return path.Join(dir, name)
}

// moveScript moves $1 to $2 as root, never replacing anything, and gives
// it the owner $3 if set. The move goes first into a new root-owned folder
// next to the target (where nobody else can touch it while chown runs);
// the last rename uses "mv -T" where GNU mv has it, so a folder created at
// $2 meanwhile is not moved into.
const moveScript = `set -e
if [ -e "$2" ] || [ -L "$2" ]; then echo "already exists: $2" >&2; exit 1; fi
t=$(mktemp -d "$(dirname -- "$2")/.sshtui.XXXXXX")
trap 'rm -rf -- "$t"' EXIT
mv -- "$1" "$t/x"
if [ -n "$3" ]; then chown -R -h -- "$3" "$t/x"; fi
T=; if mv --version >/dev/null 2>&1; then T=-T; fi
mv -n $T -- "$t/x" "$2"
if [ -e "$t/x" ] || [ -L "$t/x" ]; then echo "already exists: $2" >&2; mv -- "$t/x" "$1"; exit 1; fi`

// sudoPlace stages a copy with fill (into a private folder in the remote
// home, with SFTP), then moves it into dir as root, owned like dir.
func (p *Pane) sudoPlace(pw, dir string, isDir bool, fill func(stage string) (string, error)) (string, error) {
	c, err := p.sftpClient()
	if err != nil {
		return "", err
	}
	stage, err := stageDir(c)
	if err != nil {
		return "", err
	}
	defer removeTree(c, stage) //nolint:errcheck // best effort
	staged, err := fill(stage)
	if err != nil {
		return "", err
	}
	if !path.IsAbs(dir) {
		return "", errors.New(T("sudo.badname"))
	}
	target := freeName(c, dir, path.Base(staged), isDir)
	owner := ""
	if fi, err := c.Stat(dir); err == nil {
		if st, ok := fi.Sys().(*sftp.FileStat); ok {
			owner = fmt.Sprintf("%d:%d", st.UID, st.GID)
		}
	}
	return target, p.sudoRun(pw, nil, "sh", "-c", moveScript, "sh", staged, target, owner)
}

// sudoWrite replaces the content of file with the local file, as root. It
// writes in place ("cat >"), so the owner, mode and inode stay.
func (p *Pane) sudoWrite(pw, file, local string) error {
	if !path.IsAbs(file) {
		return errors.New(T("sudo.badname"))
	}
	c, err := p.sftpClient()
	if err != nil {
		return err
	}
	stage, err := stageDir(c)
	if err != nil {
		return err
	}
	defer removeTree(c, stage) //nolint:errcheck // best effort
	tmp := path.Join(stage, "content")
	f, err := c.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	if err := copyLocal(f, local); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// In place (owner, mode and inode stay), only into a regular file that
	// is not a symlink, and with a backup until the write worked, so a full
	// disk does not leave a truncated config.
	return p.sudoRun(pw, nil, "sh", "-c", `set -e
if [ ! -f "$2" ] || [ -L "$2" ]; then echo "not a regular file: $2" >&2; exit 1; fi
b="$2.sshtui-bak"
if [ -e "$b" ] || [ -L "$b" ]; then echo "backup exists: $b" >&2; exit 1; fi
cp -p -- "$2" "$b"
cat -- "$1" > "$2"
rm -f -- "$b"`, "sh", tmp, file)
}
