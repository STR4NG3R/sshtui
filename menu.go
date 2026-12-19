package main

import (
	"path/filepath"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type menuItem struct {
	label   string
	hint    string
	enabled bool
	sep     bool
	run     func() tea.Cmd
	// drop: 1 = hidden when disabled (file actions); 2 and 3 = whole
	// sections removed, 2 first, when the menu does not fit the screen.
	drop int
}

type menuState struct {
	x, y  int // screen position of the top-left corner
	items []menuItem
	cur   int
	node  *Node
}

func (mn *menuState) width() int {
	w := 0
	for _, it := range mn.items {
		if it.sep {
			continue
		}
		w = maxInt(w, lipgloss.Width(it.label)+2+lipgloss.Width(it.hint))
	}
	return w + 4 // borders + padding
}

func (mn *menuState) height() int { return len(mn.items) + 2 }

// openMenu builds the context menu for leaf l at screen position (x, y).
func (m *model) openMenu(l *Node, x, y int) tea.Cmd {
	t := m.currentTab()
	p := l.Pane
	t.Focus = l
	hasSel := p.Sel != nil && p.Sel.Has
	multi := len(t.Root.Leaves()) > 1
	connected := p.State() == PaneConnected

	act := func(prefixKey string) func() tea.Cmd {
		return func() tea.Cmd { return m.keyPrefix(prefixKey) }
	}
	tok := m.clickTok
	m.clickTok = ""
	cands := pathCandidates(tok)
	// Files copied in a local file manager win over a remote file copied in
	// sshtui, unless the clipboard still holds our own copy of that file.
	var local []string
	if connected {
		for _, f := range clipboardFiles() {
			if !inClipCache(f) {
				local = append(local, f)
			}
		}
	}
	pasteLabel, pasteOK := T("menu.pastefile"), connected && (m.fileClip != nil || len(local) > 0)
	pasteRun := func() tea.Cmd { return m.pasteFileCmd(m.fileClip, p) }
	if m.fileClip != nil && m.fileClip.cut {
		pasteRun = func() tea.Cmd { return m.askMoveCmd(m.fileClip, p) }
	}
	switch {
	case len(local) == 1:
		pasteLabel = T("menu.pastefilen", filepath.Base(local[0]), p.dirHint())
		pasteRun = func() tea.Cmd { return m.uploadLocalCmd(local, p) }
	case len(local) > 1:
		pasteLabel = T("menu.pastefiles", len(local), p.dirHint())
		pasteRun = func() tea.Cmd { return m.uploadLocalCmd(local, p) }
	case m.fileClip != nil && m.fileClip.cut:
		pasteLabel = T("menu.movefilen", m.fileClip.name(), p.dirHint())
	case m.fileClip != nil:
		pasteLabel = T("menu.pastefilen", m.fileClip.name(), p.dirHint())
	}
	items := []menuItem{
		{label: T("menu.copy"), hint: "y", enabled: hasSel, run: func() tea.Cmd {
			return m.copyText(p.SelText(p.Sel))
		}},
		{label: T("menu.copyscreen"), enabled: true, run: func() tea.Cmd {
			return m.copyText(p.SelText(p.ScreenSel()))
		}},
		{label: T("menu.paste"), hint: "Ctrl+B ]", enabled: connected, run: m.pasteText},
		{label: T("menu.copymode"), hint: "Ctrl+B [", enabled: true, run: func() tea.Cmd { m.enterCopy(); return nil }},
		{sep: true},
		{drop: 1, label: T("menu.copyfile"), enabled: connected && len(cands) > 0, run: func() tea.Cmd {
			m.setStatus(T("file.looking"))
			return m.copyFileCmd(p, tok)
		}},
		{drop: 1, label: T("menu.cutfile"), enabled: connected && len(cands) > 0, run: func() tea.Cmd {
			m.setStatus(T("file.looking"))
			return m.cutFileCmd(p, tok)
		}},
		{drop: 1, label: pasteLabel, enabled: pasteOK, run: pasteRun},
		{drop: 1, label: T("menu.deletefile"), enabled: connected && len(cands) > 0, run: func() tea.Cmd {
			m.setStatus(T("file.looking"))
			return m.deleteFileCmd(p, tok)
		}},
		{drop: 1, label: T("menu.copycontent"), enabled: connected && len(cands) > 0, run: func() tea.Cmd {
			m.setStatus(T("file.looking"))
			return m.copyContentCmd(p, tok)
		}},
		{drop: 1, label: T("menu.editfile"), enabled: connected && len(cands) > 0, run: func() tea.Cmd {
			m.setStatus(T("file.looking"))
			return m.editFileCmd(p, tok)
		}},
		{drop: 1, label: T("menu.trackcwd"), enabled: connected && p.Cwd() == "", run: func() tea.Cmd { return m.trackCwd(p, false) }},
		{sep: true},
		{drop: 3, label: T("menu.splith"), hint: "Ctrl+B %", enabled: true, run: act("%")},
		{drop: 3, label: T("menu.splitv"), hint: "Ctrl+B \"", enabled: true, run: act("\"")},
		{drop: 3, label: T("menu.zoom"), hint: "Ctrl+B z", enabled: multi, run: act("z")},
		{drop: 3, label: T("menu.close"), hint: "Ctrl+B x", enabled: true, run: act("x")},
		{drop: 3, label: T("menu.reconnect"), hint: "Ctrl+B r", enabled: p.State() != PaneConnecting, run: act("r")},
		{sep: true},
		{drop: 2, label: T("menu.vault"), hint: "Ctrl+B k", enabled: true, run: act("k")},
		{drop: 2, label: T("menu.easy"), hint: "Ctrl+B e", enabled: true, run: act("e")},
		{drop: 2, label: T("menu.newtab"), hint: "Ctrl+B c", enabled: true, run: act("c")},
		{drop: 2, label: T("menu.savesession"), hint: "Ctrl+B s", enabled: true, run: act("s")},
		{drop: 2, label: T("menu.hosts"), hint: "Ctrl+B h", enabled: true, run: act("h")},
	}
	items = fitMenu(items, m.h)
	mn := &menuState{items: items, node: l}
	mn.x = clamp(x, 0, maxInt(m.w-mn.width(), 0))
	mn.y = clamp(y, 0, maxInt(m.h-mn.height(), 0))
	for i, it := range items {
		if !it.sep && it.enabled {
			mn.cur = i
			break
		}
	}
	m.menu = mn
	return nil
}

// fitMenu hides unavailable file actions and, if the menu is still taller
// than the screen, drops the sections that also have keys or buttons.
func fitMenu(items []menuItem, screenH int) []menuItem {
	keep := func(drop int) []menuItem {
		var out []menuItem
		for _, it := range items {
			if it.drop == 1 && !it.enabled || it.drop >= drop {
				continue
			}
			if it.sep && (len(out) == 0 || out[len(out)-1].sep) {
				continue
			}
			out = append(out, it)
		}
		for len(out) > 0 && out[len(out)-1].sep {
			out = out[:len(out)-1]
		}
		return out
	}
	out := keep(99)
	for _, d := range []int{2, 3} {
		if len(out)+2 <= screenH {
			break
		}
		out = keep(d)
	}
	return out
}

func (m *model) menuMove(d int) {
	mn := m.menu
	n := len(mn.items)
	for i := 1; i <= n; i++ {
		j := (mn.cur + d*i + n*i) % n
		if !mn.items[j].sep && mn.items[j].enabled {
			mn.cur = j
			return
		}
	}
}

func (m *model) runMenuItem(i int) tea.Cmd {
	mn := m.menu
	m.menu = nil
	if i < 0 || i >= len(mn.items) || mn.items[i].sep || !mn.items[i].enabled {
		return nil
	}
	return mn.items[i].run()
}

func (m *model) keyMenu(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q", "ctrl+c":
		m.menu = nil
	case "up", "k":
		m.menuMove(-1)
	case "down", "j", "tab":
		m.menuMove(1)
	case "enter", " ":
		return m.runMenuItem(m.menu.cur)
	}
	return nil
}

