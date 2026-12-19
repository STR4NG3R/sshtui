package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// fakeSudo puts a "sudo" first in PATH that checks the password (rootpw)
// read from stdin and runs the command after giving the user write access
// to the paths it names: a stand-in for root in tests.
func fakeSudo(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
[ "$1" = -S ] || exit 9; shift
[ "$1" = -p ] && shift 2
[ "$1" = -- ] && shift
IFS= read -r pw
if [ "$pw" != rootpw ]; then echo "Sorry, try again." >&2; echo "sudo: 1 incorrect password attempt" >&2; exit 1; fi
for a in "$@"; do
	case "$a" in /*) [ -e "$a" ] && chmod u+rw "$a"; d=$(dirname "$a"); [ -d "$d" ] && chmod u+rwx "$d";; esac
done
exec "$@"
`
	_ = os.WriteFile(filepath.Join(bin, "sudo"), []byte(script), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// protectedDir makes a folder the user cannot write (like /etc).
func protectedDir(t *testing.T, parent string) string {
	d := filepath.Join(parent, "etc")
	_ = os.Mkdir(d, 0o755)
	_ = os.WriteFile(filepath.Join(d, "hosts"), []byte("127.0.0.1 localhost\n"), 0o444)
	_ = os.WriteFile(filepath.Join(d, "shadow"), []byte("root:x\n"), 0o000)
	_ = os.Chmod(d, 0o555)
	t.Cleanup(func() {
		_ = filepath.Walk(parent, func(p string, _ os.FileInfo, _ error) error { _ = os.Chmod(p, 0o755); return nil })
	})
	return d
}

func sudoPane(t *testing.T, home string) *Pane {
	host, port := startTestServer(t)
	p := &Pane{HostID: "x", Title: "srv"}
	p.Resize(60, 10)
	p.Connect(Host{Name: "srv", Addr: host, Port: port, User: "u"}, "secret", func(any) {})
	waitFor(t, p, "READY")
	t.Cleanup(p.Destroy)
	return p
}

func TestSudoEditProtectedFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("EDITOR", "true")
	fakeSudo(t)
	etc := protectedDir(t, home)
	p := sudoPane(t, home)
	p.setCwd(etc)
	m := &model{}

	// readable but not writable: download works, upload asks for sudo
	r := m.editFileCmd(p, "hosts")().(editReadyMsg)
	if r.err != nil {
		t.Fatal(r.err)
	}
	_ = os.WriteFile(r.es.tmp, []byte("10.0.0.1 nas\n"), 0o600)
	ask, ok := m.uploadCmd(r.es)().(needSudoMsg)
	if !ok || ask.what != filepath.Join(etc, "hosts") {
		t.Fatalf("upload must ask for sudo: %#v", ask)
	}
	if _, bad := ask.retry("wrong").(sudoBadMsg); !bad {
		t.Error("a wrong password must be reported")
	}
	if s := ask.retry("rootpw").(statusMsg); s != statusMsg(T("edit.saved", "hosts")) {
		t.Fatalf("sudo upload: %q", s)
	}
	if b, _ := os.ReadFile(filepath.Join(etc, "hosts")); string(b) != "10.0.0.1 nas\n" {
		t.Errorf("content %q", b)
	}
	if m, _ := filepath.Glob(filepath.Join(home, ".sshtui-stage*")); len(m) != 0 {
		t.Errorf("staging left behind: %v", m)
	}

	// not readable: the download itself asks for sudo
	ask, ok = m.editFileCmd(p, "shadow")().(needSudoMsg)
	if !ok {
		t.Fatal("reading an unreadable file must ask for sudo")
	}
	r = ask.retry("rootpw").(editReadyMsg)
	if r.err != nil || !r.es.sudo {
		t.Fatalf("sudo download: %+v", r)
	}
	if b, _ := os.ReadFile(r.es.tmp); string(b) != "root:x\n" {
		t.Errorf("downloaded %q", b)
	}
	r.es.cleanup()

	// copy contents of an unreadable file (the fake sudo opened it up)
	_ = os.Chmod(filepath.Join(etc, "shadow"), 0o000)
	ask = m.copyContentCmd(p, "shadow")().(needSudoMsg)
	if c := ask.retry("rootpw").(clipTextMsg); c.text != "root:x\n" {
		t.Errorf("contents %+v", c)
	}
}

func TestSudoDeleteMovePaste(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	fakeSudo(t)
	etc := protectedDir(t, home)
	_ = os.WriteFile(filepath.Join(home, "new.conf"), []byte("x=1"), 0o644)
	p := sudoPane(t, home)
	m := &model{}

	// paste into a protected folder
	p.setCwd(home)
	ref := m.copyFileCmd(p, "new.conf")().(fileCopiedMsg).ref
	p.setCwd(etc)
	ask, ok := m.pasteFileCmd(ref, p)().(needSudoMsg)
	if !ok {
		t.Fatal("paste into a protected folder must ask for sudo")
	}
	if s := ask.retry("rootpw").(statusMsg); !strings.Contains(string(s), "new.conf") {
		t.Fatalf("sudo paste: %q", s)
	}
	if b, _ := os.ReadFile(filepath.Join(etc, "new.conf")); string(b) != "x=1" {
		t.Errorf("pasted %q", b)
	}

	// delete in a protected folder (after the normal warning)
	_ = os.Chmod(etc, 0o555)
	q := m.deleteFileCmd(p, "hosts")().(askMsg)
	ask, ok = q.onYes()().(needSudoMsg)
	if !ok {
		t.Fatal("delete in a protected folder must ask for sudo")
	}
	ask.retry("rootpw")
	if _, err := os.Lstat(filepath.Join(etc, "hosts")); err == nil {
		t.Error("not deleted")
	}

	// move out of a protected folder on the same server
	_ = os.Chmod(etc, 0o555)
	r := m.cutFileCmd(p, "new.conf")().(fileCopiedMsg)
	m.onFileCopied(r)
	p.setCwd(home)
	ask, ok = m.askMoveCmd(m.fileClip, p)().(askMsg).onYes()().(needSudoMsg)
	if !ok {
		t.Fatal("moving out of a protected folder must ask for sudo")
	}
	m.onMoved(ask.retry("rootpw").(movedMsg))
	if b, _ := os.ReadFile(filepath.Join(home, "new (1).conf")); string(b) != "x=1" {
		t.Errorf("moved %q", b)
	}
	if _, err := os.Lstat(filepath.Join(etc, "new.conf")); err == nil {
		t.Error("the original must be gone")
	}
}

func TestSudoPromptKeepsPassword(t *testing.T) {
	m, _, _ := testModel(t)
	p := m.focusedPane()
	got := ""
	msg := needSudoMsg{p: p, what: "/etc/x", retry: func(pw string) tea.Msg { got = pw; return statusMsg("ok") }}
	m.onNeedSudo(msg)
	if m.mode != modeInput {
		t.Fatal("must ask for the password")
	}
	m.input.ti.SetValue("pw1")
	cmd := m.keyInput(tea.KeyMsg{Type: tea.KeyEnter})
	cmd()
	if got != "pw1" {
		t.Fatalf("retry got %q", got)
	}
	// second time: no prompt
	m.onNeedSudo(msg)()
	if m.mode == modeInput {
		t.Error("the password must be remembered for the pane")
	}
	m.onSudoBad(sudoBadMsg{p})
	if _, ok := p.sudoPassword(); ok {
		t.Error("a wrong password must be forgotten")
	}
}

func TestProtectedPathResolvesLinks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	_ = os.Symlink("/", filepath.Join(home, "rootlink"))
	_ = os.MkdirAll(filepath.Join(home, "proj", "build"), 0o755)
	p := sudoPane(t, home)
	c, _ := p.sftpClient()
	for path, want := range map[string]bool{
		"/": true, "/etc": true, "//etc/": true, "/etc/ssh": true, "/home/other": true, "/usr/lib": true,
		filepath.Join(home, "rootlink", "etc"): true, // symlink to / in the parent
		home:                                   true,
		filepath.Join(home, ".."):              true, // parent of home
		filepath.Join(home, "proj", "build"):   false,
		"/etc/nginx/sites-enabled":             false,
	} {
		if got := protectedPath(c, path, true); got != want {
			t.Errorf("protectedPath(%q) = %v, want %v", path, got, want)
		}
	}
	if protectedPath(c, "/etc/hosts.bak", false) {
		t.Error("a file in /etc is not a system folder")
	}

	stage, err := stageDir(c)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(stage); fi.Mode().Perm() != 0o700 {
		t.Errorf("stage mode %v", fi.Mode().Perm())
	}
}

func TestTrackerKeepsStatusAndIsIdempotent(t *testing.T) {
	sh := `PROMPT_COMMAND='echo -n'; ` + strings.TrimSuffix(trackerSnippet(0, 4000), "\r") + "; " +
		strings.TrimSuffix(trackerSnippet(0, 4000), "\r") + "; " +
		`printf '%s\n' "$PROMPT_COMMAND"; false; _sshtui_osc7 >/dev/null; echo "status=$?"; cd /tmp; mkdir -p 'a%41'; cd 'a%41'; _sshtui_osc7`
	out, err := exec.Command("bash", "--norc", "--noprofile", "-c", sh).Output()
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "_sshtui_osc7;echo -n\n") || strings.Count(s, "_sshtui_osc7;") != 1 {
		t.Errorf("PROMPT_COMMAND not kept once: %q", s)
	}
	if !strings.Contains(s, "status=1") {
		t.Errorf("$? not kept: %q", s)
	}
	if !strings.Contains(s, "/tmp/a%2541\a") {
		t.Errorf("%% not encoded: %q", s)
	}
	_ = os.Remove("/tmp/a%41")
	if parseCwd("file://h/tmp/a%2541") != "/tmp/a%41" {
		t.Error("parseCwd must decode %25")
	}
	if parseCwd("file://h/tmp/%1b[2J") != "" {
		t.Error("control characters in OSC 7 must be refused")
	}
}
