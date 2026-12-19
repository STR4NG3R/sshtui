package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"image/color"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type PaneState int

const (
	PaneIdle PaneState = iota
	PaneConnecting
	PaneConnected
	PaneDead
)

// paneEndMsg is delivered to the UI when a connection attempt or session ends.
type paneEndMsg struct {
	pane *Pane
	gen  int
	err  error
}

// Pane is one terminal: a virtual terminal emulator fed by an SSH session.
type Pane struct {
	ID     int // stable id, "%ID" for the control socket
	HostID string
	Title  string
	User   string // remote user name, for the sudo prompt

	mu      sync.Mutex
	em      *vt.SafeEmulator
	w, h    int
	state   PaneState
	gen     int
	client  *ssh.Client
	sess    *ssh.Session
	stdin   io.WriteCloser
	sudoPw  string // remote user's password for sudo, memory only
	sudoSet bool
	shell   string // login shell of the remote user, once known
	sftp    *sftp.Client
	cwd     atomic.Value // string, directory reported by the shell (OSC 7)

	hover   atomic.Pointer[hoverSpan] // file name under the mouse
	tracked atomic.Bool               // folder tracker already typed
	listing dirListing                // cached names of the shell folder

	Scroll int  // lines scrolled back (UI state)
	Sel    *Sel // selection / copy cursor (UI state)

	// mouseBits records which mouse-reporting modes the remote program enabled.
	mouseBits atomic.Int32

	dirty      atomic.Bool
	cache      []string
	cacheFocus bool
	cacheScrl  int
}

func (p *Pane) emu() *vt.SafeEmulator {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.em == nil {
		if p.w <= 0 {
			p.w, p.h = 80, 24
		}
		p.em = vt.NewSafeEmulator(p.w, p.h)
		p.em.SetScrollbackSize(scrollbackLines)
		p.em.SetCallbacks(vt.Callbacks{
			EnableMode:       func(md ansi.Mode) { p.mouseBits.Or(mouseBit(md)) },
			DisableMode:      func(md ansi.Mode) { p.mouseBits.And(^mouseBit(md)) },
			WorkingDirectory: func(s string) { p.setCwd(parseCwd(s)) },
		})
		em := p.em
		// The emulator answers terminal queries (cursor position, etc.) via
		// Read; forward those answers to the remote side.
		go func() {
			buf := make([]byte, 1024)
			for {
				n, err := em.Read(buf)
				if n > 0 {
					p.Write(buf[:n])
				}
				if err != nil {
					return
				}
			}
		}()
	}
	return p.em
}

func (p *Pane) State() PaneState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

func (p *Pane) setState(s PaneState) {
	p.mu.Lock()
	p.state = s
	p.mu.Unlock()
}

// Print writes a local message into the terminal (not sent to the remote).
func (p *Pane) Print(s string) {
	_, _ = p.emu().Write([]byte(strings.ReplaceAll(s, "\n", "\r\n")))
	p.dirty.Store(true)
}

func (p *Pane) Write(b []byte) {
	p.mu.Lock()
	in := p.stdin
	p.mu.Unlock()
	if in != nil {
		_, _ = in.Write(b)
	}
}

func (p *Pane) Resize(w, h int) {
	if w < 1 || h < 1 {
		return
	}
	p.mu.Lock()
	if p.w == w && p.h == h && p.em != nil {
		p.mu.Unlock()
		return
	}
	p.w, p.h = w, h
	em, sess := p.em, p.sess
	p.mu.Unlock()
	if em != nil {
		em.Resize(w, h)
	}
	if sess != nil {
		_ = sess.WindowChange(h, w)
	}
	p.dirty.Store(true)
}

type paneWriter struct{ p *Pane }

func (w paneWriter) Write(b []byte) (int, error) {
	n, err := w.p.emu().Write(b)
	w.p.hover.Store(nil)
	w.p.dirty.Store(true)
	if err != nil {
		return len(b), nil
	}
	return n, nil
}

