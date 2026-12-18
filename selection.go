package main

import (
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
)

// Pos is a position in the pane's history: Line counts from the oldest
// scrollback line, Col is the screen column.
type Pos struct{ Line, Col int }

func (a Pos) before(b Pos) bool {
	return a.Line < b.Line || (a.Line == b.Line && a.Col < b.Col)
}

// Sel is the highlighted selection and/or the copy-mode cursor of a pane.
type Sel struct {
	Has        bool
	Start, End Pos  // Start <= End
	Line       bool // whole lines
	Cursor     *Pos
}

func (s *Sel) contains(line, col int) bool {
	if s == nil || !s.Has || line < s.Start.Line || line > s.End.Line {
		return false
	}
	if s.Line {
		return true
	}
	if line == s.Start.Line && col < s.Start.Col {
		return false
	}
	if line == s.End.Line && col > s.End.Col {
		return false
	}
	return true
}

func ordered(a, b Pos) (Pos, Pos) {
	if b.before(a) {
		return b, a
	}
	return a, b
}

func (p *Pane) setSel(s *Sel) {
	p.Sel = s
	p.dirty.Store(true)
}

// geom returns scrollback length, width and height of the pane.
func (p *Pane) geom() (sb, w, h int) {
	em := p.emu()
	w, h = p.size()
	if !em.IsAltScreen() {
		sb = em.ScrollbackLen()
	}
	return
}

func (p *Pane) cellAbs(sb, abs, x int) *uv.Cell {
	if abs < sb {
		return p.emu().ScrollbackCellAt(x, abs)
	}
	return p.emu().CellAt(x, abs-sb)
}

func cellText(c *uv.Cell) string {
	if c == nil || c.Content == "" {
		return " "
	}
	return c.Content
}

// PosAt converts viewport coordinates (0-based, inside the pane) to a Pos.
func (p *Pane) PosAt(col, row int) Pos {
	sb, w, h := p.geom()
	row = clamp(row, 0, h-1)
	scroll := clamp(p.Scroll, 0, sb)
	return Pos{Line: sb - scroll + row, Col: clamp(col, 0, w-1)}
}

