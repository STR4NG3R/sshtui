package main

import (
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type mode int

const (
	modeTerm mode = iota
	modeHosts
	modeSessions
	modeForm
	modePicker
	modeInput
	modeConfirm
	modeHelp
)

type Tab struct {
	Name  string
	Root  *Node
	Focus *Node
	Zoom  bool
}

type tickMsg time.Time

type options struct {
	restore  bool
	session  string
	headless bool // no terminal: driven only through the control socket
	w, h     int  // headless screen size
}

type formState struct {
	fields []textinput.Model
	labels []string
	focus  int
	editID string
	oldPwd string // encrypted password of the host being edited
	err    string
}

type pickerState struct {
	filter textinput.Model
	items  []Host
	cur    int
	same   *Host // optional first entry: same host as current pane
	onPick func(hostID string) tea.Cmd
}

type inputState struct {
	title  string
	ti     textinput.Model
	onDone func(string) tea.Cmd
}

type confirmState struct {
	text  string
	onYes func() tea.Cmd
	onNo  func()
}

type model struct {
	store *Store
	vault *Vault
	opts  options

	w, h int
	mode mode

	tabs   []*Tab
	active int

	prefix bool
	normal bool // vim-like NORMAL mode (sticky)
	easy   bool // bottom bar with clickable buttons

	helpScroll int
	copy       *copyState
	menu       *menuState
	fwd        *fwdState
	msel       *mouseSel
	clip       string   // internal clipboard buffer
	fileClip   *fileRef // remote file picked with "Copy file"
	clickTok   string   // text under the last right click
	hoverX     int      // last mouse position, for the hover underline
	hoverY     int

	lastClick  time.Time
	lastClickX int
	lastClickY int
	clicks     int

	status   string
	statusAt time.Time

	hostCur, sessCur int

	form    formState
	picker  pickerState
	input   inputState
	confirm confirmState

	pending func() tea.Cmd
	paneSeq int // last pane id given (%N for the control socket)
	drag    *dragState
	moving  *moveState
}

var prog *tea.Program

func send(msg any) {
	if prog != nil {
		prog.Send(msg)
	}
}

func newModel(st *Store, o options) *model {
	return &model{store: st, vault: &Vault{}, opts: o, mode: modeHosts, easy: !st.Cfg.NoEasy, w: o.w, h: o.h}
}

func tick() tea.Cmd {
	return tea.Tick(40*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{tick()}
	switch {
	case m.opts.session != "":
		cmds = append(cmds, m.loadSessionByName(m.opts.session))
	case m.opts.restore:
		cmds = append(cmds, m.loadSessionByName(lastSessionName))
	}
	return tea.Batch(cmds...)
}

func (m *model) setStatus(s string) {
	m.status, m.statusAt = cleanText(s), time.Now()
}

// cleanText replaces control characters, so names printed by a server can
// not send escape sequences to the real terminal or fake other text.
func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == utf8.RuneError || unicode.IsControl(r) && r != '\n' {
			return '?'
		}
		return r
	}, s)
}

// ---------------------------------------------------------------- Update

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		cmd = tick()
	case paneEndMsg:
		cmd = m.onPaneEnd(msg)
	case hoverRefreshMsg:
		cmd = m.onHoverRefresh()
	case ctlMsg:
		cmd = m.onCtl(msg)
	case needSudoMsg:
		cmd = m.onNeedSudo(msg)
	case sudoBadMsg:
		m.onSudoBad(msg)
	case askMsg:
		m.onAsk(msg)
	case movedMsg:
		m.onMoved(msg)
	case statusMsg:
		m.setStatus(string(msg))
	case editReadyMsg:
		cmd = m.onEditReady(msg)
	case editDoneMsg:
		cmd = m.onEditDone(msg)
	case clipTextMsg:
		if msg.err != nil {
			m.setStatus(T("file.failed", msg.err))
		} else {
			cmd = m.copyText(msg.text)
		}
	case fileCopiedMsg:
		cmd = m.onFileCopied(msg)
	case unlockMsg:
		cmd = m.onUnlock(msg)
	case tea.KeyMsg:
		cmd = m.onKey(msg)
	case tea.MouseMsg:
		cmd = m.onMouse(msg)
	default:
		cmd = m.forwardToInputs(msg)
	}
	m.relayout()
	return m, cmd
}

func (m *model) forwardToInputs(msg tea.Msg) tea.Cmd {
	switch m.mode {
	case modeForm:
		return m.updateFormInput(msg)
	case modePicker:
		var c tea.Cmd
		m.picker.filter, c = m.picker.filter.Update(msg)
		return c
	case modeInput:
		var c tea.Cmd
		m.input.ti, c = m.input.ti.Update(msg)
		return c
	}
	return nil
}