// Connect starts an asynchronous SSH connection. password is already
// decrypted and only lives in memory for the duration of the handshake.
func (p *Pane) Connect(h Host, password string, send func(any)) {
	p.Close()
	p.emu()
	p.mu.Lock()
	p.gen++
	gen := p.gen
	p.state = PaneConnecting
	p.mouseBits.Store(0)
	p.cwd.Store("")
	p.tracked.Store(false)
	w, hh := p.w, p.h
	p.Title = h.Name
	p.User = h.User
	p.mu.Unlock()
	p.Scroll = 0
	p.Print(T("pane.connecting", h.Target()) + "\n")

	go func() {
		err := p.run(h, password, gen, w, hh)
		send(paneEndMsg{pane: p, gen: gen, err: err})
	}()
}

func (p *Pane) stale(gen int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gen != gen
}

func (p *Pane) run(h Host, password string, gen, w, hh int) error {
	auth := authMethods(h, password)
	hk, check, err := hostKeyCallback(p)
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(h.Addr, itoa(h.Port))
	cfg := &ssh.ClientConfig{
		User:            h.User,
		Auth:            auth,
		HostKeyCallback: hk,
		Timeout:         15 * time.Second,
		// Ask for the key types already in known_hosts. Without this the
		// server may offer another type (e.g. ECDSA when only Ed25519 is
		// known) and the check reports a false "key mismatch".
		HostKeyAlgorithms: knownAlgorithms(check, addr),
	}
	client, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		return connError{err}
	}
	defer client.Close()
	if p.stale(gen) {
		return errStale
	}
	sess, err := client.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 38400, ssh.TTY_OP_OSPEED: 38400}
	// Use the current size (it may have changed while connecting).
	p.mu.Lock()
	w, hh = p.w, p.h
	p.mu.Unlock()
	if err := sess.RequestPty("xterm-256color", hh, w, modes); err != nil {
		return err
	}
	in, err := sess.StdinPipe()
	if err != nil {
		return err
	}
	sess.Stdout = paneWriter{p}
	sess.Stderr = paneWriter{p}
	if err := sess.Shell(); err != nil {
		return err
	}

	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return errStale
	}
	p.client, p.sess, p.stdin, p.state = client, sess, in, PaneConnected
	p.mu.Unlock()
	p.dirty.Store(true)

	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				_, _, _ = client.SendRequest("keepalive@openssh.com", true, nil)
			}
		}
	}()

	err = sess.Wait()
	var ee *ssh.ExitError
	if err == nil || errors.Is(err, io.EOF) {
		return nil
	}
	if errors.As(err, &ee) && ee.ExitStatus() == 0 {
		return nil
	}
	return err
}

var (
	copyCursorFg = color.RGBA{0, 0, 0, 255}
	copyCursorBg = color.RGBA{255, 189, 46, 255}
)

var errStale = errors.New("stale connection")

// connError marks failures that happened before the shell started.
type connError struct{ error }

func (p *Pane) Close() {
	p.mu.Lock()
	p.gen++
	sess, client, in, sc := p.sess, p.client, p.stdin, p.sftp
	p.sess, p.client, p.stdin, p.sftp = nil, nil, nil, nil
	p.sudoPw, p.sudoSet, p.shell = "", false, ""
	p.state = PaneIdle
	p.mu.Unlock()
	if sc != nil {
		_ = sc.Close()
	}
	if in != nil {
		_ = in.Close()
	}
	if sess != nil {
		_ = sess.Close()
	}
	if client != nil {
		_ = client.Close()
	}
}

// Destroy releases everything, including the emulator.
func (p *Pane) Destroy() {
	p.Close()
	p.mu.Lock()
	em := p.em
	p.em = nil
	p.mu.Unlock()
	if em != nil {
		_ = em.Close()
	}
}

