package main

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) Close() error                { return nil }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// testModel returns a model with one tab whose pane is "connected" to buf.
func testModel(t *testing.T) (*model, *Pane, *syncBuf) {
	t.Helper()
	t.Setenv("SSHTUI_NOCLIP", "1")
	t.Setenv("SSHTUI_HOME", t.TempDir())
	st, err := OpenStore()
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(st, options{})
	m.w, m.h = 80, 24
	p := &Pane{HostID: "x", Title: "t"}
	leaf := newLeaf(p)
	m.tabs = []*Tab{{Name: "t", Root: leaf, Focus: leaf}}
	m.mode = modeTerm
	buf := &syncBuf{}
	p.mu.Lock()
	p.stdin, p.state = buf, PaneConnected
	p.mu.Unlock()
	m.relayout()
	return m, p, buf
}

func mouse(x, y int, b tea.MouseButton, a tea.MouseAction) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Button: b, Action: a}
}

func key(s string) tea.KeyMsg {
	if len(s) == 1 {
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
	switch s {
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "ctrl+space":
		return tea.KeyMsg{Type: tea.KeyCtrlAt}
	}
	panic(s)
}

func waitUntil(t *testing.T, f func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if f() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

func TestMouseSelectionCopies(t *testing.T) {
	m, p, _ := testModel(t)
	p.Print("hello world foo\nsecond line")
	// body starts at screen row 1; select columns 6..10 of the first line
	// row 0 = tabs, row 1 = pane title bar, row 2 = first terminal line
	m.onMouse(mouse(6, 2, tea.MouseButtonLeft, tea.MouseActionPress))
	m.onMouse(mouse(10, 2, tea.MouseButtonLeft, tea.MouseActionMotion))
	m.onMouse(mouse(10, 2, tea.MouseButtonNone, tea.MouseActionRelease))
	if m.clip != "world" {
		t.Fatalf("clip = %q", m.clip)
	}
	if !strings.Contains(strings.Join(p.RenderLines(true), ""), "\x1b[7m") {
		t.Fatal("selection should be highlighted with reverse video")
	}
}

func TestDoubleAndTripleClick(t *testing.T) {
	m, p, _ := testModel(t)
	p.Print("alpha beta gamma\nnext")
	click := func() {
		m.onMouse(mouse(8, 2, tea.MouseButtonLeft, tea.MouseActionPress))
		m.onMouse(mouse(8, 2, tea.MouseButtonNone, tea.MouseActionRelease))
	}
	click()
	click()
	if m.clip != "beta" {
		t.Fatalf("double click should copy the word, got %q", m.clip)
	}
	click()
	if m.clip != "alpha beta gamma" {
		t.Fatalf("triple click should copy the line, got %q", m.clip)
	}
}

func TestCopyModeVim(t *testing.T) {
	m, p, _ := testModel(t)
	p.Print("one two three")
	m.keyTerm(tea.KeyMsg{Type: tea.KeyCtrlB})
	m.keyTerm(key("["))
	if m.copy == nil {
		t.Fatal("copy mode should be active")
	}
	for _, k := range []string{"0", "w", "v", "e"} { // e is unmapped: ignored
		m.keyCopy(key(k))
	}
	m.keyCopy(key("$"))
	m.keyCopy(key("y"))
	if m.clip != "two three" {
		t.Fatalf("clip = %q", m.clip)
	}
	if m.copy != nil {
		t.Fatal("yank should leave copy mode")
	}
}

func TestNormalModeAndStatus(t *testing.T) {
	m, p, buf := testModel(t)
	m.keyTerm(key("ctrl+space"))
	if !m.normal {
		t.Fatal("ctrl+space should enter NORMAL mode")
	}
	m.keyTerm(key("x"))     // close pane command, not sent to the remote
	if buf.String() != "" { // would have been "x"
		t.Fatalf("NORMAL mode must not send keys, got %q", buf.String())
	}
	if len(m.tabs) != 0 {
		t.Fatal("x in NORMAL mode closes the pane (and last tab)")
	}
	_ = p
}

func TestInsertSendsKeys(t *testing.T) {
	m, _, buf := testModel(t)
	m.keyTerm(key("a"))
	waitUntil(t, func() bool { return buf.String() == "a" })
}

func TestMouseReportingAndForwarding(t *testing.T) {
	m, p, buf := testModel(t)
	p.Print("\x1b[?1000h\x1b[?1006h")
	if !p.MouseReporting() {
		t.Fatal("mouse reporting should be detected")
	}
	m.onMouse(mouse(4, 4, tea.MouseButtonLeft, tea.MouseActionPress))
	m.onMouse(mouse(4, 4, tea.MouseButtonNone, tea.MouseActionRelease))
	waitUntil(t, func() bool {
		return strings.Contains(buf.String(), "\x1b[<0;5;3M") && strings.Contains(buf.String(), "\x1b[<0;5;3m")
	})
	if m.clip != "" || p.Sel != nil {
		t.Fatal("forwarded click must not start a local selection")
	}
	// Shift bypasses forwarding and selects locally.
	msg := mouse(1, 2, tea.MouseButtonLeft, tea.MouseActionPress)
	msg.Shift = true
	m.onMouse(msg)
	if m.msel == nil {
		t.Fatal("shift+click should select locally")
	}
	p.Print("\x1b[?1000l\x1b[?1006l")
	if p.MouseReporting() {
		t.Fatal("mouse reporting should be off")
	}
}

func TestContextMenuPaste(t *testing.T) {
	m, _, buf := testModel(t)
	m.clip = "pasted text"
	m.onMouse(mouse(10, 5, tea.MouseButtonRight, tea.MouseActionPress))
	if m.menu == nil {
		t.Fatal("right click should open the menu")
	}
	idx := -1
	for i, it := range m.menu.items {
		if it.label == T("menu.paste") {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("no paste item")
	}
	x, y := m.menu.x+3, m.menu.y+1+idx
	m.onMouse(mouse(x, y, tea.MouseButtonLeft, tea.MouseActionPress))
	if m.menu != nil {
		t.Fatal("menu should close after choosing an item")
	}
	waitUntil(t, func() bool { return strings.Contains(buf.String(), "pasted text") })

	// Rendering the overlay keeps the screen size.
	m.onMouse(mouse(70, 20, tea.MouseButtonRight, tea.MouseActionPress))
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 24 || m.menu.x+m.menu.width() > 80 || m.menu.y+m.menu.height() > 24 {
		t.Fatalf("menu out of screen: %d lines, menu %+v", len(lines), m.menu)
	}
}

func TestMenuKeyboard(t *testing.T) {
	m, _, _ := testModel(t)
	m.keyTerm(tea.KeyMsg{Type: tea.KeyCtrlB})
	m.keyTerm(key("."))
	if m.menu == nil {
		t.Fatal(". should open the menu")
	}
	m.keyTerm(key("esc"))
	if m.menu != nil {
		t.Fatal("esc closes the menu")
	}
}

func TestHelpIsASingleScrollableColumn(t *testing.T) {
	m, _, _ := testModel(t)
	m.h = 20
	for _, l := range languages {
		setLang(l)
		m.mode, m.helpScroll = modeHelp, 0
		view := m.View()
		if n := len(strings.Split(view, "\n")); n > m.h {
			t.Errorf("%s help view has %d lines for a %d-line screen", l, n, m.h)
		}
		m.onKey(tea.KeyMsg{Type: tea.KeyPgDown})
		if m.helpScroll == 0 || m.mode != modeHelp {
			t.Errorf("%s help should scroll and stay open", l)
		}
		m.onKey(key("q"))
		if m.mode == modeHelp {
			t.Errorf("%s help should close on any other key", l)
		}
	}
	setLang("en")
}

func TestEasyBar(t *testing.T) {
	m, _, _ := testModel(t)
	m.w = 140
	m.relayout()
	m.relayout()
	if m.area().H != 22 {
		t.Fatalf("easy mode must not use an extra row, body = %d", m.area().H)
	}
	if n := len(strings.Split(m.View(), "\n")); n != 24 {
		t.Fatalf("view has %d lines", n)
	}
	// create a second pane to have two (x) buttons
	m.split(DirH, "")
	m.relayout()
	if len(m.currentTab().Root.Leaves()) != 2 {
		t.Fatal("split should create 2 panes")
	}
	// window-style ✕ on the first pane's title bar closes it
	first := m.currentTab().Root.Leaves()[0]
	cx := first.Rect.X + first.Rect.W - 2
	m.onMouse(mouse(cx, first.Rect.Y+1, tea.MouseButtonLeft, tea.MouseActionPress))
	if len(m.currentTab().Root.Leaves()) != 1 {
		t.Fatal("clicking ✕ on the title bar should close that pane")
	}
	// zoom button exists only with several panes; with one pane only ✕ is shown
	if mv, z, c := m.winButtons(m.currentTab(), 60); mv || z || !c {
		t.Fatal("single pane: only the close button")
	}
	// the bottom bar no longer lists panes, so it does not grow
	for i := 0; i < 3; i++ {
		m.split(DirV, "")
		m.relayout()
	}
	_, items := m.easyBar()
	if len(items) != 5 {
		t.Fatalf("bar should have a fixed set of 5 buttons, got %d", len(items))
	}
	if bar, _ := m.easyBar(); lipgloss.Width(bar) != m.w {
		t.Fatalf("footer width %d != %d", lipgloss.Width(bar), m.w)
	}
	// zoom button on a title bar
	tab := m.currentTab()
	l := tab.Root.Leaves()[1]
	m.relayout()
	zx := l.Rect.X + l.Rect.W - 5 // [✥][□][✕]: □ is 4-6 cells from the right
	m.onMouse(mouse(zx, l.Rect.Y+1, tea.MouseButtonLeft, tea.MouseActionPress))
	if !tab.Zoom || tab.Focus != l {
		t.Fatal("□ should zoom that pane")
	}
	m.relayout()
	m.onMouse(mouse(zx2(m), 1, tea.MouseButtonLeft, tea.MouseActionPress))
	if tab.Zoom {
		t.Fatal("▣ on the zoomed pane should unzoom")
	}
	m.relayout()
	// lock-vault button wipes the key
	_ = m.vault.SetKey(make([]byte, 32))
	_, items = m.easyBar()
	vb := items[len(items)-2]
	m.onMouse(mouse(vb.x+2, m.h-1, tea.MouseButtonLeft, tea.MouseActionPress))
	if m.vault.Unlocked() {
		t.Fatal("the lock button should lock the vault")
	}
	// close session asks for confirmation
	_, items = m.easyBar()
	last := items[len(items)-1]
	m.onMouse(mouse(last.x+2, m.h-1, tea.MouseButtonLeft, tea.MouseActionPress))
	if m.mode != modeConfirm {
		t.Fatal("close session should ask for confirmation")
	}
	m.onKey(key("y"))
	if len(m.tabs) != 0 || m.mode != modeHosts {
		t.Fatalf("session should be closed, tabs=%d mode=%v", len(m.tabs), m.mode)
	}
	if _, ok := m.findSession(lastSessionName); !ok {
		t.Fatal("layout should be kept as last session")
	}
}

func TestDividerDrag(t *testing.T) {
	for _, dir := range []Dir{DirH, DirV} {
		m, _, _ := testModel(t)
		m.split(dir, "")
		m.relayout()
		root := m.currentTab().Root
		var x, y int
		if dir == DirH {
			x, y = root.A.Rect.X+root.A.Rect.W, 5
		} else {
			x, y = 10, root.B.Rect.Y+1 // header row of the bottom pane, screen coords
		}
		before := root.Ratio
		// press 1 cell off the divider (forgiving hit area), motion without a button
		px := x
		if dir == DirH {
			px = x - 1
		}
		m.onMouse(mouse(px, y, tea.MouseButtonLeft, tea.MouseActionPress))
		if m.drag == nil {
			t.Fatalf("dir %v: press near the divider should start a drag", dir)
		}
		if dir == DirH {
			m.onMouse(mouse(20, y, tea.MouseButtonNone, tea.MouseActionMotion))
		} else {
			m.onMouse(mouse(x, 6, tea.MouseButtonNone, tea.MouseActionMotion))
		}
		m.onMouse(mouse(20, 6, tea.MouseButtonNone, tea.MouseActionRelease))
		if m.drag != nil || root.Ratio >= before {
			t.Fatalf("dir %v: ratio %v -> %v, drag=%v", dir, before, root.Ratio, m.drag)
		}
	}
}

func TestEasyModeOnByDefault(t *testing.T) {
	m, _, _ := testModel(t)
	if !m.easy {
		t.Fatal("easy mode should be on by default")
	}
}

// zx2 is the x of the zoom button of the zoomed (full width) pane.
func zx2(m *model) int { return m.w - 5 }

func TestEasyFooterNarrow(t *testing.T) {
	m, _, _ := testModel(t)
	for _, w := range []int{30, 50, 80, 200} {
		m.w = w
		bar, items := m.easyBar()
		if lipgloss.Width(bar) > w {
			t.Fatalf("w=%d: footer is %d wide", w, lipgloss.Width(bar))
		}
		for _, it := range items {
			if it.x+it.w > w {
				t.Fatalf("w=%d: button outside the screen", w)
			}
		}
	}
}

func TestMovePaneByDragging(t *testing.T) {
	m, p1, _ := testModel(t)
	m.w = 120
	m.relayout()
	m.split(DirH, "")
	m.relayout()
	tab := m.currentTab()
	ls := tab.Root.Leaves()
	p2 := ls[1].Pane
	// ✥ of the left pane is the third button from the right: 7-9 cells
	mx := ls[0].Rect.X + ls[0].Rect.W - 8
	m.onMouse(mouse(mx, ls[0].Rect.Y+1, tea.MouseButtonLeft, tea.MouseActionPress))
	if m.moving == nil {
		t.Fatal("pressing ✥ should start moving the pane")
	}
	tx := ls[1].Rect.X + 5
	m.onMouse(mouse(tx, 8, tea.MouseButtonLeft, tea.MouseActionMotion))
	if m.moving.dst != ls[1] {
		t.Fatal("target should be highlighted while dragging")
	}
	m.onMouse(mouse(tx, 8, tea.MouseButtonNone, tea.MouseActionRelease))
	if ls[0].Pane != p2 || ls[1].Pane != p1 || tab.Focus != ls[1] {
		t.Fatal("dropping on the other pane should swap them and keep focus on the moved pane")
	}
	// keyboard: Ctrl+B { moves it back
	m.keyPrefix("{")
	if ls[0].Pane != p1 {
		t.Fatal("Ctrl+B { should move the pane to the previous position")
	}
}

func TestOverlayKeepsColours(t *testing.T) {
	line := "\x1b[m\x1b[1;38;2;255;0;0mabcdefghij\x1b[m"
	if got := sgrBefore(line, 5); got != "\x1b[m\x1b[1;38;2;255;0;0m" {
		t.Fatalf("got %q", got)
	}
}

func TestGroupedKeysAreSplitInCopyMode(t *testing.T) {
	m, p, buf := testModel(t)
	p.Print("one two three")
	m.onKey(tea.KeyMsg{Type: tea.KeyCtrlB})
	m.onKey(key("["))
	m.onKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("0wv$y")})
	if m.clip != "two three" {
		t.Fatalf("grouped keys should act one by one, clip = %q", m.clip)
	}
	// in INSERT mode grouped keys still go to the remote unchanged
	m.onKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("ls")})
	waitUntil(t, func() bool { return buf.String() == "ls" })
}