// menuItemAt returns the index of the item under the screen position or -1.
func (mn *menuState) itemAt(x, y int) (idx int, inside bool) {
	if x < mn.x || x >= mn.x+mn.width() || y < mn.y || y >= mn.y+mn.height() {
		return -1, false
	}
	i := y - mn.y - 1
	if i < 0 || i >= len(mn.items) || x == mn.x || x == mn.x+mn.width()-1 {
		return -1, true
	}
	return i, true
}

func (m *model) mouseMenu(msg tea.MouseMsg) tea.Cmd {
	if msg.Action != tea.MouseActionPress {
		return nil
	}
	i, inside := m.menu.itemAt(msg.X, msg.Y)
	switch {
	case inside && msg.Button == tea.MouseButtonLeft:
		return m.runMenuItem(i)
	case inside:
		return nil
	}
	m.menu = nil // click outside closes; a right click re-opens below
	if msg.Button == tea.MouseButtonRight {
		return m.onMouse(msg)
	}
	return nil
}

// render returns the menu as lines of equal width.
func (mn *menuState) render() []string {
	w := mn.width()
	inner := w - 2
	border := lipgloss.NewStyle().Foreground(lipgloss.Color("62"))
	lines := []string{border.Render("╭" + strings.Repeat("─", inner) + "╮")}
	for i, it := range mn.items {
		if it.sep {
			lines = append(lines, border.Render("├"+strings.Repeat("─", inner)+"┤"))
			continue
		}
		text := " " + it.label
		pad := inner - lipgloss.Width(text) - lipgloss.Width(it.hint) - 1
		text += strings.Repeat(" ", maxInt(pad, 1)) + it.hint + " "
		text = ansi.Truncate(text, inner, "")
		switch {
		case i == mn.cur && it.enabled:
			text = cSel.Render(text)
		case !it.enabled:
			text = cDim.Render(text)
		}
		lines = append(lines, border.Render("│")+text+border.Render("│"))
	}
	return append(lines, border.Render("╰"+strings.Repeat("─", inner)+"╯"))
}

// overlay draws the menu over screen lines.
func (mn *menuState) overlay(screen []string) {
	w := mn.width()
	for i, ml := range mn.render() {
		y := mn.y + i
		if y < 0 || y >= len(screen) {
			continue
		}
		line := screen[y]
		screen[y] = ansi.Truncate(line, mn.x, "") + "\x1b[m" + ml + "\x1b[m" + sgrBefore(line, mn.x+w) + ansi.TruncateLeft(line, mn.x+w, "")
	}
}

// sgrBefore returns the SGR sequences in effect at visible column col of s,
// so the part of a line to the right of an overlay keeps its colours
// (ansi.TruncateLeft drops them).
func sgrBefore(s string, col int) string {
	var seqs []string
	w := 0
	for i := 0; i < len(s) && w < col; {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) && s[j] == 'm' {
				seq := s[i : j+1]
				if seq == "\x1b[m" || seq == "\x1b[0m" {
					seqs = seqs[:0]
				}
				seqs = append(seqs, seq)
			}
			i = j + 1
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		w += ansi.StringWidth(s[i : i+size])
		i += size
	}
	return strings.Join(seqs, "")
}
