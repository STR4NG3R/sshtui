package main

import (
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	uv "github.com/charmbracelet/ultraviolet"
)

const wheelStep = 3

// dragState tracks a divider being dragged with the left button.
type dragState struct{ node *Node }

// moveState tracks a pane being dragged by its ✥ button to another position.
type moveState struct {
	src, dst *Node
}

// swapPanes exchanges the contents of two leaves (layout stays the same).
func (m *model) swapPanes(t *Tab, a, b *Node) {
	if a == nil || b == nil || a == b {
		return
	}
	a.Pane, b.Pane = b.Pane, a.Pane
	t.Focus = b
	a.Pane.dirty.Store(true)
	b.Pane.dirty.Store(true)
	m.relayout()
	m.autosave()
}

// swapWithNeighbour moves the focused pane one position (d = -1 or +1).
func (m *model) swapWithNeighbour(d int) {
	t := m.currentTab()
	ls := t.Root.Leaves()
	if len(ls) < 2 || t.Zoom {
		return
	}
	for i, l := range ls {
		if l == t.Focus {
			m.swapPanes(t, l, ls[(i+d+len(ls))%len(ls)])
			return
		}
	}
}

// fwdState tracks a button press forwarded to a remote application.
type fwdState struct {
	node *Node
	btn  uv.MouseButton
}

// mouseSel tracks a text selection made with the left button.
type mouseSel struct {
	node   *Node
	anchor Pos
	clicks int
}

func (m *model) leafAt(t *Tab, x, y int) *Node {
	if t.Zoom {
		return t.Focus
	}
	for _, l := range t.Root.Leaves() {
		r := l.Rect
		if x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
			return l
		}
	}
	return nil
}

// dividerAt finds a split whose divider is at (x, y): the vertical bar of a
// left|right split, or the header row of the bottom pane of a top/bottom split.
func dividerAt(n *Node, x, y, tol int) *Node {
	if n.IsLeaf() {
		return nil
	}
	r := n.Rect
	if x < r.X || x >= r.X+r.W || y < r.Y || y >= r.Y+r.H {
		return nil
	}
	switch n.Dir {
	case DirH:
		if abs(x-(n.A.Rect.X+n.A.Rect.W)) <= tol {
			return n
		}
	case DirV:
		if y <= n.B.Rect.Y && y >= n.B.Rect.Y-tol {
			return n
		}
	}
	if d := dividerAt(n.A, x, y, tol); d != nil {
		return d
	}
	return dividerAt(n.B, x, y, tol)
}

// origin returns the body coordinates of the first terminal cell of leaf l.
func (m *model) origin(t *Tab, l *Node) (int, int) {
	return l.Rect.X, l.Rect.Y + m.headerRows(t)
}

func mapButton(b tea.MouseButton) uv.MouseButton {
	switch b {
	case tea.MouseButtonLeft:
		return uv.MouseLeft
	case tea.MouseButtonMiddle:
		return uv.MouseMiddle
	case tea.MouseButtonRight:
		return uv.MouseRight
	case tea.MouseButtonWheelUp:
		return uv.MouseWheelUp
	case tea.MouseButtonWheelDown:
		return uv.MouseWheelDown
	case tea.MouseButtonWheelLeft:
		return uv.MouseWheelLeft
	case tea.MouseButtonWheelRight:
		return uv.MouseWheelRight
	}
	return uv.MouseNone
}

// forward sends a mouse event to the remote program running in leaf l.
func (m *model) forward(t *Tab, l *Node, msg tea.MouseMsg, btn uv.MouseButton) {
	p := l.Pane
	ox, oy := m.origin(t, l)
	w, h := p.size()
	ev := uv.Mouse{X: clamp(msg.X-ox, 0, w-1), Y: clamp(msg.Y-1-oy, 0, h-1), Button: btn}
	if msg.Alt {
		ev.Mod |= uv.ModAlt
	}
	if msg.Ctrl {
		ev.Mod |= uv.ModCtrl
	}
	em := p.emu()
	switch {
	case btn == uv.MouseWheelUp || btn == uv.MouseWheelDown || btn == uv.MouseWheelLeft || btn == uv.MouseWheelRight:
		em.SendMouse(uv.MouseWheelEvent(ev))
	case msg.Action == tea.MouseActionPress:
		em.SendMouse(uv.MouseClickEvent(ev))
	case msg.Action == tea.MouseActionRelease:
		em.SendMouse(uv.MouseReleaseEvent(ev))
	default:
		em.SendMouse(uv.MouseMotionEvent(ev))
	}
}

// debugMouse appends every mouse event to $SSHTUI_DEBUG_MOUSE (if set) to
// help diagnose terminals that report events differently.
func (m *model) debugMouse(msg tea.MouseMsg) {
	path := os.Getenv("SSHTUI_DEBUG_MOUSE")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	t := m.currentTab()
	div := "-"
	if t != nil && !t.Zoom {
		if d := dividerAt(t.Root, msg.X, msg.Y-1, 1); d != nil {
			div = "near-divider"
		}
	}
	fmt.Fprintf(f, "%s x=%d y=%d button=%v action=%v shift=%v drag=%v %s\n",
		time.Now().Format("15:04:05.000"), msg.X, msg.Y, msg.Button, msg.Action, msg.Shift, m.drag != nil, div)
}