func (m *model) onKey(msg tea.KeyMsg) tea.Cmd {
	// Bubble Tea groups fast keystrokes into one message ("kkj"). Commands
	// are single keys, so split them unless the keys go to a text field or
	// to the remote shell.
	if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 && !msg.Paste && m.singleKeyMode() {
		var cmds []tea.Cmd
		for _, r := range msg.Runes {
			cmds = append(cmds, m.onKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}, Alt: msg.Alt}))
		}
		return tea.Batch(cmds...)
	}
	switch m.mode {
	case modeTerm:
		return m.keyTerm(msg)
	case modeHosts:
		return m.keyHosts(msg)
	case modeSessions:
		return m.keySessions(msg)
	case modeForm:
		return m.keyForm(msg)
	case modePicker:
		return m.keyPicker(msg)
	case modeInput:
		return m.keyInput(msg)
	case modeConfirm:
		switch msg.String() {
		case "y", "Y", "s", "S":
			fn := m.confirm.onYes
			m.mode = m.returnMode()
			if fn != nil {
				return fn()
			}
		case "n", "N", "esc", "ctrl+c":
			m.mode = m.returnMode()
			if m.confirm.onNo != nil {
				m.confirm.onNo()
			}
		}
	case modeHelp:
		switch msg.String() {
		case "up", "k":
			m.helpScroll--
		case "down", "j":
			m.helpScroll++
		case "pgup":
			m.helpScroll -= 10
		case "pgdown":
			m.helpScroll += 10
		default:
			m.mode = m.returnMode()
		}
	}
	return nil
}

// singleKeyMode reports whether keys are interpreted one by one as commands.
func (m *model) singleKeyMode() bool {
	switch m.mode {
	case modeForm, modePicker, modeInput:
		return false
	case modeTerm:
		return m.prefix || m.normal || m.copy != nil || m.menu != nil
	}
	return true
}

// returnMode is where overlays go back to.
func (m *model) returnMode() mode {
	if len(m.tabs) > 0 {
		return modeTerm
	}
	return modeHosts
}

// ------------------------------------------------------------ unlocking

// withUnlock runs fn once the vault is unlocked, asking for sudo (Linux/macOS)
// or the master password (Windows) when needed.
func (m *model) withUnlock(fn func() tea.Cmd) tea.Cmd {
	if m.vault.Unlocked() {
		return fn()
	}
	if m.opts.headless {
		// No terminal for sudo: try without asking, else fail clearly.
		k, err := headlessUnlock()
		if err == nil {
			err = m.vault.SetKey(k)
		}
		if err != nil {
			m.setStatus(T("ctl.headlessunlock"))
			return nil
		}
		return fn()
	}
	m.pending = fn
	return m.beginUnlock()
}

func (m *model) beginUnlock() tea.Cmd {
	if usesSudo {
		return sudoUnlockCmd()
	}
	title := T("unlock.master")
	if !masterExists(m.store.Dir) {
		title = T("unlock.masternew")
	}
	return m.openInput(title, true, "", func(pw string) tea.Cmd {
		return func() tea.Msg {
			k, err := deriveMaster(m.store.Dir, pw)
			return unlockMsg{key: k, err: err}
		}
	})
}

// onUnlock handles the result of the unlock attempt. The sudo prompt runs
// through tea.ExecProcess, which releases the terminal; Bubble Tea does not
// re-enable the mouse afterwards, so we do it explicitly.
func (m *model) onUnlock(msg unlockMsg) tea.Cmd {
	return tea.Batch(tea.EnableMouseAllMotion, m.afterUnlock(msg))
}

func (m *model) afterUnlock(msg unlockMsg) tea.Cmd {
	if msg.err == nil {
		msg.err = m.vault.SetKey(msg.key)
	}
	if msg.err != nil {
		m.setStatus(T("unlock.failed", msg.err))
		if !usesSudo && m.pending != nil {
			return m.beginUnlock() // ask again
		}
		m.pending = nil
		m.mode = m.returnMode()
		return nil
	}
	m.setStatus(T("unlock.ok"))
	fn := m.pending
	m.pending = nil
	if fn != nil {
		return fn()
	}
	return nil
}

// ---------------------------------------------------------------- panes

func (m *model) currentTab() *Tab {
	if m.active < 0 || m.active >= len(m.tabs) {
		return nil
	}
	return m.tabs[m.active]
}

func (m *model) focusedPane() *Pane {
	if t := m.currentTab(); t != nil && t.Focus != nil {
		return t.Focus.Pane
	}
	return nil
}