// markEnded is called by the UI after paneEndMsg; it prints the reason.
func (p *Pane) markEnded(err error) {
	p.mu.Lock()
	p.sess, p.client, p.stdin, p.sftp = nil, nil, nil, nil
	p.sudoPw, p.sudoSet, p.shell = "", false, ""
	p.state = PaneDead
	p.mu.Unlock()
	var msg string
	var ce connError
	switch {
	case errors.As(err, &ce):
		msg = T("pane.failed", ce.error)
		if strings.Contains(ce.Error(), "knownhosts") {
			msg = T("pane.hostkey", ce.error)
		}
	default:
		msg = T("pane.closed", err)
	}
	p.Print("\n\x1b[31m" + msg + "\x1b[m\n" + T("pane.reconnect") + "\n")
}

// ---- authentication and host keys ----

func expandHome(path string) string {
	if strings.HasPrefix(path, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}

func loadSigner(path, passphrase string) (ssh.Signer, error) {
	b, err := os.ReadFile(expandHome(path))
	if err != nil {
		return nil, err
	}
	s, err := ssh.ParsePrivateKey(b)
	if err == nil {
		return s, nil
	}
	var pm *ssh.PassphraseMissingError
	if errors.As(err, &pm) && passphrase != "" {
		return ssh.ParsePrivateKeyWithPassphrase(b, []byte(passphrase))
	}
	return nil, err
}

func authMethods(h Host, password string) []ssh.AuthMethod {
	var out []ssh.AuthMethod
	var signers []ssh.Signer
	if h.KeyPath != "" {
		if s, err := loadSigner(h.KeyPath, password); err == nil {
			signers = append(signers, s)
		}
	} else if home, err := os.UserHomeDir(); err == nil {
		for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
			if s, err := loadSigner(filepath.Join(home, ".ssh", n), ""); err == nil {
				signers = append(signers, s)
			}
		}
	}
	if len(signers) > 0 {
		out = append(out, ssh.PublicKeys(signers...))
	}
	if password != "" {
		out = append(out, ssh.Password(password))
		out = append(out, ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
			ans := make([]string, len(qs))
			for i := range ans {
				ans[i] = password
			}
			return ans, nil
		}))
	}
	return out
}

var knownHostsMu sync.Mutex

// hostKeyCallback implements trust-on-first-use against ~/.ssh/known_hosts.
// Unknown hosts are added; changed keys are rejected.
func hostKeyCallback(p *Pane) (ssh.HostKeyCallback, ssh.HostKeyCallback, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}
	dir := filepath.Join(home, ".ssh")
	path := filepath.Join(dir, "known_hosts")
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0o600); err == nil {
		f.Close()
	}
	cb, err := knownhosts.New(path)
	if err != nil {
		return nil, nil, err
	}
	return func(host string, remote net.Addr, key ssh.PublicKey) error {
		knownHostsMu.Lock()
		defer knownHostsMu.Unlock()
		err := cb(host, remote, key)
		var ke *knownhosts.KeyError
		if errors.As(err, &ke) && len(ke.Want) == 0 {
			f, ferr := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
			if ferr != nil {
				return ferr
			}
			defer f.Close()
			line := knownhosts.Line([]string{knownhosts.Normalize(host)}, key)
			if _, ferr := fmt.Fprintln(f, line); ferr != nil {
				return ferr
			}
			p.Print("\x1b[33m" + T("pane.newhostkey") + " (" + ssh.FingerprintSHA256(key) + ")\x1b[m\n")
			return nil
		}
		return err
	}, cb, nil
}

// knownAlgorithms lists the host key algorithms matching the keys stored in
// known_hosts for addr, or nil (library default) when the host is unknown.
func knownAlgorithms(check ssh.HostKeyCallback, addr string) []string {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil
	}
	probe, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil
	}
	// A random key is never known: the error lists the keys that are.
	err = check(addr, &net.TCPAddr{IP: net.IPv4zero}, probe.PublicKey())
	var ke *knownhosts.KeyError
	if !errors.As(err, &ke) || len(ke.Want) == 0 {
		return nil
	}
	var algos []string
	seen := map[string]bool{}
	addAlg := func(a string) {
		if !seen[a] {
			seen[a] = true
			algos = append(algos, a)
		}
	}
	for _, k := range ke.Want {
		switch t := k.Key.Type(); t {
		case ssh.KeyAlgoRSA:
			addAlg(ssh.KeyAlgoRSASHA512)
			addAlg(ssh.KeyAlgoRSASHA256)
			addAlg(ssh.KeyAlgoRSA)
		default:
			addAlg(t)
		}
	}
	return algos
}

