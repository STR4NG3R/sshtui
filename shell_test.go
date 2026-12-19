package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseCwdRaw(t *testing.T) {
	if got := parseCwd("file://mac/Users/vh/my dir"); got != "/Users/vh/my dir" {
		t.Errorf("raw path: %q", got)
	}
}

func TestTrackerSnippetFitsItsEcho(t *testing.T) {
	for _, tc := range []struct{ cx, w int }{{10, 60}, {0, 80}, {79, 80}, {3, 20}} {
		s := strings.TrimSuffix(trackerSnippet(tc.cx, tc.w), "\r")
		rows := (tc.cx+len(s)-1)/tc.w + 1
		if !strings.Contains(s, "\\033["+itoa(rows)+"A") {
			t.Errorf("cx=%d w=%d: snippet erases the wrong number of lines (want %d)", tc.cx, tc.w, rows)
		}
		if strings.ContainsAny(s, "\n\t") {
			t.Error("the snippet must be one line of printable text")
		}
	}
	for in, want := range map[string]string{
		"it's":       `it\'s`,
		"Old Photos": `Old\ Photos`,
		"$(id)`x`":   "\\$\\(id\\)\\`x\\`",
		"-rf":        "-rf",
		"":           "''",
		"año ñ":      `año\ ñ`,
		`a\b`:        `a\\b`,
	} {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %s, want %s", in, got, want)
		}
	}
	if shellSafe("a\nb") || shellSafe("a\x1b[2J") || shellSafe("\xff") || !shellSafe("año") {
		t.Error("shellSafe")
	}
}

// hoverPane connects to the test server with home as the shell folder and
// prints text as if it was the output of ls.
func hoverPane(t *testing.T, home, text string) (*Pane, int) {
	host, port := startTestServer(t)
	p := &Pane{HostID: "x"}
	p.Resize(70, 10)
	p.Connect(Host{Name: "t", Addr: host, Port: port, User: "u"}, "secret", func(any) {})
	waitFor(t, p, "READY")
	t.Cleanup(p.Destroy)
	p.setCwd(home)
	p.Print("\n" + text + "\nu@h:~$ ")
	waitFor(t, p, text)
	sb, _, h := p.geom()
	for y := 0; y < h; y++ {
		if strings.HasPrefix(p.SelText(&Sel{Has: true, Start: Pos{sb + y, 0}, End: Pos{sb + y, 0}, Line: true}), text[:4]) {
			return p, sb + y
		}
	}
	t.Fatal("line not found")
	return nil, 0
}

func waitHover(p *Pane, pos Pos) *hoverSpan {
	p.hoverAt(pos)
	for i := 0; i < 100; i++ {
		if h := p.hoverAt(pos); h != nil {
			return h
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}

func TestHoverNamesWithSpaces(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	_ = os.WriteFile(filepath.Join(home, "my notes.txt"), []byte("x"), 0o644)
	_ = os.Mkdir(filepath.Join(home, "Old Photos"), 0o755)
	_ = os.WriteFile(filepath.Join(home, "notes.txt"), []byte("y"), 0o644)
	//          0         1         2         3         4
	//          0123456789012345678901234567890123456789012345
	line := `'my notes.txt'  'Old Photos'  notes.txt`
	p, l := hoverPane(t, home, line)

	h := waitHover(p, Pos{l, 5})
	if h == nil || h.Name != "my notes.txt" || h.A != 1 || h.B != 12 {
		t.Fatalf("quoted name with a space: %+v", h)
	}
	if h := p.hoverAt(Pos{l, 21}); h == nil || h.Name != "Old Photos" || !h.Dir {
		t.Errorf("folder with a space: %+v", h)
	}
	if h := p.hoverAt(Pos{l, 33}); h == nil || h.Name != "notes.txt" || h.A != 30 {
		t.Errorf("a plain name must not match inside a longer one: %+v", h)
	}
}

func TestDoubleClickOpensFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	_ = os.Mkdir(filepath.Join(home, "Old Photos"), 0o755)
	p, l := hoverPane(t, home, `app.conf  'Old Photos'`)
	if waitHover(p, Pos{l, 13}) == nil {
		t.Fatal("no hover")
	}
	if !p.idlePrompt() {
		t.Fatal("the pane is at an empty prompt")
	}
	m := &model{}
	if !m.openDir(p, "Old Photos") {
		t.Fatal("openDir refused")
	}
	// the test shell has no pty: end the line with \n so it echoes it
	// ("read" without -r drops the backslash of "Old\ Photos")
	p.Write([]byte("\n"))
	waitFor(t, p, `cd -- Old Photos`)
	if m.openDir(p, "a\nb") {
		t.Error("control characters must be refused")
	}
}

func TestIdlePrompt(t *testing.T) {
	host, port := startTestServer(t)
	p := &Pane{HostID: "x"}
	p.Resize(40, 5)
	p.Connect(Host{Name: "t", Addr: host, Port: port, User: "u"}, "secret", func(any) {})
	waitFor(t, p, "READY")
	defer p.Destroy()
	for text, want := range map[string]bool{"\r\nvh@mac ~ % ": true, "\r\nu@h:~$ ": true, "\r\nu@h:~$ ls": false, "\r\nprogress 40%": false} {
		p.Print(text)
		if got := p.idlePrompt(); got != want {
			t.Errorf("idlePrompt after %q = %v, want %v", text, got, want)
		}
	}
}
