package main

import (
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
)

// Hover: when the mouse is over a name of a file or folder in the folder of the
// shell, it is underlined and the status bar says it can be copied. The
// folder listing is read once through SFTP and cached for a few seconds, so
// moving the mouse never waits for the network.

const (
	listingTTL = 5 * time.Second
	maxListing = 10000
	maxSpaced  = 500 // names with spaces are matched on every mouse move
)

var hoverStyle = uv.Style{Fg: copyCursorBg, Underline: uv.UnderlineSingle}

// hoverSpan is the underlined token: one line, columns A..B.
type hoverSpan struct {
	Line, A, B int
	Name       string
	Dir        bool
}

// dirListing caches the entries of one remote folder: name -> is a folder.
type dirListing struct {
	mu      sync.Mutex
	dir     string
	names   map[string]bool
	spaced  []string // names containing a space, matched against whole lines
	at      time.Time
	loading bool
}

type hoverRefreshMsg struct{}

// lookup returns (isDir, found, fresh). When the cache is stale or for
// another folder it starts a refresh in the background.
func (p *Pane) lookupName(name string) (isDir, found bool) {
	l := &p.listing
	l.mu.Lock()
	defer l.mu.Unlock()
	dir := p.knownDir()
	if dir == "" {
		return false, false
	}
	if (l.dir != dir || time.Since(l.at) > listingTTL) && !l.loading {
		l.loading = true
		go p.loadListing(dir)
	}
	if l.dir != dir {
		return false, false
	}
	isDir, found = l.names[name]
	return
}

// spacedNames returns the cached names with spaces (see lookupName).
func (p *Pane) spacedNames() []string {
	l := &p.listing
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dir != p.knownDir() {
		return nil
	}
	return l.spaced
}

// knownDir is the folder without asking the server (OSC 7 or prompt).
// A "~" prefix is kept: the listing goroutine resolves it.
func (p *Pane) knownDir() string {
	if d := p.Cwd(); d != "" {
		return d
	}
	return p.promptCwd()
}

func (p *Pane) loadListing(dir string) {
	names := map[string]bool{}
	var spaced []string
	c, err := p.sftpClient()
	if err == nil {
		real := dir
		if real == "~" || strings.HasPrefix(real, "~/") {
			if home, err := c.Getwd(); err == nil {
				real = home + strings.TrimPrefix(real, "~")
			}
		}
		if ents, err := c.ReadDir(real); err == nil {
			for i, e := range ents {
				if i >= maxListing {
					break
				}
				names[e.Name()] = e.IsDir()
				if strings.ContainsRune(e.Name(), ' ') && len(spaced) < maxSpaced {
					spaced = append(spaced, e.Name())
				}
			}
		}
	}
	l := &p.listing
	l.mu.Lock()
	l.dir, l.names, l.spaced, l.at, l.loading = dir, names, spaced, time.Now(), false
	l.mu.Unlock()
	send(hoverRefreshMsg{})
}

// hoverAt finds the name of a file or folder at pos, if any.
func (p *Pane) hoverAt(pos Pos) *hoverSpan {
	if p.State() != PaneConnected || p.emu().IsAltScreen() {
		return nil
	}
	a, b, tok := p.tokenRange(pos)
	if tok == "" {
		return nil
	}
	if s := p.spacedAt(pos); s != nil {
		return s
	}
	for _, c := range pathCandidates(tok) {
		if strings.Contains(c, "/") {
			continue
		}
		if isDir, ok := p.lookupName(c); ok {
			return &hoverSpan{Line: pos.Line, A: a, B: b, Name: c, Dir: isDir}
		}
	}
	return nil
}

// lineText returns the text of a history line and, for every byte, the
// screen column it is drawn in (wide characters take two columns).
func (p *Pane) lineText(line int) (string, []int) {
	sb, w, _ := p.geom()
	var b strings.Builder
	var cols []int
	for x := 0; x < w; x++ {
		c := p.cellAbs(sb, line, x)
		s := cellText(c)
		b.WriteString(s)
		for range len(s) {
			cols = append(cols, x)
		}
		if c != nil && c.Width > 1 {
			x += c.Width - 1
		}
	}
	return b.String(), cols
}

// spacedAt matches the cached names that contain spaces against the line,
// so "my file.txt" (or 'my file.txt' as GNU ls prints it) is one name.
// The longest name covering the column wins.
func (p *Pane) spacedAt(pos Pos) *hoverSpan {
	names := p.spacedNames()
	if len(names) == 0 {
		return nil
	}
	text, cols := p.lineText(pos.Line)
	var best *hoverSpan
	for _, n := range names {
		for off := 0; ; {
			i := strings.Index(text[off:], n)
			if i < 0 {
				break
			}
			i += off
			j := i + len(n)
			off = i + 1
			if !nameBoundary(text, i-1, true) || !nameBoundary(text, j, false) {
				continue
			}
			a, b := cols[i], cols[j-1]
			if pos.Col < a || pos.Col > b {
				continue
			}
			if best == nil || b-a > best.B-best.A {
				isDir, _ := p.lookupName(n)
				best = &hoverSpan{Line: pos.Line, A: a, B: b, Name: n, Dir: isDir}
			}
		}
	}
	return best
}

// nameBoundary tells whether byte i of s may end a match on that side:
// the start or end of the line, a blank, a quote, or an ls -F marker after.
func nameBoundary(s string, i int, before bool) bool {
	if i < 0 || i >= len(s) {
		return true
	}
	if before {
		return strings.IndexByte(" '\"", s[i]) >= 0
	}
	return strings.IndexByte(" '\"/*@|=>", s[i]) >= 0
}

func (p *Pane) setHover(h *hoverSpan) (changed bool) {
	old := p.hover.Load()
	if (old == nil) == (h == nil) && (old == nil || *old == *h) {
		return false
	}
	p.hover.Store(h)
	p.dirty.Store(true)
	return true
}

// updateHover recomputes the underline for the mouse at screen (x, y).
func (m *model) updateHover(x, y int) {
	m.hoverX, m.hoverY = x, y
	var target *Pane
	var span *hoverSpan
	if t := m.currentTab(); t != nil && m.mode == modeTerm && m.menu == nil && m.copy == nil {
		by := y - 1
		if l := m.leafAt(t, x, by); l != nil {
			p := l.Pane
			ox, oy := m.origin(t, l)
			if by >= oy && !p.MouseReporting() {
				m.autoTrack(p)
				target = p
				span = p.hoverAt(p.PosAt(x-ox, by-oy))
			}
		}
	}
	for _, t := range m.tabs {
		for _, l := range t.Root.Leaves() {
			if l.Pane != target {
				l.Pane.setHover(nil)
			}
		}
	}
	if target != nil && target.setHover(span) && span != nil {
		if span.Dir {
			m.setStatus(T("hover.dirdbl", span.Name))
		} else {
			m.setStatus(T("hover.file", span.Name))
		}
	}
}

func (m *model) onHoverRefresh() tea.Cmd {
	if m.hoverY > 0 {
		m.updateHover(m.hoverX, m.hoverY)
	}
	return nil
}