// ---- rendering ----

// RenderLines returns exactly h lines of exactly w visible columns.
func (p *Pane) RenderLines(focused bool) []string {
	em := p.emu()
	p.mu.Lock()
	w, h := p.w, p.h
	scroll := p.Scroll
	p.mu.Unlock()
	if p.dirty.Swap(false) || p.cache == nil || len(p.cache) != h || p.cacheFocus != focused || p.cacheScrl != scroll {
		p.cache = renderEmu(em, w, h, scroll, focused && scroll == 0, p.Sel, p.hover.Load())
		p.cacheFocus, p.cacheScrl = focused, scroll
	}
	return p.cache
}

// MaxScroll is the number of scrollback lines available.
func (p *Pane) MaxScroll() int {
	em := p.emu()
	if em.IsAltScreen() {
		return 0
	}
	return em.ScrollbackLen()
}

func renderEmu(em *vt.SafeEmulator, w, h, scroll int, cursor bool, sel *Sel, hov *hoverSpan) []string {
	sbLen := 0
	if !em.IsAltScreen() {
		sbLen = em.ScrollbackLen()
	}
	scroll = clamp(scroll, 0, sbLen)
	cpos := em.CursorPosition()
	showCursor := cursor && !em.CursorHidden()
	lines := make([]string, h)
	var b strings.Builder
	for r := 0; r < h; r++ {
		b.Reset()
		idx := sbLen - scroll + r
		var prev *uv.Style
		for x := 0; x < w; x++ {
			var c *uv.Cell
			if idx < sbLen {
				c = em.ScrollbackCellAt(x, idx)
			} else {
				c = em.CellAt(x, idx-sbLen)
			}
			content := " "
			var st uv.Style
			width := 1
			if c != nil {
				st = c.Style
				if c.Content != "" {
					content = c.Content
				}
				if c.Width > 1 {
					width = c.Width
				}
			}
			if hov != nil && hov.Line == idx && x >= hov.A && x <= hov.B {
				st.Fg, st.Underline = hoverStyle.Fg, hoverStyle.Underline
			}
			if showCursor && idx >= sbLen && idx-sbLen == cpos.Y && x == cpos.X {
				st.Attrs ^= uv.AttrReverse
			}
			if sel != nil {
				if sel.contains(idx, x) {
					st.Attrs ^= uv.AttrReverse
				}
				if sel.Cursor != nil && sel.Cursor.Line == idx && sel.Cursor.Col == x {
					// copy-mode cursor: bright block, visible inside a selection too
					st.Attrs &^= uv.AttrReverse
					st.Fg, st.Bg = copyCursorFg, copyCursorBg
				}
			}
			if x+width > w {
				content, width = " ", 1
			}
			if prev == nil || !prev.Equal(&st) {
				b.WriteString("\x1b[m")
				if !st.IsZero() {
					b.WriteString(st.String())
				}
				s := st
				prev = &s
			}
			b.WriteString(content)
			x += width - 1
		}
		b.WriteString("\x1b[m")
		lines[r] = b.String()
	}
	return lines
}

func (p *Pane) size() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.w, p.h
}

func mouseBit(m ansi.Mode) int32 {
	switch m {
	case ansi.ModeMouseX10:
		return 1
	case ansi.ModeMouseNormal:
		return 2
	case ansi.ModeMouseHighlight:
		return 4
	case ansi.ModeMouseButtonEvent:
		return 8
	case ansi.ModeMouseAnyEvent:
		return 16
	}
	return 0
}

// MouseReporting tells whether the remote program asked for mouse events.
func (p *Pane) MouseReporting() bool { return p.mouseBits.Load() != 0 }
