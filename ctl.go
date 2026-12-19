package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Control socket: lets another program (a script, an AI agent) drive a
// running sshtui the way tmux clients drive a tmux server. Each instance
// with control enabled listens on <dir>/<pid>.sock; the "sshtui <command>"
// client side is in ctlclient.go.
//
// Anyone who can open the socket can type into every connected shell, so
// the folder is private (0700) and the socket 0600, and control is off in
// the interactive TUI unless --control is given.
//
// Protocol: one JSON request per line, one JSON response per line.

type ctlReq struct {
	Cmd     string   `json:"cmd"`
	Target  string   `json:"target,omitempty"`
	Args    []string `json:"args,omitempty"`
	Literal bool     `json:"literal,omitempty"` // send-keys -l
	Escapes bool     `json:"escapes,omitempty"` // capture-pane -e
	Start   string   `json:"start,omitempty"`   // capture-pane -S
	All     bool     `json:"all,omitempty"`     // list-panes -a
	Name    string   `json:"name,omitempty"`    // new-tab -n, rename-tab
	Horiz   bool     `json:"horiz,omitempty"`   // split-window -h
	From    int      `json:"from,omitempty"`    // capture-pane from this absolute line (used by run)
}

type ctlPane struct {
	ID      int    `json:"id"`     // stable: %ID
	Target  string `json:"target"` // tab.pane, 1-based as shown on screen
	Tab     int    `json:"tab"`
	Index   int    `json:"index"`
	Host    string `json:"host"`
	HostID  string `json:"host_id"`
	State   string `json:"state"`
	Cwd     string `json:"cwd,omitempty"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Active  bool   `json:"active"` // focused pane of the active tab
	Idle    bool   `json:"idle"`   // a shell waits at an empty prompt
	AltScr  bool   `json:"alt_screen"`
	CursorX int    `json:"cursor_x"`
	CursorY int    `json:"cursor_y"`
	History int    `json:"history"` // lines in the scrollback (absolute line of the screen top)
}

type ctlTab struct {
	Index  int    `json:"index"`
	Name   string `json:"name"`
	Panes  int    `json:"panes"`
	Active bool   `json:"active"`
}

type ctlHost struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Addr string `json:"addr"`
	Port int    `json:"port"`
	User string `json:"user"`
}

type ctlResp struct {
	OK       bool      `json:"ok"`
	Error    string    `json:"error,omitempty"`
	Text     string    `json:"text,omitempty"`
	Pane     *ctlPane  `json:"pane,omitempty"`
	Panes    []ctlPane `json:"panes,omitempty"`
	Tabs     []ctlTab  `json:"tabs,omitempty"`
	Hosts    []ctlHost `json:"hosts,omitempty"`
	Sessions []string  `json:"sessions,omitempty"`
}

// ctlMsg carries a request into the Bubble Tea loop, so it is handled on
// the UI goroutine like a key press.
type ctlMsg struct {
	req     ctlReq
	reply   chan ctlResp
	expired *atomic.Bool // the client stopped waiting: do not run it
}

// ctlDir is the private folder of the control sockets.
func ctlDir() string {
	if d := os.Getenv("SSHTUI_CONTROL_DIR"); d != "" {
		return d
	}
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" && runtime.GOOS != "windows" {
		return filepath.Join(d, "sshtui")
	}
	return filepath.Join(os.TempDir(), "sshtui-"+strconv.Itoa(os.Getuid()))
}

// ensureCtlDir creates the folder (0700) and checks it is ours, private
// and not a symlink: in a shared /tmp another user could have made it first.
func ensureCtlDir() (string, error) {
	d := ctlDir()
	created := false
	if _, err := os.Lstat(d); os.IsNotExist(err) {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return "", err
		}
		created = true
	}
	if err := checkCtlDir(d); err != nil {
		if !created || runtime.GOOS == "windows" {
			return "", err
		}
		if err := os.Chmod(d, 0o700); err != nil { // umask may have widened it
			return "", err
		}
		return d, checkCtlDir(d)
	}
	return d, nil
}

// checkCtlDir: a real folder, ours, mode 0700. Clients run it too, so they
// never talk to a socket another user put there.
func checkCtlDir(d string) error {
	fi, err := os.Lstat(d)
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a folder", d)
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	if !ownedByMe(fi) {
		return fmt.Errorf("%s belongs to another user", d)
	}
	if fi.Mode().Perm() != 0o700 {
		return fmt.Errorf("%s must have mode 0700 (it has %o)", d, fi.Mode().Perm())
	}
	return nil
}

var sockName = regexp.MustCompile(`^[0-9]+\.sock$`)

// isOurSocket: a socket file named <pid>.sock owned by us.
func isOurSocket(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && sockName.MatchString(filepath.Base(p)) && fi.Mode()&os.ModeSocket != 0 &&
		(runtime.GOOS == "windows" || ownedByMe(fi))
}

// startControl listens on the socket of this process and forwards requests
// to the program. It returns the socket path and a function that removes it.
func startControl() (string, func(), error) {
	d, err := ensureCtlDir()
	if err != nil {
		return "", nil, err
	}
	cleanStaleSockets(d)
	sock := filepath.Join(d, strconv.Itoa(os.Getpid())+".sock")
	if isOurSocket(sock) {
		if c, err := net.DialTimeout("unix", sock, 300*time.Millisecond); err == nil {
			c.Close()
			return "", nil, fmt.Errorf("%s is in use", sock)
		}
		_ = os.Remove(sock)
	}
	ln, err := listenPrivate(sock)
	if err != nil {
		return "", nil, err
	}
	_ = os.Chmod(sock, 0o600)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serveCtl(c)
		}
	}()
	return sock, func() { ln.Close(); _ = os.Remove(sock) }, nil
}

// cleanStaleSockets removes sockets of instances that are gone: only our
// own <pid>.sock files that refuse connections.
func cleanStaleSockets(d string) {
	ents, _ := os.ReadDir(d)
	for _, e := range ents {
		p := filepath.Join(d, e.Name())
		if !isOurSocket(p) {
			continue
		}
		c, err := net.DialTimeout("unix", p, 300*time.Millisecond)
		if err == nil {
			c.Close()
			continue
		}
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(p)
		}
	}
}

func serveCtl(c net.Conn) {
	defer c.Close()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	enc := json.NewEncoder(c)
	for {
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Minute))
		if !sc.Scan() {
			return
		}
		var req ctlReq
		resp := ctlResp{}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			resp.Error = "bad request: " + err.Error()
		} else {
			reply := make(chan ctlResp, 1)
			expired := &atomic.Bool{}
			// send blocks while the UI is busy (e.g. the sudo prompt of the
			// vault), so it runs aside; a late request is dropped, never
			// run after the client was told it failed.
			go send(ctlMsg{req: req, reply: reply, expired: expired})
			select {
			case resp = <-reply:
			case <-time.After(10 * time.Second):
				expired.Store(true)
				resp.Error = "timeout: sshtui is busy (a dialog or the sudo prompt is open?); nothing was done"
			}
		}
		if enc.Encode(resp) != nil {
			return
		}
	}
}

// maxCapture bounds capture-pane -S - (a 100000-line history is large).
const maxCapture = 20000

// ------------------------------------------------------------ handling

func (m *model) onCtl(msg ctlMsg) tea.Cmd {
	if msg.expired != nil && msg.expired.Load() {
		return nil
	}
	resp, cmd := m.ctl(msg.req)
	msg.reply <- resp
	return cmd
}

// readOnlyCtl commands only look; the others change the layout or type.
var readOnlyCtl = map[string]bool{
	"list-panes": true, "list-tabs": true, "list-hosts": true, "list-sessions": true, "capture-pane": true,
}

func ctlErr(format string, a ...any) ctlResp {
	return ctlResp{Error: fmt.Sprintf(format, a...)}
}

// ctl runs one request. It must only be called on the UI goroutine.
func (m *model) ctl(r ctlReq) (ctlResp, tea.Cmd) {
	if !readOnlyCtl[r.Cmd] && r.Cmd != "kill-server" {
		switch m.mode {
		case modeTerm, modeHosts, modeSessions:
		default:
			return ctlErr("busy: a dialog is open on the sshtui screen"), nil
		}
		// The layout may change under these: drop them like a click would.
		m.exitCopy()
		m.menu, m.fwd, m.msel, m.moving, m.drag = nil, nil, nil, nil, nil
	}
	switch r.Cmd {
	case "list-panes":
		return ctlResp{OK: true, Panes: m.ctlPanes(r)}, nil
	case "list-tabs":
		var tabs []ctlTab
		for i, t := range m.tabs {
			tabs = append(tabs, ctlTab{Index: i + 1, Name: t.Name, Panes: len(t.Root.Leaves()), Active: i == m.active})
		}
		return ctlResp{OK: true, Tabs: tabs}, nil
	case "list-hosts":
		var hs []ctlHost
		for _, h := range m.store.Hosts {
			hs = append(hs, ctlHost{ID: h.ID, Name: h.Name, Addr: h.Addr, Port: h.Port, User: h.User})
		}
		return ctlResp{OK: true, Hosts: hs}, nil
	case "list-sessions":
		var names []string
		for _, s := range m.store.Sessions {
			if s.Name != lastSessionName {
				names = append(names, s.Name)
			}
		}
		sort.Strings(names)
		return ctlResp{OK: true, Sessions: names}, nil
	case "capture-pane":
		_, _, l, err := m.ctlTarget(r.Target)
		if err != nil {
			return ctlErr("%v", err), nil
		}
		text, err := capturePane(l.Pane, r.Start, r.Escapes)
		if r.From > 0 {
			text, err = captureFrom(l.Pane, r.From)
		}
		if err != nil {
			return ctlErr("%v", err), nil
		}
		info := m.paneInfo(m.tabIndexOf(l), l)
		return ctlResp{OK: true, Text: text, Pane: &info}, nil
	case "send-keys":
		_, _, l, err := m.ctlTarget(r.Target)
		if err != nil {
			return ctlErr("%v", err), nil
		}
		if l.Pane.State() != PaneConnected {
			return ctlErr("pane %%%d is not connected (%s)", l.Pane.ID, stateName(l.Pane.State())), nil
		}
		if err := sendKeys(l.Pane, r.Args, r.Literal); err != nil {
			return ctlErr("%v", err), nil
		}
		l.Pane.Scroll = 0
		m.agentNote(T("ctl.keys", l.Pane.ID))
		return ctlResp{OK: true}, nil
	case "new-tab":
		h, err := m.ctlHost(r.Args)
		if err != nil {
			return ctlErr("%v", err), nil
		}
		cmd := m.newTab(h.ID)
		t := m.currentTab()
		if t.Focus.Pane.State() == PaneDead {
			return ctlErr("%s", T("ctl.headlessunlock")), nil
		}
		if r.Name != "" {
			t.Name = r.Name
		}
		info := m.paneInfo(m.active, t.Focus)
		m.agentNote(T("ctl.newtab", h.Name))
		return ctlResp{OK: true, Pane: &info}, cmd
	case "split-window":
		ti, t, l, err := m.ctlTarget(r.Target)
		if err != nil {
			return ctlErr("%v", err), nil
		}
		hostID := l.Pane.HostID
		if len(r.Args) > 0 {
			h, err := m.ctlHost(r.Args)
			if err != nil {
				return ctlErr("%v", err), nil
			}
			hostID = h.ID
		}
		m.active, t.Focus = ti, l
		dir := DirV
		if r.Horiz {
			dir = DirH
		}
		if !l.CanSplit(dir) {
			return ctlErr("no room to split pane %%%d", l.Pane.ID), nil
		}
		srcID := l.Pane.ID // Split turns l into an inner node
		cmd := m.split(dir, hostID)
		info := m.paneInfo(m.active, t.Focus)
		m.agentNote(T("ctl.split", srcID))
		return ctlResp{OK: true, Pane: &info}, cmd
	case "select-pane":
		ti, t, l, err := m.ctlTarget(r.Target)
		if err != nil {
			return ctlErr("%v", err), nil
		}
		m.exitCopy()
		m.active, t.Focus = ti, l
		m.relayout()
		return ctlResp{OK: true}, nil
	case "select-tab":
		ti, _, _, err := m.ctlTarget(r.Target)
		if err != nil {
			return ctlErr("%v", err), nil
		}
		m.exitCopy()
		m.active = ti
		m.relayout()
		return ctlResp{OK: true}, nil
	case "rename-tab":
		_, t, _, err := m.ctlTarget(r.Target)
		if err != nil {
			return ctlErr("%v", err), nil
		}
		if strings.TrimSpace(r.Name) == "" {
			return ctlErr("empty name"), nil
		}
		t.Name = r.Name
		m.autosave()
		return ctlResp{OK: true}, nil
	case "kill-pane":
		ti, _, l, err := m.ctlTarget(r.Target)
		if err != nil {
			return ctlErr("%v", err), nil
		}
		m.agentNote(T("ctl.killpane", l.Pane.ID))
		m.closeLeaf(ti, l)
		return ctlResp{OK: true}, nil
	case "kill-tab":
		ti, _, _, err := m.ctlTarget(r.Target)
		if err != nil {
			return ctlErr("%v", err), nil
		}
		m.closeTabAt(ti, true)
		return ctlResp{OK: true}, nil
	case "reconnect":
		_, _, l, err := m.ctlTarget(r.Target)
		if err != nil {
			return ctlErr("%v", err), nil
		}
		if l.Pane.State() == PaneConnecting {
			return ctlErr("pane %%%d is connecting", l.Pane.ID), nil
		}
		return ctlResp{OK: true}, m.startPanes(l.Pane)
	case "save-session":
		if len(r.Args) != 1 || strings.TrimSpace(r.Args[0]) == "" || r.Args[0] == lastSessionName {
			return ctlErr("usage: save-session NAME"), nil
		}
		if len(m.tabs) == 0 {
			return ctlErr("no tabs open"), nil
		}
		m.saveSession(r.Args[0])
		return ctlResp{OK: true}, nil
	case "load-session":
		if len(r.Args) != 1 {
			return ctlErr("usage: load-session NAME"), nil
		}
		s, ok := m.findSession(r.Args[0])
		if !ok {
			return ctlErr("no session %q", r.Args[0]), nil
		}
		before := len(m.tabs)
		cmd := m.loadSession(s)
		if len(m.tabs) == before {
			return ctlErr("%s", T("ctl.headlessunlock")), nil
		}
		return ctlResp{OK: true}, cmd
	case "kill-server":
		return ctlResp{OK: true}, m.quit()
	}
	return ctlErr("unknown command %q", r.Cmd), nil
}

// agentNote shows in the status bar what a control client did, so the
// person at the screen sees it.
func (m *model) agentNote(s string) {
	if !m.opts.headless {
		m.setStatus(s)
	}
}

func stateName(s PaneState) string {
	switch s {
	case PaneConnecting:
		return "connecting"
	case PaneConnected:
		return "connected"
	case PaneDead:
		return "dead"
	}
	return "idle"
}

func (m *model) tabIndexOf(l *Node) int {
	for i, t := range m.tabs {
		for _, x := range t.Root.Leaves() {
			if x == l {
				return i
			}
		}
	}
	return -1
}

func (m *model) paneInfo(ti int, l *Node) ctlPane {
	p := l.Pane
	t := m.tabs[ti]
	idx := 0
	for i, x := range t.Root.Leaves() {
		if x == l {
			idx = i + 1
		}
	}
	w, h := p.size()
	cp := p.emu().CursorPosition()
	return ctlPane{
		ID: p.ID, Target: fmt.Sprintf("%d.%d", ti+1, idx), Tab: ti + 1, Index: idx,
		Host: p.Title, HostID: p.HostID, State: stateName(p.State()), Cwd: p.knownDir(),
		Width: w, Height: h, Active: ti == m.active && t.Focus == l, Idle: p.idlePrompt(),
		AltScr: p.emu().IsAltScreen(), CursorX: cp.X, CursorY: cp.Y, History: sbLen(p),
	}
}

func (m *model) ctlPanes(r ctlReq) []ctlPane {
	var out []ctlPane
	for ti, t := range m.tabs {
		if !r.All && r.Target == "" && ti != m.active {
			continue
		}
		if r.Target != "" {
			if want, _, _, err := m.ctlTarget(r.Target); err != nil || want != ti {
				continue
			}
		}
		for _, l := range t.Root.Leaves() {
			out = append(out, m.paneInfo(ti, l))
		}
	}
	return out
}

// ctlTarget resolves a tmux-like target:
//
//	""         focused pane of the active tab
//	%7         pane with id 7
//	2          tab 2 (its focused pane)
//	2.3        tab 2, pane 3
//	name, name.3   tab by name
func (m *model) ctlTarget(s string) (int, *Tab, *Node, error) {
	if len(m.tabs) == 0 {
		return 0, nil, nil, errors.New("no tabs open")
	}
	if s == "" {
		t := m.currentTab()
		return m.active, t, t.Focus, nil
	}
	if id, ok := strings.CutPrefix(s, "%"); ok {
		n, err := strconv.Atoi(id)
		if err == nil {
			for ti, t := range m.tabs {
				for _, l := range t.Root.Leaves() {
					if l.Pane.ID == n {
						return ti, t, l, nil
					}
				}
			}
		}
		return 0, nil, nil, fmt.Errorf("no pane %s", s)
	}
	tabPart, panePart, hasPane := strings.Cut(s, ".")
	ti := -1
	if n, err := strconv.Atoi(tabPart); err == nil {
		ti = n - 1
	} else {
		for i, t := range m.tabs {
			if t.Name == tabPart {
				ti = i
				break
			}
		}
	}
	if ti < 0 || ti >= len(m.tabs) {
		return 0, nil, nil, fmt.Errorf("no tab %q", tabPart)
	}
	t := m.tabs[ti]
	if !hasPane {
		return ti, t, t.Focus, nil
	}
	leaves := t.Root.Leaves()
	n, err := strconv.Atoi(panePart)
	if err != nil || n < 1 || n > len(leaves) {
		return 0, nil, nil, fmt.Errorf("no pane %q in tab %d", panePart, ti+1)
	}
	return ti, t, leaves[n-1], nil
}

// ctlHost finds a saved host by name or id.
func (m *model) ctlHost(args []string) (Host, error) {
	if len(args) != 1 {
		return Host{}, errors.New("give one host (name or id); see list-hosts")
	}
	for _, h := range m.store.Hosts {
		if h.ID == args[0] || h.Name == args[0] {
			return h, nil
		}
	}
	return Host{}, fmt.Errorf("no host %q; see list-hosts", args[0])
}

// capturePane returns the visible screen, or with start ("-N" or "-" for
// all) also N lines of history above it. Trailing blanks are trimmed.
func capturePane(p *Pane, start string, escapes bool) (string, error) {
	sb, w, h := p.geom()
	first := sb
	switch {
	case start == "":
	case start == "-":
		first = maxInt(sb-maxCapture, 0)
	default:
		n, err := strconv.Atoi(start)
		if err != nil || n > 0 {
			return "", fmt.Errorf("-S wants a negative number of history lines or \"-\"")
		}
		first = maxInt(sb+maxInt(n, -maxCapture), 0)
	}
	if escapes {
		if start != "" {
			return "", fmt.Errorf("-e can not be used with -S")
		}
		return strings.Join(renderEmu(p.emu(), w, h, 0, false, nil, nil), "\n"), nil
	}
	return p.SelText(&Sel{Has: true, Start: Pos{first, 0}, End: Pos{sb + h - 1, 0}, Line: true}), nil
}

func sbLen(p *Pane) int {
	sb, _, _ := p.geom()
	return sb
}

// captureFrom returns the text from absolute history line from to the end
// of the screen. If the history dropped that line, it starts at the oldest.
func captureFrom(p *Pane, from int) (string, error) {
	sb, _, h := p.geom()
	from = clamp(from, maxInt(sb+h-maxCapture, 0), sb+h-1)
	return p.SelText(&Sel{Has: true, Start: Pos{from, 0}, End: Pos{sb + h - 1, 0}, Line: true}), nil
}