// SelText extracts the selected text (trailing blanks trimmed per line).
func (p *Pane) SelText(s *Sel) string {
	if s == nil || !s.Has {
		return ""
	}
	sb, w, h := p.geom()
	last := sb + h - 1
	var out []string
	for l := maxInt(s.Start.Line, 0); l <= minInt(s.End.Line, last); l++ {
		from, to := 0, w-1
		if !s.Line {
			if l == s.Start.Line {
				from = s.Start.Col
			}
			if l == s.End.Line {
				to = s.End.Col
			}
		}
		var b strings.Builder
		for x := from; x <= to && x < w; x++ {
			c := p.cellAbs(sb, l, x)
			b.WriteString(cellText(c))
			if c != nil && c.Width > 1 {
				x += c.Width - 1
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return strings.Join(out, "\n")
}

// ScreenSel selects everything currently visible.
func (p *Pane) ScreenSel() *Sel {
	sb, _, h := p.geom()
	top := sb - clamp(p.Scroll, 0, sb)
	return &Sel{Has: true, Start: Pos{top, 0}, End: Pos{top + h - 1, 0}, Line: true}
}

func charClass(s string) int {
	r := []rune(s)
	if len(r) == 0 || unicode.IsSpace(r[0]) {
		return 0
	}
	if unicode.IsLetter(r[0]) || unicode.IsDigit(r[0]) || r[0] == '_' {
		return 1
	}
	return 2
}

// wordSel selects the word (run of the same character class) under pos.
func (p *Pane) wordSel(pos Pos) *Sel {
	sb, w, _ := p.geom()
	cls := charClass(cellText(p.cellAbs(sb, pos.Line, pos.Col)))
	a, b := pos.Col, pos.Col
	for a > 0 && charClass(cellText(p.cellAbs(sb, pos.Line, a-1))) == cls {
		a--
	}
	for b < w-1 && charClass(cellText(p.cellAbs(sb, pos.Line, b+1))) == cls {
		b++
	}
	return &Sel{Has: true, Start: Pos{pos.Line, a}, End: Pos{pos.Line, b}}
}

func (p *Pane) lineSel(pos Pos) *Sel {
	return &Sel{Has: true, Start: Pos{pos.Line, 0}, End: Pos{pos.Line, 0}, Line: true}
}

// ------------------------------------------------------------ copy mode

type copyState struct {
	p      *Pane
	cur    Pos
	anchor *Pos
	line   bool
}

func (m *model) enterCopy() {
	p := m.focusedPane()
	if p == nil {
		return
	}
	sb, _, _ := p.geom()
	cp := p.emu().CursorPosition()
	p.Scroll = 0
	m.copy = &copyState{p: p, cur: Pos{sb + cp.Y, cp.X}}
	m.syncCopy()
}

func (m *model) exitCopy() {
	if m.copy == nil {
		return
	}
	p := m.copy.p
	p.setSel(nil)
	p.Scroll = 0
	m.copy = nil
}

// syncCopy refreshes the highlight and scrolls so the cursor stays visible.
func (m *model) syncCopy() {
	c := m.copy
	sb, w, h := c.p.geom()
	c.cur.Line = clamp(c.cur.Line, 0, sb+h-1)
	c.cur.Col = clamp(c.cur.Col, 0, w-1)
	top := sb - clamp(c.p.Scroll, 0, sb)
	switch {
	case c.cur.Line < top:
		c.p.Scroll = sb - c.cur.Line
	case c.cur.Line >= top+h:
		c.p.Scroll = sb - (c.cur.Line - h + 1)
	}
	c.p.Scroll = clamp(c.p.Scroll, 0, sb)
	cur := c.cur
	s := &Sel{Cursor: &cur}
	if c.anchor != nil {
		s.Has = true
		s.Start, s.End = ordered(*c.anchor, c.cur)
		s.Line = c.line
	}
	c.p.setSel(s)
}

func (c *copyState) charAt(pos Pos) string {
	sb, _, _ := c.p.geom()
	return cellText(c.p.cellAbs(sb, pos.Line, pos.Col))
}

func (c *copyState) next(pos Pos) (Pos, bool) {
	sb, w, h := c.p.geom()
	if pos.Col+1 < w {
		return Pos{pos.Line, pos.Col + 1}, true
	}
	if pos.Line+1 < sb+h {
		return Pos{pos.Line + 1, 0}, true
	}
	return pos, false
}

func (c *copyState) prev(pos Pos) (Pos, bool) {
	_, w, _ := c.p.geom()
	if pos.Col > 0 {
		return Pos{pos.Line, pos.Col - 1}, true
	}
	if pos.Line > 0 {
		return Pos{pos.Line - 1, w - 1}, true
	}
	return pos, false
}

func (c *copyState) wordForward() {
	pos := c.cur
	cls := charClass(c.charAt(pos))
	for cls != 0 {
		n, ok := c.next(pos)
		if !ok {
			c.cur = pos
			return
		}
		pos = n
		if charClass(c.charAt(pos)) != cls {
			break
		}
	}
	for charClass(c.charAt(pos)) == 0 {
		n, ok := c.next(pos)
		if !ok {
			break
		}
		pos = n
	}
	c.cur = pos
}

func (c *copyState) wordBackward() {
	pos := c.cur
	n, ok := c.prev(pos)
	if !ok {
		return
	}
	pos = n
	for charClass(c.charAt(pos)) == 0 {
		n, ok := c.prev(pos)
		if !ok {
			c.cur = pos
			return
		}
		pos = n
	}
	cls := charClass(c.charAt(pos))
	for {
		n, ok := c.prev(pos)
		if !ok || charClass(c.charAt(n)) != cls {
			break
		}
		pos = n
	}
	c.cur = pos
}

func (c *copyState) lineEnd() int {
	sb, w, _ := c.p.geom()
	for x := w - 1; x > 0; x-- {
		if charClass(cellText(c.p.cellAbs(sb, c.cur.Line, x))) != 0 {
			return x
		}
	}
	return 0
}

func (c *copyState) lineStart() int {
	sb, w, _ := c.p.geom()
	for x := 0; x < w; x++ {
		if charClass(cellText(c.p.cellAbs(sb, c.cur.Line, x))) != 0 {
			return x
		}
	}
	return 0
}

// keyCopy implements the vim-like copy mode.
func (m *model) keyCopy(msg tea.KeyMsg) tea.Cmd {
	c := m.copy
	sb, _, h := c.p.geom()
	total := sb + h
	switch msg.String() {
	case "esc", "q", "ctrl+c":
		m.exitCopy()
		return nil
	case "h", "left":
		c.cur.Col--
	case "l", "right":
		c.cur.Col++
	case "k", "up":
		c.cur.Line--
	case "j", "down":
		c.cur.Line++
	case "0", "home":
		c.cur.Col = 0
	case "^":
		c.cur.Col = c.lineStart()
	case "$", "end":
		c.cur.Col = c.lineEnd()
	case "w":
		c.wordForward()
	case "b":
		c.wordBackward()
	case "g":
		c.cur = Pos{0, 0}
	case "G":
		c.cur = Pos{total - 1, 0}
	case "ctrl+u":
		c.cur.Line -= h / 2
	case "ctrl+d":
		c.cur.Line += h / 2
	case "pgup", "ctrl+b":
		c.cur.Line -= h - 1
	case "pgdown", "ctrl+f":
		c.cur.Line += h - 1
	case "H":
		c.cur.Line = sb - clamp(c.p.Scroll, 0, sb)
	case "L":
		c.cur.Line = sb - clamp(c.p.Scroll, 0, sb) + h - 1
	case "v":
		if c.anchor != nil && !c.line {
			c.anchor = nil
		} else {
			a := c.cur
			if c.anchor != nil {
				a = *c.anchor
			}
			c.anchor, c.line = &a, false
		}
	case "V":
		if c.anchor != nil && c.line {
			c.anchor = nil
		} else {
			a := c.cur
			if c.anchor != nil {
				a = *c.anchor
			}
			c.anchor, c.line = &a, true
		}
	case "y", "enter":
		var s *Sel
		if c.anchor != nil {
			a, b := ordered(*c.anchor, c.cur)
			s = &Sel{Has: true, Start: a, End: b, Line: c.line}
		} else {
			s = c.p.lineSel(c.cur) // like vim's yy
		}
		text := c.p.SelText(s)
		m.exitCopy()
		return m.copyText(text)
	}
	m.syncCopy()
	return nil
}