func (m *model) newPane(hostID string) *Pane {
	m.paneSeq++
	p := &Pane{HostID: hostID, ID: m.paneSeq}
	if h, ok := m.store.HostByID(hostID); ok {
		p.Title = h.Name
	}
	return p
}

// startPanes connects panes, unlocking the vault first if any of them needs a
// saved password.
func (m *model) startPanes(panes ...*Pane) tea.Cmd {
	need := false
	for _, p := range panes {
		if h, ok := m.store.HostByID(p.HostID); ok && h.Password != "" {
			need = true
		}
	}
	run := func() tea.Cmd {
		for _, p := range panes {
			m.connect(p)
		}
		return nil
	}
	if need {
		cmd := m.withUnlock(run)
		if m.opts.headless && !m.vault.Unlocked() {
			for _, p := range panes {
				p.Print("\x1b[31m" + T("ctl.headlessunlock") + "\x1b[m\n")
				p.setState(PaneDead)
			}
		}
		return cmd
	}
	return run()
}

func (m *model) connect(p *Pane) {
	h, ok := m.store.HostByID(p.HostID)
	if !ok {
		p.Print("\x1b[31m" + T("pane.hostmissing") + "\x1b[m\n")
		p.setState(PaneDead)
		return
	}
	pw, err := m.vault.Decrypt(h.Password)
	if err != nil {
		p.Print("\x1b[31m" + T("pane.nopass") + "\x1b[m\n")
		p.setState(PaneDead)
		return
	}
	p.Connect(h, pw, send)
}

func (m *model) onPaneEnd(msg paneEndMsg) tea.Cmd {
	if msg.pane.stale(msg.gen) || errors.Is(msg.err, errStale) {
		return nil
	}
	for ti, t := range m.tabs {
		for _, l := range t.Root.Leaves() {
			if l.Pane == msg.pane {
				if msg.err == nil {
					m.closeLeaf(ti, l)
				} else {
					msg.pane.markEnded(msg.err)
				}
				return nil
			}
		}
	}
	return nil
}

// closeLeaf removes a pane (and the tab if it was the last one).
func (m *model) closeLeaf(ti int, l *Node) {
	m.exitCopy()
	m.menu, m.fwd, m.msel, m.moving = nil, nil, nil, nil
	t := m.tabs[ti]
	l.Pane.Destroy()
	nf := l.Remove()
	if nf == nil {
		m.closeTabAt(ti, false)
		return
	}
	t.Focus = nf
	if len(t.Root.Leaves()) == 1 {
		t.Zoom = false
	}
	m.autosave()
}

func (m *model) closeTabAt(ti int, destroy bool) {
	t := m.tabs[ti]
	if destroy {
		for _, l := range t.Root.Leaves() {
			l.Pane.Destroy()
		}
	}
	m.tabs = append(m.tabs[:ti], m.tabs[ti+1:]...)
	if m.active >= len(m.tabs) {
		m.active = len(m.tabs) - 1
	}
	if m.active < 0 {
		m.active = 0
	}
	if len(m.tabs) == 0 {
		m.mode = modeHosts
		m.prefix, m.normal = false, false
		m.menu, m.copy, m.fwd, m.msel = nil, nil, nil, nil
		m.setStatus(T("msg.closedlast"))
	}
	m.autosave()
}

func (m *model) newTab(hostID string) tea.Cmd {
	p := m.newPane(hostID)
	leaf := newLeaf(p)
	name := p.Title
	if name == "" {
		name = "shell"
	}
	m.tabs = append(m.tabs, &Tab{Name: name, Root: leaf, Focus: leaf})
	m.active = len(m.tabs) - 1
	m.mode = modeTerm
	m.autosave()
	m.relayout()
	return m.startPanes(p)
}

func (m *model) split(dir Dir, hostID string) tea.Cmd {
	t := m.currentTab()
	if t == nil || t.Focus == nil {
		return nil
	}
	if !t.Focus.CanSplit(dir) {
		m.setStatus(T("msg.nosplitroom"))
		return nil
	}
	t.Zoom = false
	p := m.newPane(hostID)
	t.Focus = t.Focus.Split(dir, p)
	m.mode = modeTerm
	m.autosave()
	m.relayout()
	return m.startPanes(p)
}

// ------------------------------------------------------------- layout

func (m *model) area() Rect { return Rect{0, 0, m.w, maxInt(m.h-2, 0)} }

