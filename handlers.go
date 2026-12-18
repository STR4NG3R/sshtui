package main

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// ------------------------------------------------------------ terminal

func (m *model) keyTerm(msg tea.KeyMsg) tea.Cmd {
	t := m.currentTab()
	if t == nil {
		m.mode = modeHosts
		return nil
	}
	if m.menu != nil {
		return m.keyMenu(msg)
	}
	if m.copy != nil {
		return m.keyCopy(msg)
	}
	if m.prefix {
		m.prefix = false
		return m.keyPrefix(msg.String())
	}
	if msg.Type == tea.KeyCtrlB {
		m.prefix = true
		return nil
	}
	if msg.Type == tea.KeyCtrlAt { // Ctrl+Space toggles NORMAL mode
		m.normal = !m.normal
		return nil
	}
	if m.normal {
		return m.keyNormal(msg.String())
	}
	p := t.Focus.Pane
	switch p.State() {
	case PaneConnected:
		p.Scroll = 0
		if p.Sel != nil {
			p.setSel(nil)
		}
		sendKeyToPane(p, msg)
	case PaneDead:
		if msg.String() == "r" {
			return m.startPanes(p)
		}
	}
	return nil
}

// normalKeys maps single keys of NORMAL mode (vim-like) to workspace actions.
var normalKeys = map[string]string{
	"h": "left", "j": "down", "k": "up", "l": "right",
	"left": "left", "down": "down", "up": "up", "right": "right",
	"H": "alt+left", "J": "alt+down", "K": "alt+up", "L": "alt+right",
	"v": "%", "s": "\"",
	"c": "c", "n": "n", "p": "p", "R": ",", "r": "r",
	"x": "x", "X": "&", "z": "z", "w": "s", "o": "l",
	"m": "h", "e": "e", "<": "{", ">": "}", "u": "k", "g": "L", "?": "?", "Q": "d", "y": "[", "P": "]", " ": ".",
	"1": "1", "2": "2", "3": "3", "4": "4", "5": "5", "6": "6", "7": "7", "8": "8", "9": "9",
}

func (m *model) keyNormal(s string) tea.Cmd {
	switch s {
	case "i", "enter", "esc", "a":
		m.normal = false
		return nil
	}
	if act, ok := normalKeys[s]; ok {
		return m.keyPrefix(act)
	}
	return nil
}

func (m *model) keyPrefix(s string) tea.Cmd {
	t := m.currentTab()
	switch s {
	case "esc":
	case "ctrl+b":
		if p := m.focusedPane(); p != nil && p.State() == PaneConnected {
			p.Write([]byte{2})
		}
	case "c":
		return m.openPicker(false, func(id string) tea.Cmd { return m.newTab(id) })
	case "n":
		m.switchTab(1)
	case "p":
		m.switchTab(-1)
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		i, _ := strconv.Atoi(s)
		if i-1 < len(m.tabs) {
			m.active = i - 1
		}
	case "%", "|":
		return m.openPicker(true, func(id string) tea.Cmd { return m.split(DirH, id) })
	case "\"", "-":
		return m.openPicker(true, func(id string) tea.Cmd { return m.split(DirV, id) })
	case "up", "down", "left", "right":
		m.moveFocus(s)
	case "o":
		m.nextPane()
	case "{":
		m.swapWithNeighbour(-1)
	case "}":
		m.swapWithNeighbour(1)
	case "ctrl+left", "alt+left":
		t.Focus.Resize(DirH, -0.05)
		m.autosave()
	case "ctrl+right", "alt+right":
		t.Focus.Resize(DirH, 0.05)
		m.autosave()
	case "ctrl+up", "alt+up":
		t.Focus.Resize(DirV, -0.05)
		m.autosave()
	case "ctrl+down", "alt+down":
		t.Focus.Resize(DirV, 0.05)
		m.autosave()
	case "z":
		if len(t.Root.Leaves()) > 1 {
			t.Zoom = !t.Zoom
			m.autosave()
		}
	case "x":
		m.closeLeaf(m.active, t.Focus)
	case "&":
		m.closeTabAt(m.active, true)
	case "r":
		if p := m.focusedPane(); p != nil && p.State() != PaneConnecting {
			return m.startPanes(p)
		}
	case "[":
		m.enterCopy()
	case "]":
		return m.pasteText()
	case "m":
		m.normal = true
	case "e":
		m.toggleEasy()
	case "k":
		return m.toggleVault()
	case ".":
		if l := t.Focus; l != nil {
			return m.openMenu(l, l.Rect.X+l.Rect.W/2, l.Rect.Y+1+minInt(l.Rect.H/2, 3))
		}
	case ",":
		return m.openInput(T("input.tabname"), false, t.Name, func(v string) tea.Cmd {
			if v = strings.TrimSpace(v); v != "" {
				t.Name = v
				m.autosave()
			}
			return nil
		})
	case "s":
		return m.openInput(T("input.sessionname"), false, "", func(v string) tea.Cmd {
			m.saveSession(v)
			return nil
		})
	case "l":
		m.mode = modeSessions
	case "h":
		m.mode = modeHosts
	case "L":
		m.toggleLang()
	case "d":
		return m.quit()
	case "?":
		m.mode = modeHelp
		m.helpScroll = 0
	}
	return nil
}