func (m *model) onMouse(msg tea.MouseMsg) tea.Cmd {
	m.debugMouse(msg)
	t := m.currentTab()
	if m.mode != modeTerm || t == nil {
		return nil
	}
	if m.menu != nil {
		return m.mouseMenu(msg)
	}
	by := msg.Y - 1 // body starts below the tab bar

	if m.easy && msg.Y == m.h-1 {
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			return m.clickEasy(msg.X)
		}
		return nil
	}

	switch msg.Action {
	case tea.MouseActionRelease:
		switch {
		case m.moving != nil:
			mv := m.moving
			m.moving = nil
			if dst := m.leafAt(t, msg.X, by); dst != nil {
				m.swapPanes(t, mv.src, dst)
			}
		case m.drag != nil:
			m.drag = nil
			m.autosave()
		case m.fwd != nil:
			m.forward(t, m.fwd.node, msg, m.fwd.btn)
			m.fwd = nil
		case m.msel != nil:
			return m.finishSelection()
		}
		return nil

	case tea.MouseActionMotion:
		switch {
		case m.moving != nil:
			m.moving.dst = m.leafAt(t, msg.X, by)
			if m.moving.dst == m.moving.src {
				m.moving.dst = nil
			}
		case m.drag != nil: // some terminals report drags without the button
			m.dragDivider(msg, by)
		case m.fwd != nil:
			m.forward(t, m.fwd.node, msg, m.fwd.btn)
		case m.msel != nil:
			m.extendSelection(t, msg, by)
		case msg.Button == tea.MouseButtonNone:
			m.updateHover(msg.X, msg.Y)
			// Programs that asked for all motion (mode 1003) get it.
			if l := m.leafAt(t, msg.X, by); l != nil && l.Pane.State() == PaneConnected && l.Pane.mouseBits.Load()&16 != 0 {
				if _, oy := m.origin(t, l); by >= oy {
					m.forward(t, l, msg, uv.MouseNone)
				}
			}
		}
		return nil
	}

	m.drag, m.moving = nil, nil // a new press ends any stale drag (lost release)

	// Presses and wheel.
	if msg.Y == 0 { // tab bar
		switch msg.Button {
		case tea.MouseButtonLeft:
			m.clickTab(msg.X)
		case tea.MouseButtonWheelUp:
			m.exitCopy()
			m.switchTab(-1)
		case tea.MouseButtonWheelDown:
			m.exitCopy()
			m.switchTab(1)
		}
		return nil
	}
	if msg.Button == tea.MouseButtonLeft {
		if l, act := m.headerButtonAt(t, msg.X, by); l != nil {
			m.exitCopy()
			switch act {
			case "close":
				m.closeLeaf(m.active, l)
			case "move":
				t.Focus = l
				m.moving = &moveState{src: l}
			case "zoom":
				t.Focus = l
				t.Zoom = !t.Zoom
				m.autosave()
			}
			return nil
		}
	}
	if msg.Button == tea.MouseButtonLeft && !t.Zoom {
		d := dividerAt(t.Root, msg.X, by, 0)
		if d == nil {
			// Forgiving hit area (one cell around the divider), unless the
			// cell belongs to a remote app that uses the mouse.
			if l := m.leafAt(t, msg.X, by); l == nil || !(l.Pane.State() == PaneConnected && l.Pane.MouseReporting()) {
				d = dividerAt(t.Root, msg.X, by, 1)
			}
		}
		if d != nil {
			m.drag = &dragState{node: d}
			if d.Dir == DirV {
				if l := m.leafAt(t, msg.X, by); l != nil {
					t.Focus = l
				}
			}
			return nil
		}
	}
	l := m.leafAt(t, msg.X, by)
	if l == nil {
		return nil
	}
	p := l.Pane
	_, oy := m.origin(t, l)
	inContent := by >= oy
	remote := p.State() == PaneConnected && p.MouseReporting() && !msg.Shift && inContent

	if msg.Button != tea.MouseButtonWheelUp && msg.Button != tea.MouseButtonWheelDown {
		if t.Focus != l {
			m.exitCopy()
		}
		t.Focus = l
	}

	switch msg.Button {
	case tea.MouseButtonLeft:
		if remote {
			m.fwd = &fwdState{node: l, btn: uv.MouseLeft}
			m.forward(t, l, msg, uv.MouseLeft)
			return nil
		}
		if inContent {
			m.exitCopy()
			m.startSelection(t, l, msg)
		}
	case tea.MouseButtonRight:
		if remote {
			m.forward(t, l, msg, uv.MouseRight)
			return nil
		}
		ox, oy := m.origin(t, l)
		m.clickTok = ""
		if inContent {
			pos := p.PosAt(msg.X-ox, by-oy)
			if p.Sel != nil && p.Sel.contains(pos.Line, pos.Col) {
				m.clickTok = p.SelText(p.Sel)
			} else if h := p.hoverAt(pos); h != nil {
				m.clickTok = h.Name // also names with spaces
			} else {
				m.clickTok = p.tokenAt(pos)
			}
		}
		return m.openMenu(l, msg.X, msg.Y)
	case tea.MouseButtonMiddle:
		if remote {
			m.forward(t, l, msg, uv.MouseMiddle)
			return nil
		}
		return m.pasteText()
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		if remote {
			m.forward(t, l, msg, mapButton(msg.Button))
			return nil
		}
		t.Focus = l
		m.wheel(p, msg.Button == tea.MouseButtonWheelUp)
	}
	return nil
}

