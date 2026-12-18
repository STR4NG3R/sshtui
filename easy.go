package main

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Button colours: white bold text on dark backgrounds for readability on any theme.
var (
	btnStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF"))
	cBtn      = btnStyle.Background(lipgloss.Color("#3B4252")) // neutral
	cBtnGreen = btnStyle.Background(lipgloss.Color("#1E7B34")) // splits
	cBtnBlue  = btnStyle.Background(lipgloss.Color("#1F5FA8")) // tab / zoom
	cBtnAmber = btnStyle.Background(lipgloss.Color("#A35F00")) // vault: lock
	cBtnPurp  = btnStyle.Background(lipgloss.Color("#6A3FA0")) // vault: unlock
	cBtnRed   = btnStyle.Background(lipgloss.Color("#B3261E")) // close session
	cBtnX     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FF8A80")).Background(lipgloss.Color("#3B4252"))
	cBtnXSel  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#B3261E"))
)

// barItem is a clickable region of the easy-mode bar.
type barItem struct {
	x, w int
	act  func() tea.Cmd
}

func (m *model) toggleEasy() {
	m.easy = !m.easy
	m.store.Cfg.NoEasy = !m.easy
	_ = m.store.SaveConfig()
	if m.easy {
		m.setStatus(T("easy.on"))
	} else {
		m.setStatus(T("easy.off"))
	}
}

// lockVault wipes the decryption key (and the sudo timestamp), so the next
// access to saved passwords asks for authentication again. Open sessions stay
// connected.
func (m *model) lockVault() tea.Cmd {
	m.vault.Lock()
	m.pending = nil
	m.setStatus(T("vault.locked"))
	return func() tea.Msg { forgetSudo(); return nil }
}

// toggleVault locks the vault, or unlocks it when it is locked.
func (m *model) toggleVault() tea.Cmd {
	if m.vault.Unlocked() {
		return m.lockVault()
	}
	return m.withUnlock(func() tea.Cmd { return nil })
}

func (m *model) closeSession() tea.Cmd {
	m.exitCopy()
	m.autosave() // keep the layout so it can be restored with "last session"
	for _, t := range m.tabs {
		for _, l := range t.Root.Leaves() {
			l.Pane.Destroy()
		}
	}
	m.tabs, m.active = nil, 0
	m.prefix, m.normal = false, false
	m.menu, m.fwd, m.msel, m.drag = nil, nil, nil, nil
	m.mode = modeHosts
	m.setStatus(T("easy.closed"))
	return nil
}

func (m *model) askCloseSession() {
	m.confirm = confirmState{text: T("easy.confirmclose"), onYes: m.closeSession}
	m.mode = modeConfirm
}

// easyBar renders the single footer line of easy mode and returns its
// clickable regions:
//
//	[| Split] [─ Split] [+ Tab]  status message …   [Lock vault] [(x) Close session] INSERT
//
// Panes are closed and zoomed with the buttons on their own title bar.
func (m *model) easyBar() (string, []barItem) {
	var items []barItem
	var b strings.Builder
	pos := 0
	add := func(styled string, act func() tea.Cmd) {
		w := lipgloss.Width(styled)
		if act != nil {
			items = append(items, barItem{x: pos, w: w, act: act})
		}
		b.WriteString(styled)
		pos += w
	}
	key := func(k string) func() tea.Cmd { return func() tea.Cmd { return m.keyPrefix(k) } }

	vaultLabel, vaultStyle := " "+T("vault.lock")+" ", cBtnAmber
	if !m.vault.Unlocked() {
		vaultLabel, vaultStyle = " "+T("vault.unlock")+" ", cBtnPurp
	}
	left := []struct {
		s   string
		act func() tea.Cmd
	}{
		{cBtnGreen.Render(" | " + T("easy.split") + " "), key("%")},
		{cBtnGreen.Render(" ─ " + T("easy.split") + " "), key("\"")},
		{cBtnBlue.Render(" + " + T("easy.tab") + " "), key("c")},
	}
	right := []struct {
		s   string
		act func() tea.Cmd
	}{
		{vaultStyle.Render(vaultLabel), m.toggleVault},
		{cBtnRed.Render(" (x) " + T("easy.closesession") + " "), func() tea.Cmd { m.askCloseSession(); return nil }},
	}
	badge := m.modeBadge()
	gap := cBar.Render(" ")

	rightW := lipgloss.Width(badge)
	for _, r := range right {
		rightW += lipgloss.Width(r.s) + 1
	}
	// On narrow screens drop buttons from the left first, then from the right.
	for len(left) > 0 {
		lw := 1
		for _, l := range left {
			lw += lipgloss.Width(l.s) + 1
		}
		if lw+rightW <= m.w {
			break
		}
		left = left[:len(left)-1]
	}
	for len(left) == 0 && len(right) > 0 && rightW > m.w {
		rightW -= lipgloss.Width(right[0].s) + 1
		right = right[1:]
	}

	add(gap, nil)
	for _, l := range left {
		add(l.s, l.act)
		add(gap, nil)
	}
	msg := ""
	if m.status != "" && time.Since(m.statusAt) < 6*time.Second {
		msg = m.status
	}
	room := m.w - pos - rightW
	if room > 0 {
		text := ansi.Truncate(msg, maxInt(room-1, 0), "…")
		add(cBar.Render(text+strings.Repeat(" ", room-lipgloss.Width(text))), nil)
	}
	for _, r := range right {
		add(r.s, r.act)
		add(gap, nil)
	}
	add(badge, nil)
	return ansi.Truncate(b.String(), m.w, ""), items
}

func (m *model) clickEasy(x int) tea.Cmd {
	m.exitCopy()
	_, items := m.easyBar()
	for _, it := range items {
		if x >= it.x && x < it.x+it.w {
			return it.act()
		}
	}
	return nil
}