func (m *model) relayout() {
	t := m.currentTab()
	if t == nil || m.w < 1 || m.h < 3 {
		return
	}
	a := m.area()
	leaves := t.Root.Leaves()
	hdr := m.headerRows(t)
	if t.Zoom && t.Focus != nil {
		t.Focus.Rect = a
		t.Focus.Pane.Resize(a.W, maxInt(a.H-1, 1))
		return
	}
	t.Root.Layout(a)
	for _, l := range leaves {
		l.Pane.Resize(maxInt(l.Rect.W, 1), maxInt(l.Rect.H-hdr, 1))
	}
}

// headerRows is 1 when panes show a title bar: always in easy mode (window
// style, with buttons), otherwise only when there is more than one pane.
func (m *model) headerRows(t *Tab) int {
	if m.easy || t.Zoom || len(t.Root.Leaves()) > 1 {
		return 1
	}
	return 0
}

// --------------------------------------------------------- persistence

func (m *model) snapshot(name string) Session {
	s := Session{Name: name, Active: m.active}
	for _, t := range m.tabs {
		fi := 0
		for i, l := range t.Root.Leaves() {
			if l == t.Focus {
				fi = i
			}
		}
		s.Tabs = append(s.Tabs, TabSpec{Name: t.Name, Root: t.Root.ToSpec(), Focus: fi, Zoom: t.Zoom})
	}
	return s
}

func (m *model) autosave() {
	if len(m.tabs) == 0 {
		return
	}
	_ = m.store.PutSession(m.snapshot(lastSessionName))
}

func (m *model) saveSession(name string) {
	name = strings.TrimSpace(name)
	if name == "" || name == lastSessionName {
		return
	}
	if err := m.store.PutSession(m.snapshot(name)); err != nil {
		m.setStatus(T("msg.saveerr", err))
		return
	}
	m.setStatus(T("sessions.saved", name))
}

func (m *model) findSession(name string) (Session, bool) {
	for _, s := range m.store.Sessions {
		if s.Name == name {
			return s, true
		}
	}
	return Session{}, false
}

func (m *model) loadSessionByName(name string) tea.Cmd {
	s, ok := m.findSession(name)
	if !ok {
		return nil
	}
	return m.loadSession(s)
}

// loadSession rebuilds the tabs/splits of a session (appended after the
// current tabs) and reconnects every pane. Always requires unlocking.
func (m *model) loadSession(s Session) tea.Cmd {
	build := func() tea.Cmd {
		var panes []*Pane
		first := len(m.tabs)
		for _, ts := range s.Tabs {
			root := BuildTree(ts.Root, nil, func(id string) *Pane {
				p := m.newPane(id)
				panes = append(panes, p)
				return p
			})
			leaves := root.Leaves()
			t := &Tab{Name: ts.Name, Root: root, Focus: leaves[clamp(ts.Focus, 0, len(leaves)-1)], Zoom: ts.Zoom && len(leaves) > 1}
			m.tabs = append(m.tabs, t)
		}
		if len(m.tabs) == 0 {
			return nil
		}
		m.active = clamp(first+s.Active, 0, len(m.tabs)-1)
		m.mode = modeTerm
		name := s.Name
		if name == lastSessionName {
			name = T("sessions.last")
		}
		m.setStatus(T("sessions.loaded", name))
		m.relayout()
		return m.startPanes(panes...)
	}
	if m.opts.headless && !m.sessionNeedsVault(s) {
		return build()
	}
	return m.withUnlock(build)
}

// sessionNeedsVault: some host of the session has a saved password.
func (m *model) sessionNeedsVault(s Session) bool {
	var walk func(n *NodeSpec) bool
	walk = func(n *NodeSpec) bool {
		if n == nil {
			return false
		}
		if h, ok := m.store.HostByID(n.HostID); ok && h.Password != "" {
			return true
		}
		return walk(n.A) || walk(n.B)
	}
	for _, t := range s.Tabs {
		if walk(t.Root) {
			return true
		}
	}
	return false
}

func (m *model) quit() tea.Cmd {
	m.autosave()
	for _, t := range m.tabs {
		for _, l := range t.Root.Leaves() {
			l.Pane.Destroy()
		}
	}
	return tea.Quit
}

func (m *model) toggleLang() {
	l := nextLang()
	setLang(l)
	m.store.Cfg.Lang = l
	_ = m.store.SaveConfig()
	m.setStatus(T("msg.langchanged", strings.ToUpper(l)))
}

// sortedSessions returns sessions with the auto-saved one first.
func (m *model) sortedSessions() []Session {
	out := append([]Session(nil), m.store.Sessions...)
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].Name == lastSessionName) != (out[j].Name == lastSessionName) {
			return out[i].Name == lastSessionName
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}