func (m *model) wheel(p *Pane, up bool) {
	if p.State() == PaneConnected && p.emu().IsAltScreen() {
		// Full-screen apps without mouse support: send arrows.
		code := uv.KeyDown
		if up {
			code = uv.KeyUp
		}
		for i := 0; i < wheelStep; i++ {
			p.emu().SendKey(uv.KeyPressEvent{Code: code})
		}
		return
	}
	if up {
		p.Scroll += wheelStep
	} else {
		p.Scroll -= wheelStep
	}
	p.Scroll = clamp(p.Scroll, 0, p.MaxScroll())
	p.dirty.Store(true)
	if m.copy != nil && m.copy.p == p {
		m.syncCopyCursorToView()
	}
}

// syncCopyCursorToView keeps the copy cursor inside the viewport after wheel.
func (m *model) syncCopyCursorToView() {
	c := m.copy
	sb, _, h := c.p.geom()
	top := sb - clamp(c.p.Scroll, 0, sb)
	c.cur.Line = clamp(c.cur.Line, top, top+h-1)
	m.syncCopy()
}

func (m *model) dragDivider(msg tea.MouseMsg, by int) {
	n := m.drag.node
	var r float64
	if n.Dir == DirH {
		r = float64(msg.X-n.Rect.X) / float64(maxInt(n.Rect.W-1, 1))
	} else {
		r = float64(by-n.Rect.Y) / float64(maxInt(n.Rect.H, 1))
	}
	n.Ratio = clampF(r, 0.1, 0.9)
}

// ---------------------------------------------------- text selection

func (m *model) startSelection(t *Tab, l *Node, msg tea.MouseMsg) {
	p := l.Pane
	ox, oy := m.origin(t, l)
	pos := p.PosAt(msg.X-ox, msg.Y-1-oy)

	now := time.Now()
	if now.Sub(m.lastClick) < 400*time.Millisecond && abs(msg.X-m.lastClickX) <= 1 && msg.Y == m.lastClickY {
		m.clicks++
	} else {
		m.clicks = 1
	}
	m.lastClick, m.lastClickX, m.lastClickY = now, msg.X, msg.Y

	m.msel = &mouseSel{node: l, anchor: pos, clicks: m.clicks}
	switch m.clicks {
	case 1:
		p.setSel(nil)
	case 2:
		// Double click on a folder of an ls: open it in the shell.
		if h := p.hoverAt(pos); h != nil && h.Dir && m.openDir(p, h.Name) {
			m.msel, m.clicks = nil, 0
			p.setSel(nil)
			return
		}
		p.setSel(p.wordSel(pos))
	default:
		p.setSel(p.lineSel(pos))
		m.clicks = 0
	}
}

func (m *model) extendSelection(t *Tab, msg tea.MouseMsg, by int) {
	ms := m.msel
	if ms.clicks > 1 {
		return
	}
	p := ms.node.Pane
	ox, oy := m.origin(t, ms.node)
	_, h := p.size()
	// Auto-scroll when dragging past the top or bottom edge.
	if by < oy {
		p.Scroll = clamp(p.Scroll+1, 0, p.MaxScroll())
	} else if by >= oy+h {
		p.Scroll = clamp(p.Scroll-1, 0, p.MaxScroll())
	}
	pos := p.PosAt(msg.X-ox, by-oy)
	if pos == ms.anchor {
		p.setSel(nil)
		return
	}
	a, b := ordered(ms.anchor, pos)
	p.setSel(&Sel{Has: true, Start: a, End: b})
}

// finishSelection copies the selection (copy on select).
func (m *model) finishSelection() tea.Cmd {
	ms := m.msel
	m.msel = nil
	p := ms.node.Pane
	if p.Sel == nil || !p.Sel.Has {
		return nil
	}
	return m.copyText(p.SelText(p.Sel))
}

func (m *model) clickTab(x int) {
	pos := 0
	for i, t := range m.tabs {
		w := lipgloss.Width(fmt.Sprintf(" %d:%s ", i+1, t.Name))
		if x >= pos && x < pos+w {
			m.exitCopy()
			m.active = i
			return
		}
		pos += w + 1
	}
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
