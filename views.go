package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	cTitle      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212"))
	cDim        = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	cErr        = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	cSel        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("62"))
	cBox        = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("62")).Padding(1, 2)
	cTabOn      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("62"))
	cTabOff     = lipgloss.NewStyle().Foreground(lipgloss.Color("250")).Background(lipgloss.Color("236"))
	cBar        = lipgloss.NewStyle().Foreground(lipgloss.Color("250")).Background(lipgloss.Color("235"))
	cPrefix     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("16")).Background(lipgloss.Color("214"))
	cNormal     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("33"))
	cInsert     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("16")).Background(lipgloss.Color("78"))
	cHdrOn      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("62"))
	cHdrOff     = lipgloss.NewStyle().Foreground(lipgloss.Color("250")).Background(lipgloss.Color("238"))
	cDivider    = lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("│")
	cWinBtn     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#1F5FA8"))
	cWinClose   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#B3261E"))
	cHdrMoveSrc = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#A35F00"))
	cHdrMoveDst = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#1E7B34"))
	cDividerOn  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214")).Render("┃")
	cStateDot   = map[PaneState]string{
		PaneIdle:       "○",
		PaneConnecting: "◌",
		PaneConnected:  "●",
		PaneDead:       "✕",
	}
)

func (m *model) View() string {
	if m.w < 1 || m.h < 1 {
		return ""
	}
	switch m.mode {
	case modeTerm:
		return m.viewTerm()
	case modeHosts:
		return m.screen(m.viewHosts())
	case modeSessions:
		return m.screen(m.viewSessions())
	case modeForm:
		return m.screen(m.viewForm())
	case modePicker:
		return m.screen(m.viewPicker())
	case modeInput:
		return m.screen(cTitle.Render(m.input.title) + "\n\n" + m.input.ti.View() + "\n\n" + cDim.Render(T("input.help")))
	case modeConfirm:
		return m.screen(cTitle.Render(m.confirm.text))
	case modeHelp:
		return m.viewHelp()
	}
	return ""
}

// screen centres content in a bordered box and appends the status line.
func (m *model) screen(content string) string {
	box := cBox.Render(content)
	if m.status != "" && time.Since(m.statusAt) < 6*time.Second {
		box += "\n" + cDim.Render(m.status)
	}
	return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, box)
}

func authLabel(h Host) string {
	switch {
	case h.Password != "" && h.KeyPath != "":
		return "pw+key"
	case h.Password != "":
		return "pw"
	case h.KeyPath != "":
		return "key"
	}
	return "-"
}

