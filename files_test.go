package main

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestParseCwd(t *testing.T) {
	cases := map[string]string{
		"file://host/home/u/my%20dir": "/home/u/my dir",
		"file:///tmp/":                "/tmp",
		"http://host/x":               "",
		"file://host/../etc":          "/etc",
		"garbage":                     "",
	}
	for in, want := range cases {
		if got := parseCwd(in); got != want {
			t.Errorf("parseCwd(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPathCandidates(t *testing.T) {
	got := pathCandidates("'a b.txt'*")
	want := []string{"'a b.txt'*", "'a b.txt'", "a b.txt", "a b.txt'*"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
	if pathCandidates("a\x1bb") != nil || pathCandidates("  ") != nil {
		t.Error("control characters and blanks must be rejected")
	}
}

func TestCopyAndPasteFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "work")
	_ = os.Mkdir(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "app.conf"), []byte("hello"), 0o644)
	_ = os.Mkdir(filepath.Join(dir, "sub"), 0o755)

	host, port := startTestServer(t)
	p := &Pane{HostID: "x"}
	p.Resize(60, 10)
	p.Connect(Host{Name: "t", Addr: host, Port: port, User: "u"}, "secret", func(any) {})
	waitFor(t, p, "READY")
	p.setCwd(dir)
	m := &model{}

	msg := m.copyFileCmd(p, "'app.conf'*")().(fileCopiedMsg)
	if msg.err != nil || msg.ref.path != filepath.Join(dir, "app.conf") || msg.ref.size != 5 {
		t.Fatalf("copy: %+v", msg)
	}
	if r := m.copyFileCmd(p, "sub")().(fileCopiedMsg); r.err != nil || !r.ref.isDir {
		t.Errorf("a folder must be copyable: %+v", r)
	}
	if r := m.copyFileCmd(p, "nope")().(fileCopiedMsg); r.err == nil {
		t.Error("a missing file must fail")
	}

	for _, want := range []string{"app.conf", "app (1).conf"} {
		if s := m.pasteFileCmd(msg.ref, p)().(statusMsg); s == "" {
			t.Fatal("empty status")
		}
		if b, err := os.ReadFile(filepath.Join(dir, want)); err != nil || string(b) != "hello" {
			t.Errorf("%s: %q %v", want, b, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "app.conf")); string(b) != "hello" {
		t.Error("the original must stay untouched")
	}
	p.Destroy()
}

func TestEditUploadKeepsModeAndDetectsChanges(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("EDITOR", "true")
	target := filepath.Join(home, "app.conf")
	_ = os.WriteFile(target, []byte("old"), 0o640)
	_ = os.Chmod(target, 0o640)

	host, port := startTestServer(t)
	p := &Pane{HostID: "x"}
	p.Resize(60, 10)
	p.Connect(Host{Name: "t", Addr: host, Port: port, User: "u"}, "secret", func(any) {})
	waitFor(t, p, "READY")
	p.setCwd(home)
	m := &model{}

	r := m.editFileCmd(p, "app.conf")().(editReadyMsg)
	if r.err != nil {
		t.Fatal(r.err)
	}
	es := r.es
	defer es.cleanup()
	if fi, _ := os.Stat(es.tmp); fi.Mode().Perm() != 0o600 {
		t.Errorf("temp file mode %v", fi.Mode().Perm())
	}
	_ = os.WriteFile(es.tmp, []byte("new"), 0o600)

	// unchanged on the server: upload is accepted, mode is kept
	if s := m.uploadCmd(es)().(statusMsg); s != statusMsg(T("edit.saved", "app.conf")) {
		t.Fatalf("status %q", s)
	}
	b, _ := os.ReadFile(target)
	fi, _ := os.Stat(target)
	if string(b) != "new" || fi.Mode().Perm() != 0o640 {
		t.Errorf("content %q mode %v", b, fi.Mode().Perm())
	}
	if m, _ := filepath.Glob(filepath.Join(home, editTempName+"*")); len(m) != 0 {
		t.Errorf("leftover temp files: %v", m)
	}

	// the server copy changes after the download: onEditDone asks first
	es2 := *es
	es2.dir = t.TempDir()
	es2.tmp = filepath.Join(es2.dir, "app.conf")
	_ = os.WriteFile(es2.tmp, []byte("mine"), 0o600)
	es2.hash = [32]byte{1}
	_ = os.WriteFile(target, []byte("theirs!"), 0o640)
	m.onEditDone(editDoneMsg{es: &es2})
	if m.mode != modeConfirm {
		t.Fatal("a conflict must ask for confirmation")
	}
	if b, _ := os.ReadFile(target); string(b) != "theirs!" {
		t.Error("the server file must not change before confirming")
	}
	p.Destroy()
}

func TestPromptCwd(t *testing.T) {
	cases := map[string]string{
		"ubuntu@ubuntu:~/thuanr$ ":       "~/thuanr",
		"root@nas:/etc/nginx# ":          "/etc/nginx",
		"[pi@host ~/a/b]$ ":              "~/a/b",
		"vh@mac ~ % ":                    "",
		"total 8":                        "",
		"ubuntu@ubuntu:~$ ":              "~",
		"ubuntu@ubuntu:~/thuanr$ ls -la": "~/thuanr",
	}
	for in, want := range cases {
		p := &Pane{}
		p.Resize(60, 5)
		p.Print(in)
		if got := p.promptCwd(); got != want {
			t.Errorf("promptCwd(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEditDoneReenablesMouse(t *testing.T) {
	m := &model{}
	dir := t.TempDir()
	tmp := filepath.Join(dir, "f")
	_ = os.WriteFile(tmp, []byte("x"), 0o600)
	h, _ := hashFile(tmp)
	cmd := m.onEditDone(editDoneMsg{es: &editSession{dir: dir, tmp: tmp, hash: h}})
	if cmd == nil {
		t.Fatal("no command")
	}
	found := false
	var walk func(msg tea.Msg)
	walk = func(msg tea.Msg) {
		switch v := msg.(type) {
		case tea.BatchMsg:
			for _, c := range v {
				if c != nil {
					walk(c())
				}
			}
		default:
			if fmt.Sprintf("%T", v) == fmt.Sprintf("%T", tea.EnableMouseAllMotion()) {
				found = true
			}
		}
	}
	walk(cmd())
	if !found {
		t.Error("mouse reporting must be re-enabled after the editor")
	}
}

func TestParseURIList(t *testing.T) {
	got := parseURIList("copy\nfile:///home/u/a%20b.txt\r\nfile://otherhost/x\nhttp://x/y\n# c\nfile:///tmp/z\n")
	want := []string{"/home/u/a b.txt", "/tmp/z"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
	if localName("../a\x1b:b") != ".._a__b" || localName("..") != "file" {
		t.Errorf("localName: %q", localName("../a\x1b:b"))
	}
}

// fakeClipboard installs wl-copy / wl-paste stand-ins that keep the
// clipboard in a file, so the test never touches the real clipboard.
func fakeClipboard(t *testing.T) (store string) {
	bin := t.TempDir()
	store = filepath.Join(bin, "clip")
	write := func(name, body string) {
		_ = os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755)
	}
	write("wl-copy", `printf '%s\n' "$2" > "`+store+`.type"; cat > "`+store+`"`+"\n")
	write("wl-paste", `if [ "$1" = --list-types ]; then cat "`+store+`.type"; else cat "`+store+`"; fi`+"\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("WAYLAND_DISPLAY", "fake")
	t.Setenv("XDG_CURRENT_DESKTOP", "Hyprland")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("SSHTUI_NOCLIP", "")
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	return store
}

func TestLocalClipboardBothWays(t *testing.T) {
	if isWindows() || runtime.GOOS == "darwin" {
		t.Skip("uses the Linux clipboard tools")
	}
	store := fakeClipboard(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	_ = os.WriteFile(filepath.Join(home, "remote.conf"), []byte("from server"), 0o644)

	host, port := startTestServer(t)
	p := &Pane{HostID: "x"}
	p.Resize(60, 10)
	p.Connect(Host{Name: "t", Addr: host, Port: port, User: "u"}, "secret", func(any) {})
	waitFor(t, p, "READY")
	p.setCwd(home)
	m := &model{}

	// remote -> local clipboard as a file (what Thunar reads)
	ref := m.copyFileCmd(p, "remote.conf")().(fileCopiedMsg).ref
	if s := m.exportCmd(ref)().(statusMsg); s != statusMsg(T("clip.exported", "remote.conf (11 B)")) {
		t.Fatalf("export: %q", s)
	}
	typ, _ := os.ReadFile(store + ".type")
	data, _ := os.ReadFile(store)
	if strings.TrimSpace(string(typ)) != "x-special/gnome-copied-files" || !strings.HasPrefix(string(data), "copy\nfile://") {
		t.Fatalf("clipboard %q %q", typ, data)
	}
	files := parseURIList(string(data))
	if b, _ := os.ReadFile(files[0]); len(files) != 1 || string(b) != "from server" || !inClipCache(files[0]) {
		t.Fatalf("exported file %v %q", files, b)
	}

	// local clipboard (a file copied in a file manager) -> remote folder
	local := filepath.Join(t.TempDir(), "notes.txt")
	_ = os.WriteFile(local, []byte("from laptop"), 0o640)
	_ = os.WriteFile(store+".type", []byte("text/uri-list\nx-special/gnome-copied-files\n"), 0o644)
	_ = os.WriteFile(store, []byte(fileURI(local)+"\r\n"), 0o644)
	got := clipboardFiles()
	if !reflect.DeepEqual(got, []string{local}) {
		t.Fatalf("clipboardFiles = %q", got)
	}
	dest := filepath.Join(home, "dest")
	_ = os.Mkdir(dest, 0o755)
	p.setCwd(dest)
	m.uploadLocalCmd(got, p)()
	if b, err := os.ReadFile(filepath.Join(dest, "notes.txt")); err != nil || string(b) != "from laptop" {
		t.Fatalf("uploaded %q %v", b, err)
	}
	p.Destroy()
}

func TestHoverUnderlinesFilesAndFolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	_ = os.WriteFile(filepath.Join(home, "app.conf"), []byte("x"), 0o644)
	_ = os.Mkdir(filepath.Join(home, "logs"), 0o755)

	host, port := startTestServer(t)
	p := &Pane{HostID: "x"}
	p.Resize(60, 10)
	p.Connect(Host{Name: "t", Addr: host, Port: port, User: "u"}, "secret", func(any) {})
	waitFor(t, p, "READY")
	p.setCwd(home)
	p.Print("\napp.conf  logs/  other")
	waitFor(t, p, "app.conf  logs/")
	sb, _, h0 := p.geom()
	line := -1
	for y := 0; y < h0; y++ {
		if strings.HasPrefix(p.SelText(&Sel{Has: true, Start: Pos{sb + y, 0}, End: Pos{sb + y, 0}, Line: true}), "app.conf") {
			line = sb + y
		}
	}

	p.hoverAt(Pos{line, 2}) // first call starts loading the listing
	deadline := time.Now().Add(3 * time.Second)
	var h *hoverSpan
	for h == nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		h = p.hoverAt(Pos{line, 2})
	}
	if h == nil || h.Name != "app.conf" || h.A != 0 || h.B != 7 {
		t.Fatalf("hover on file: %+v", h)
	}
	if d := p.hoverAt(Pos{line, 11}); d == nil || !d.Dir || d.Name != "logs" {
		t.Errorf("folders must be underlined: %+v", d)
	}
	if p.hoverAt(Pos{line, 19}) != nil {
		t.Error("unknown names must not be underlined")
	}
	p.setHover(h)
	if !strings.Contains(strings.Join(p.RenderLines(false), "\n"), "\x1b[4;") {
		t.Error("the hovered name must be rendered underlined")
	}
	p.Destroy()
}

func TestCopyFolderTree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	src := filepath.Join(home, "site")
	_ = os.MkdirAll(filepath.Join(src, "css", "deep"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "index.html"), []byte("<h1>"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "css", "a.css"), []byte("body{}"), 0o600)
	_ = os.WriteFile(filepath.Join(src, "css", "deep", "b.css"), []byte("p{}"), 0o644)
	_ = os.Symlink("/etc/passwd", filepath.Join(src, "link"))
	dest := filepath.Join(home, "dest")
	_ = os.Mkdir(dest, 0o755)

	host, port := startTestServer(t)
	p := &Pane{HostID: "x"}
	p.Resize(60, 10)
	p.Connect(Host{Name: "t", Addr: host, Port: port, User: "u"}, "secret", func(any) {})
	waitFor(t, p, "READY")
	p.setCwd(home)
	m := &model{}

	r := m.copyFileCmd(p, "site/")().(fileCopiedMsg)
	if r.err != nil || !r.ref.isDir || r.ref.files != 3 || r.ref.size != 13 {
		t.Fatalf("copy folder: %+v %v", r.ref, r.err)
	}
	if d := r.ref.describe(); d != "site (3 files, 13 B)" {
		t.Errorf("describe = %q", d)
	}
	p.setCwd(dest)
	for _, want := range []string{"site", "site (1)"} {
		m.pasteFileCmd(r.ref, p)()
		b, err := os.ReadFile(filepath.Join(dest, want, "css", "deep", "b.css"))
		if err != nil || string(b) != "p{}" {
			t.Fatalf("%s: %q %v", want, b, err)
		}
		if fi, _ := os.Stat(filepath.Join(dest, want, "css", "a.css")); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode not kept: %v", fi.Mode())
		}
		if _, err := os.Lstat(filepath.Join(dest, want, "link")); err == nil {
			t.Error("symlinks must be skipped")
		}
	}

	// a local folder from the file manager goes up the same way
	local := filepath.Join(t.TempDir(), "photos")
	_ = os.MkdirAll(filepath.Join(local, "2026"), 0o755)
	_ = os.WriteFile(filepath.Join(local, "2026", "x.jpg"), []byte("jpg"), 0o644)
	m.uploadLocalCmd([]string{local}, p)()
	if b, _ := os.ReadFile(filepath.Join(dest, "photos", "2026", "x.jpg")); string(b) != "jpg" {
		t.Errorf("local folder upload: %q", b)
	}
	p.Destroy()
}

func TestExportFolderToClipboard(t *testing.T) {
	if isWindows() || runtime.GOOS == "darwin" {
		t.Skip("uses the Linux clipboard tools")
	}
	store := fakeClipboard(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	_ = os.MkdirAll(filepath.Join(home, "conf", "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(home, "conf", "sub", "a"), []byte("aa"), 0o644)

	host, port := startTestServer(t)
	p := &Pane{HostID: "x"}
	p.Resize(60, 10)
	p.Connect(Host{Name: "t", Addr: host, Port: port, User: "u"}, "secret", func(any) {})
	waitFor(t, p, "READY")
	p.setCwd(home)
	m := &model{}
	ref := m.copyFileCmd(p, "conf")().(fileCopiedMsg).ref
	if s := m.exportCmd(ref)().(statusMsg); s != statusMsg(T("clip.exported", "conf (1 file, 2 B)")) {
		t.Fatalf("export: %q", s)
	}
	data, _ := os.ReadFile(store)
	files := parseURIList(string(data))
	if len(files) != 1 || filepath.Base(files[0]) != "conf" {
		t.Fatalf("clipboard %q", data)
	}
	if b, _ := os.ReadFile(filepath.Join(files[0], "sub", "a")); string(b) != "aa" {
		t.Errorf("exported content %q", b)
	}
	p.Destroy()
}

func TestCutMoveAndDelete(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	src := filepath.Join(home, "proj")
	_ = os.MkdirAll(filepath.Join(src, "dir", "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "dir", "sub", "f"), []byte("ff"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("aa"), 0o644)
	_ = os.Symlink(home, filepath.Join(src, "dir", "homelink"))
	dest := filepath.Join(home, "dest")
	_ = os.Mkdir(dest, 0o755)
	_ = os.WriteFile(filepath.Join(dest, "a.txt"), []byte("existing"), 0o644)

	host, port := startTestServer(t)
	connect := func(id string) *Pane {
		p := &Pane{HostID: id, Title: id}
		p.Resize(60, 10)
		p.Connect(Host{Name: id, Addr: host, Port: port, User: "u"}, "secret", func(any) {})
		waitFor(t, p, "READY")
		return p
	}
	p := connect("h1")
	other := connect("h2") // another "server": move = copy + delete
	m := &model{}

	// cut is not exported to the local clipboard and asks before moving
	p.setCwd(src)
	r := m.cutFileCmd(p, "a.txt")().(fileCopiedMsg)
	if r.err != nil || !r.ref.cut || m.onFileCopied(r) != nil {
		t.Fatalf("cut: %+v", r)
	}
	other.setCwd(dest)
	ask, ok := m.askMoveCmd(m.fileClip, other)().(askMsg)
	if !ok {
		t.Fatal("moving must ask first")
	}
	if _, err := os.Stat(filepath.Join(src, "a.txt")); err != nil {
		t.Fatal("nothing may change before confirming")
	}
	m.onMoved(ask.onYes()().(movedMsg))
	if b, _ := os.ReadFile(filepath.Join(dest, "a (1).txt")); string(b) != "aa" {
		t.Errorf("moved content %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "a.txt")); string(b) != "existing" {
		t.Error("an existing file must not be replaced")
	}
	if _, err := os.Stat(filepath.Join(src, "a.txt")); err == nil {
		t.Error("the original must be removed after the move")
	}
	if m.fileClip != nil {
		t.Error("a moved file cannot be pasted again")
	}

	// same server: rename; moving a folder into itself is refused
	r = m.cutFileCmd(p, "dir")().(fileCopiedMsg)
	m.onFileCopied(r)
	p.setCwd(filepath.Join(src, "dir", "sub"))
	if s, ok := m.askMoveCmd(m.fileClip, p)().(statusMsg); !ok || s != statusMsg(T("move.intoself")) {
		t.Errorf("into itself: %v", s)
	}
	p.setCwd(dest)
	m.askMoveCmd(m.fileClip, p)().(askMsg).onYes()()
	if b, _ := os.ReadFile(filepath.Join(dest, "dir", "sub", "f")); string(b) != "ff" {
		t.Errorf("renamed folder content %q", b)
	}

	// delete asks, says the size, removes links but never their targets
	q, ok := m.deleteFileCmd(p, "dir")().(askMsg)
	if !ok || !strings.Contains(q.text, "1 file, 2 B") {
		t.Fatalf("delete must ask with the size: %+v", q)
	}
	if _, err := os.Stat(filepath.Join(dest, "dir")); err != nil {
		t.Fatal("nothing may be deleted before confirming")
	}
	q.onYes()()
	if _, err := os.Lstat(filepath.Join(dest, "dir")); err == nil {
		t.Error("folder not deleted")
	}
	if _, err := os.Stat(filepath.Join(dest, "a.txt")); err != nil {
		t.Error("the symlink target must survive")
	}

	// system and home folders are refused
	p.setCwd("/")
	if _, ok := m.deleteFileCmd(p, "etc")().(statusMsg); !ok {
		t.Error("/etc must be refused")
	}
	p.Destroy()
	other.Destroy()
}