func (m *model) switchTab(d int) {
	if n := len(m.tabs); n > 0 {
		m.active = (m.active + d + n) % n
	}
}

func (m *model) moveFocus(dir string) {
	t := m.currentTab()
	if t == nil || t.Zoom {
		return
	}
	dx, dy := 0, 0
	switch dir {
	case "left":
		dx = -1
	case "right":
		dx = 1
	case "up":
		dy = -1
	case "down":
		dy = 1
	}
	if n := Neighbor(t.Focus, t.Root.Leaves(), dx, dy); n != nil {
		t.Focus = n
		t.Zoom = false
	}
}

func (m *model) nextPane() {
	t := m.currentTab()
	ls := t.Root.Leaves()
	for i, l := range ls {
		if l == t.Focus {
			t.Focus = ls[(i+1)%len(ls)]
			return
		}
	}
}

// -------------------------------------------------------------- hosts

func (m *model) keyHosts(msg tea.KeyMsg) tea.Cmd {
	hosts := m.store.Hosts
	switch msg.String() {
	case "up", "k":
		m.hostCur--
	case "down", "j":
		m.hostCur++
	case "enter":
		if m.hostCur >= 0 && m.hostCur < len(hosts) {
			return m.newTab(hosts[m.hostCur].ID)
		}
	case "a":
		return m.openForm(nil)
	case "e":
		if m.hostCur >= 0 && m.hostCur < len(hosts) {
			h := hosts[m.hostCur]
			return m.openForm(&h)
		}
	case "d":
		if m.hostCur >= 0 && m.hostCur < len(hosts) {
			h := hosts[m.hostCur]
			m.confirm = confirmState{text: T("hosts.confirmdel", h.Name), onYes: func() tea.Cmd {
				if err := m.store.DeleteHost(h.ID); err != nil {
					m.setStatus(T("msg.saveerr", err))
				} else {
					m.setStatus(T("hosts.deleted"))
				}
				return nil
			}}
			m.mode = modeConfirm
		}
	case "s":
		m.mode = modeSessions
	case "v":
		return m.toggleVault()
	case "L":
		m.toggleLang()
	case "q", "esc":
		if len(m.tabs) > 0 {
			m.mode = modeTerm
		} else if msg.String() == "q" {
			return m.quit()
		}
	case "ctrl+c":
		return m.quit()
	}
	m.hostCur = clamp(m.hostCur, 0, maxInt(len(m.store.Hosts)-1, 0))
	return nil
}

func (m *model) keySessions(msg tea.KeyMsg) tea.Cmd {
	list := m.sortedSessions()
	switch msg.String() {
	case "up", "k":
		m.sessCur--
	case "down", "j":
		m.sessCur++
	case "enter":
		if m.sessCur >= 0 && m.sessCur < len(list) {
			return m.loadSession(list[m.sessCur])
		}
	case "d":
		if m.sessCur >= 0 && m.sessCur < len(list) {
			s := list[m.sessCur]
			label := s.Name
			if s.Name == lastSessionName {
				label = T("sessions.last")
			}
			m.confirm = confirmState{text: T("sessions.confirm", label), onYes: func() tea.Cmd {
				_ = m.store.DeleteSession(s.Name)
				m.setStatus(T("sessions.deleted"))
				return nil
			}}
			m.mode = modeConfirm
		}
	case "h":
		m.mode = modeHosts
	case "L":
		m.toggleLang()
	case "esc", "q":
		m.mode = m.returnMode()
	case "ctrl+c":
		return m.quit()
	}
	m.sessCur = clamp(m.sessCur, 0, maxInt(len(list)-1, 0))
	return nil
}

// --------------------------------------------------------------- form

var formKeys = []string{"form.name", "form.address", "form.port", "form.user", "form.password", "form.keypath"}

func (m *model) openForm(h *Host) tea.Cmd {
	f := formState{labels: formKeys}
	for i := range formKeys {
		ti := textinput.New()
		ti.Prompt = ""
		ti.CharLimit = 256
		ti.Width = 40
		if i == 4 {
			ti.EchoMode = textinput.EchoPassword
			ti.EchoCharacter = '•'
		}
		f.fields = append(f.fields, ti)
	}
	f.fields[2].SetValue("22")
	if h != nil {
		f.editID, f.oldPwd = h.ID, h.Password
		f.fields[0].SetValue(h.Name)
		f.fields[1].SetValue(h.Addr)
		f.fields[2].SetValue(strconv.Itoa(h.Port))
		f.fields[3].SetValue(h.User)
		f.fields[5].SetValue(h.KeyPath)
		f.fields[4].Placeholder = T("form.passkeep")
	}
	m.form = f
	m.mode = modeForm
	return m.form.fields[0].Focus()
}

