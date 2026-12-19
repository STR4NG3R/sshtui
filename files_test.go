package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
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
	if r := m.copyFileCmd(p, "sub")().(fileCopiedMsg); r.err == nil {
		t.Error("a folder must not be copied")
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