func (m *model) viewHosts() string {
	var b strings.Builder
	vs := T("vault.unlock")
	if m.vault.Unlocked() {
		vs = T("vault.lock")
	}
	b.WriteString(cTitle.Render(T("app.title")+" — "+T("hosts.title")) + "  " + cDim.Render("["+vs+": v]") + "\n\n")
	if len(m.store.Hosts) == 0 {
		b.WriteString(cDim.Render(T("hosts.empty")) + "\n")
	}
	nameW := 8
	for _, h := range m.store.Hosts {
		nameW = maxInt(nameW, lipgloss.Width(h.Name))
	}
	nameW = minInt(nameW, 28)
	for i, h := range m.store.Hosts {
		line := fmt.Sprintf("%-*s  %-40s  %s", nameW, ansi.Truncate(h.Name, nameW, "…"), ansi.Truncate(h.Target(), 40, "…"), authLabel(h))
		if i == m.hostCur {
			b.WriteString(cSel.Render("▶ "+line) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	b.WriteString("\n" + cDim.Render(wrap(T("hosts.help"), 78)))
	return b.String()
}

func (m *model) viewSessions() string {
	var b strings.Builder
	b.WriteString(cTitle.Render(T("app.title")+" — "+T("sessions.title")) + "\n\n")
	list := m.sortedSessions()
	if len(list) == 0 {
		b.WriteString(cDim.Render(wrap(T("sessions.empty"), 70)) + "\n")
	}
	for i, s := range list {
		name := s.Name
		if name == lastSessionName {
			name = T("sessions.last")
		}
		line := fmt.Sprintf("%-34s  %s  %s", ansi.Truncate(name, 34, "…"), T("sessions.tabs", len(s.Tabs), s.PaneCount()), s.Saved.Format("2006-01-02 15:04"))
		if i == m.sessCur {
			b.WriteString(cSel.Render("▶ "+line) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	b.WriteString("\n" + cDim.Render(wrap(T("sessions.help"), 78)))
	return b.String()
}

func (m *model) viewForm() string {
	var b strings.Builder
	title := T("form.add")
	if m.form.editID != "" {
		title = T("form.edit")
	}
	b.WriteString(cTitle.Render(title) + "\n\n")
	for i, f := range m.form.fields {
		label := T(m.form.labels[i])
		style := cDim
		if i == m.form.focus {
			style = cTitle
		}
		b.WriteString(style.Render(fmt.Sprintf("%-32s", label)) + f.View() + "\n")
	}
	if m.form.err != "" {
		b.WriteString("\n" + cErr.Render(m.form.err) + "\n")
	}
	b.WriteString("\n" + cDim.Render(wrap(T("form.help"), 76)))
	return b.String()
}

func (m *model) viewPicker() string {
	var b strings.Builder
	b.WriteString(cTitle.Render(T("picker.title")) + "\n\n" + m.picker.filter.View() + "\n\n")
	row := 0
	line := func(text string) {
		if row == m.picker.cur {
			b.WriteString(cSel.Render("▶ "+text) + "\n")
		} else {
			b.WriteString("  " + text + "\n")
		}
		row++
	}
	if m.picker.same != nil {
		line(T("picker.same") + " (" + m.picker.same.Name + ")")
	}
	for _, h := range m.pickerItems() {
		line(fmt.Sprintf("%-24s %s", ansi.Truncate(h.Name, 24, "…"), h.Target()))
	}
	b.WriteString("\n" + cDim.Render(T("picker.help")))
	return b.String()
}

func wrap(s string, w int) string { return ansi.Wordwrap(s, w, "") }

// -------------------------------------------------------- workspace

func (m *model) viewTerm() string {
	if m.w < 20 || m.h < 5 {
		return T("msg.toosmall")
	}
	t := m.currentTab()
	body := m.renderTab(t)
	lines := append([]string{m.tabBar()}, body...)
	if m.easy {
		bar, _ := m.easyBar()
		lines = append(lines, bar)
	} else {
		lines = append(lines, m.statusBar())
	}
	if m.menu != nil {
		m.menu.overlay(lines)
	}
	return strings.Join(lines, "\n")
}

func (m *model) tabBar() string {
	var parts []string
	for i, t := range m.tabs {
		label := fmt.Sprintf(" %d:%s ", i+1, t.Name)
		if i == m.active {
			parts = append(parts, cTabOn.Render(label))
		} else {
			parts = append(parts, cTabOff.Render(label))
		}
	}
	line := strings.Join(parts, cBar.Render(" "))
	line = ansi.Truncate(line, m.w, "")
	pad := m.w - lipgloss.Width(line)
	if pad > 0 {
		line += cBar.Render(strings.Repeat(" ", pad))
	}
	return line
}

// modeBadge is the coloured indicator of the current mode (and zoom).
func (m *model) modeBadge() string {
	right := ""
	if t := m.currentTab(); t != nil && t.Zoom {
		right = cPrefix.Render(" "+T("status.zoom")+" ") + " "
	}
	switch {
	case m.copy != nil && m.copy.anchor != nil && m.copy.line:
		right += cPrefix.Render(" " + T("status.visualline") + " ")
	case m.copy != nil && m.copy.anchor != nil:
		right += cPrefix.Render(" " + T("status.visual") + " ")
	case m.copy != nil:
		right += cPrefix.Render(" " + T("status.copy") + " ")
	case m.prefix:
		right += cPrefix.Render(" " + T("status.prefix") + " ")
	case m.normal:
		right += cNormal.Render(" " + T("status.normal") + " ")
	default:
		right += cInsert.Render(" " + T("status.insert") + " ")
	}
	return right
}

func (m *model) statusBar() string {
	left := T("status.hint")
	if m.status != "" && time.Since(m.statusAt) < 6*time.Second {
		left = m.status
	}
	right := m.modeBadge()
	left = ansi.Truncate(" "+left, maxInt(m.w-lipgloss.Width(right)-1, 0), "…")
	pad := m.w - lipgloss.Width(left) - lipgloss.Width(right)
	if pad < 0 {
		pad = 0
	}
	return cBar.Render(left+strings.Repeat(" ", pad)) + right
}

func (m *model) renderTab(t *Tab) []string {
	a := m.area()
	header := m.headerRows(t) == 1
	var lines []string
	if t.Zoom {
		lines = m.paneBlock(t, t.Focus, a.W, a.H, true, true)
	} else {
		lines = m.renderNode(t, t.Root, header)
	}
	return fit(lines, a.W, a.H)
}

func (m *model) renderNode(t *Tab, n *Node, header bool) []string {
	r := n.Rect
	switch n.Dir {
	case DirH:
		left := fit(m.renderNode(t, n.A, header), n.A.Rect.W, r.H)
		right := fit(m.renderNode(t, n.B, header), n.B.Rect.W, r.H)
		div := cDivider
		if m.drag != nil && m.drag.node == n {
			div = cDividerOn
		}
		out := make([]string, r.H)
		for i := range out {
			out[i] = left[i] + div + right[i]
		}
		return out
	case DirV:
		return append(fit(m.renderNode(t, n.A, header), n.A.Rect.W, n.A.Rect.H),
			fit(m.renderNode(t, n.B, header), n.B.Rect.W, n.B.Rect.H)...)
	}
	return m.paneBlock(t, n, r.W, r.H, header, n == t.Focus)
}

func (m *model) paneBlock(t *Tab, n *Node, w, h int, header, focused bool) []string {
	p := n.Pane
	var lines []string
	if header {
		lines = append(lines, m.paneHeader(t, p, w, focused))
	}
	return append(lines, p.RenderLines(focused)...)
}

// Window buttons drawn at the right end of each pane title bar.
const (
	winBtnW   = 3 // width of each button
	winMinW   = 12
	winZoomOn = " ▣ "
	winZoom   = " □ "
	winClose  = " ✕ "
	winMove   = " ✥ "
)

// winButtons returns which buttons a pane title bar of width w shows.
func (m *model) winButtons(t *Tab, w int) (move, zoom, close bool) {
	multi := len(t.Root.Leaves()) > 1
	switch {
	case w >= winMinW+winBtnW:
		return multi && !t.Zoom, multi, true
	case w >= winMinW:
		return false, multi, true
	}
	return false, false, w >= winBtnW+4
}

func (m *model) paneHeader(t *Tab, p *Pane, w int, focused bool) string {
	title := p.Title
	if title == "" {
		title = "-"
	}
	st := cHdrOff
	if focused {
		st = cHdrOn
	}
	move, zoom, closeBtn := m.winButtons(t, w)
	var btns string
	bw := 0
	if m.moving != nil {
		switch {
		case m.moving.src.Pane == p:
			st = cHdrMoveSrc
		case m.moving.dst != nil && m.moving.dst.Pane == p:
			st = cHdrMoveDst
		}
	}
	if move {
		btns += cWinBtn.Render(winMove)
		bw += winBtnW
	}
	if zoom {
		z := winZoom
		if t.Zoom {
			z = winZoomOn
		}
		btns += cWinBtn.Render(z)
		bw += winBtnW
	}
	if closeBtn {
		btns += cWinClose.Render(winClose)
		bw += winBtnW
	}
	text := ansi.Truncate(fmt.Sprintf(" %s %s ", cStateDot[p.State()], title), maxInt(w-bw, 0), "…")
	return st.Width(maxInt(w-bw, 0)).MaxWidth(maxInt(w-bw, 0)).Inline(true).Render(text) + btns
}

// headerButtonAt reports the window button (if any) at body coordinates.
func (m *model) headerButtonAt(t *Tab, x, y int) (*Node, string) {
	if m.headerRows(t) == 0 {
		return nil, ""
	}
	leaves := t.Root.Leaves()
	if t.Zoom {
		leaves = []*Node{t.Focus}
	}
	for _, l := range leaves {
		r := l.Rect
		if y != r.Y || x < r.X || x >= r.X+r.W {
			continue
		}
		move, zoom, closeBtn := m.winButtons(t, r.W)
		right := r.X + r.W
		for _, b := range []struct {
			on  bool
			act string
		}{{closeBtn, "close"}, {zoom, "zoom"}, {move, "move"}} {
			if !b.on {
				continue
			}
			if x >= right-winBtnW && x < right {
				return l, b.act
			}
			right -= winBtnW
		}
		return nil, ""
	}
	return nil, ""
}

// fit forces lines to exactly h rows of width w.
func fit(lines []string, w, h int) []string {
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, strings.Repeat(" ", maxInt(w, 0)))
	}
	return lines
}

// viewHelp shows the help as a single scrollable list.
func (m *model) viewHelp() string {
	lines := strings.Split(T("help.body"), "\n")
	visible := maxInt(m.h-7, 5) // box: border+padding (4) + title (2) + status line (1)
	if len(lines) <= visible {
		m.helpScroll = 0
		return m.screen(cTitle.Render(T("help.title")) + "\n\n" + strings.Join(lines, "\n"))
	}
	// the last two lines (blank + footer) stay pinned
	body, footer := lines[:len(lines)-2], lines[len(lines)-1]
	visible = maxInt(visible-2, 3)
	m.helpScroll = clamp(m.helpScroll, 0, len(body)-visible)
	view := body[m.helpScroll : m.helpScroll+visible]
	pos := fmt.Sprintf("(%d-%d/%d)", m.helpScroll+1, m.helpScroll+visible, len(body))
	return m.screen(cTitle.Render(T("help.title")) + " " + cDim.Render(pos) + "\n\n" + strings.Join(view, "\n") + "\n\n" + cDim.Render(footer))
}