func (m *model) formFocus(i int) tea.Cmd {
	n := len(m.form.fields)
	m.form.fields[m.form.focus].Blur()
	m.form.focus = (i + n) % n
	return m.form.fields[m.form.focus].Focus()
}

func (m *model) updateFormInput(msg tea.Msg) tea.Cmd {
	var c tea.Cmd
	m.form.fields[m.form.focus], c = m.form.fields[m.form.focus].Update(msg)
	return c
}

func (m *model) keyForm(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.mode = modeHosts
		return nil
	case "tab", "down":
		return m.formFocus(m.form.focus + 1)
	case "shift+tab", "up":
		return m.formFocus(m.form.focus - 1)
	case "enter":
		return m.submitForm()
	case "ctrl+c":
		m.mode = modeHosts
		return nil
	}
	return m.updateFormInput(msg)
}

func (m *model) submitForm() tea.Cmd {
	v := func(i int) string { return strings.TrimSpace(m.form.fields[i].Value()) }
	if v(0) == "" || v(1) == "" || v(3) == "" {
		m.form.err = T("form.required")
		return nil
	}
	port, err := strconv.Atoi(v(2))
	if err != nil || port < 1 || port > 65535 {
		m.form.err = T("form.badport")
		return nil
	}
	h := Host{ID: m.form.editID, Name: v(0), Addr: v(1), Port: port, User: v(3), KeyPath: v(5), Password: m.form.oldPwd}
	newPwd := m.form.fields[4].Value()
	save := func() tea.Cmd {
		if newPwd != "" {
			enc, err := m.vault.Encrypt(newPwd)
			if err != nil {
				m.setStatus(T("msg.saveerr", err))
				m.mode = modeHosts
				return nil
			}
			h.Password = enc
		}
		if err := m.store.UpsertHost(h); err != nil {
			m.setStatus(T("msg.saveerr", err))
		} else {
			m.setStatus(T("hosts.saved"))
		}
		m.mode = modeHosts
		return nil
	}
	if newPwd != "" {
		m.mode = modeHosts
		return m.withUnlock(save) // encrypting needs the vault key
	}
	return save()
}

// ------------------------------------------------------------- picker

func (m *model) openPicker(allowSame bool, onPick func(string) tea.Cmd) tea.Cmd {
	if len(m.store.Hosts) == 0 {
		m.setStatus(T("picker.nohosts"))
		return nil
	}
	ti := textinput.New()
	ti.Prompt = "/ "
	ti.Width = 40
	m.picker = pickerState{filter: ti, onPick: onPick}
	if p := m.focusedPane(); allowSame && p != nil {
		if h, ok := m.store.HostByID(p.HostID); ok {
			m.picker.same = &h
		}
	}
	m.mode = modePicker
	return m.picker.filter.Focus()
}

func (m *model) pickerItems() []Host {
	q := strings.ToLower(strings.TrimSpace(m.picker.filter.Value()))
	var out []Host
	for _, h := range m.store.Hosts {
		if q == "" || strings.Contains(strings.ToLower(h.Name+" "+h.Addr+" "+h.User), q) {
			out = append(out, h)
		}
	}
	return out
}

func (m *model) keyPicker(msg tea.KeyMsg) tea.Cmd {
	items := m.pickerItems()
	total := len(items)
	if m.picker.same != nil {
		total++
	}
	switch msg.String() {
	case "esc", "ctrl+c":
		m.mode = m.returnMode()
		return nil
	case "up", "ctrl+p":
		m.picker.cur--
	case "down", "ctrl+n":
		m.picker.cur++
	case "enter":
		if total == 0 {
			return nil
		}
		var id string
		i := m.picker.cur
		if m.picker.same != nil {
			if i == 0 {
				id = m.picker.same.ID
			} else {
				id = items[i-1].ID
			}
		} else {
			id = items[i].ID
		}
		m.mode = m.returnMode()
		return m.picker.onPick(id)
	default:
		var c tea.Cmd
		m.picker.filter, c = m.picker.filter.Update(msg)
		m.picker.cur = 0
		return c
	}
	m.picker.cur = clamp(m.picker.cur, 0, maxInt(total-1, 0))
	return nil
}

// -------------------------------------------------------------- input

func (m *model) openInput(title string, password bool, initial string, onDone func(string) tea.Cmd) tea.Cmd {
	ti := textinput.New()
	ti.Prompt = "> "
	ti.Width = 40
	ti.SetValue(initial)
	if password {
		ti.EchoMode = textinput.EchoPassword
		ti.EchoCharacter = '•'
	}
	m.input = inputState{title: title, ti: ti, onDone: onDone}
	m.mode = modeInput
	return m.input.ti.Focus()
}

func (m *model) keyInput(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.pending = nil
		m.mode = m.returnMode()
		return nil
	case "enter":
		val := m.input.ti.Value()
		m.mode = m.returnMode()
		return m.input.onDone(val)
	}
	var c tea.Cmd
	m.input.ti, c = m.input.ti.Update(msg)
	return c
}
