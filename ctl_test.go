//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestParseCtlKey(t *testing.T) {
	cases := map[string]uv.KeyPressEvent{
		"Enter":  {Code: uv.KeyEnter},
		"C-c":    {Code: 'c', Mod: uv.ModCtrl},
		"C-M-x":  {Code: 'x', Mod: uv.ModCtrl | uv.ModAlt},
		"M-x":    {Code: 'x', Mod: uv.ModAlt, Text: "x"},
		"S-Left": {Code: uv.KeyLeft, Mod: uv.ModShift},
		"BTab":   {Code: uv.KeyTab, Mod: uv.ModShift},
		"pgup":   {Code: uv.KeyPgUp},
		"F5":     {Code: uv.KeyF5},
	}
	for in, want := range cases {
		got, ok := parseCtlKey(in)
		if !ok || got != want {
			t.Errorf("parseCtlKey(%q) = %+v %v, want %+v", in, got, ok, want)
		}
	}
	for _, s := range []string{"ls", "hello world", "C-", "X-c", "-la", "Enterprise"} {
		if _, ok := parseCtlKey(s); ok {
			t.Errorf("%q must be text", s)
		}
	}
}

func TestParseCtlFlags(t *testing.T) {
	f, err := parseCtlFlags([]string{"-t", "%3", "-lS-100", "ls", "-la"}, "tS")
	if err != nil || f.vals["t"] != "%3" || !f.bools['l'] || f.vals["S"] != "-100" || strings.Join(f.args, " ") != "ls -la" {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := parseCtlFlags([]string{"-t"}, "t"); err == nil {
		t.Error("missing value must fail")
	}
}

func TestOutputBetween(t *testing.T) {
	if got := outputBetween([]string{"u@h:~$ echo a; echo b", "a", "b", "u@h:~$", ""}, "echo a; echo b"); got != "a\nb\n" {
		t.Errorf("got %q", got)
	}
	if got := outputBetween([]string{"u@h:~$ true", "u@h:~$"}, "true"); got != "" {
		t.Errorf("no output: %q", got)
	}
	// echo split over two lines (bash 3.2 on macOS, or a wrapped command)
	if got := outputBetween([]string{"u@h:~$ echo hel", "lo; echo world", "hello", "world", "u@h:~$"}, "echo hello; echo world"); got != "hello\nworld\n" {
		t.Errorf("split echo: %q", got)
	}
}

func TestCtlTargets(t *testing.T) {
	m, p, _ := testModel(t)
	p.ID = 7
	m.tabs[0].Name = "prod"
	for _, s := range []string{"", "%7", "1", "1.1", "prod", "prod.1"} {
		if _, _, l, err := m.ctlTarget(s); err != nil || l.Pane != p {
			t.Errorf("target %q: %v", s, err)
		}
	}
	for _, s := range []string{"%8", "2", "1.2", "nope", "1.x"} {
		if _, _, _, err := m.ctlTarget(s); err == nil {
			t.Errorf("target %q must fail", s)
		}
	}
	r, _ := m.ctl(ctlReq{Cmd: "send-keys", Target: "%7", Args: []string{"x"}})
	if !r.OK {
		t.Error(r.Error)
	}
	if r, _ := m.ctl(ctlReq{Cmd: "bogus"}); r.OK {
		t.Error("unknown command must fail")
	}
}

// TestControlEndToEnd drives a headless sshtui with the client commands,
// against the demo server (a real bash with a pty).
func TestControlEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds binaries")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "sshtui")
	srv := filepath.Join(dir, "demoserver")
	for _, b := range [][]string{{bin, "."}, {srv, "./cmd/demoserver"}} {
		if out, err := exec.Command("go", "build", "-o", b[0], b[1]).CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, out)
		}
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	sandbox := filepath.Join(dir, "sandbox")
	_ = os.MkdirAll(filepath.Join(sandbox, "projects"), 0o755)
	_ = os.WriteFile(filepath.Join(sandbox, "notes.txt"), []byte("hi"), 0o644)
	ds := exec.Command(srv, "-addr", fmt.Sprintf("127.0.0.1:%d", port), "-dir", sandbox)
	if err := ds.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ds.Process.Kill(); _ = ds.Wait() }()

	home := filepath.Join(dir, "home")
	cfg := filepath.Join(dir, "cfg")
	_ = os.MkdirAll(home, 0o700)
	_ = os.MkdirAll(cfg, 0o700)
	hosts := fmt.Sprintf(`[{"id":"w1","name":"web","addr":"127.0.0.1","port":%d,"user":"deploy"}]`, port)
	_ = os.WriteFile(filepath.Join(cfg, "hosts.json"), []byte(hosts), 0o600)
	env := append(os.Environ(), "HOME="+home, "SSHTUI_HOME="+cfg, "SSHTUI_NOCLIP=1",
		"SSHTUI_CONTROL_DIR="+filepath.Join(dir, "run"), "SSHTUI_SOCKET=")
	run := func(args ...string) (string, error) {
		c := exec.Command(bin, args...)
		c.Env = env
		var out, errb bytes.Buffer
		c.Stdout, c.Stderr = &out, &errb
		err := c.Run()
		if err != nil {
			return out.String(), fmt.Errorf("%v: %s", err, errb.String())
		}
		return out.String(), nil
	}
	must := func(args ...string) string {
		t.Helper()
		out, err := run(args...)
		if err != nil {
			t.Fatalf("sshtui %s: %v", strings.Join(args, " "), err)
		}
		return out
	}
	time.Sleep(300 * time.Millisecond) // demo server listening

	sock := strings.TrimSpace(must("start-server", "--size", "120x30"))
	defer run("kill-server") //nolint:errcheck // if the test failed early
	if fi, err := os.Stat(sock); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket %s: %v %v", sock, fi, err)
	}
	if fi, _ := os.Stat(filepath.Dir(sock)); fi.Mode().Perm() != 0o700 {
		t.Errorf("socket folder mode %v", fi.Mode().Perm())
	}
	if out := must("list-instances"); strings.TrimSpace(out) != sock {
		t.Errorf("list-instances: %q", out)
	}
	if out := must("list-hosts"); !strings.HasPrefix(out, "web\tdeploy@127.0.0.1") {
		t.Errorf("list-hosts: %q", out)
	}

	if out := must("new-tab", "-n", "prod", "web"); !strings.HasPrefix(out, "%1\t1.1") {
		t.Fatalf("new-tab: %q", out)
	}
	must("wait", "-p", "-T", "10")

	if out := must("run", "echo hello; echo world"); out != "hello\nworld\n" {
		t.Errorf("run: %q", out)
	}
	if out := must("run", "ls"); !strings.Contains(out, "notes.txt") || !strings.Contains(out, "projects") {
		t.Errorf("run ls: %q", out)
	}
	// output that ends like the command, and a command named like a key
	if out := must("run", "printf 'tools\\nls\\nend\\n'"); out != "tools\nls\nend\n" {
		t.Errorf("run printf: %q", out)
	}
	must("run", "end() { echo ended; }")
	if out := must("run", "end"); out != "ended\n" {
		t.Errorf("run end: %q", out)
	}
	if _, err := run("send-keys", "-l", "-rf"); err == nil {
		t.Error("an unknown flag must be refused")
	}

	// keys: a long command, then Ctrl+C brings the prompt back
	must("send-keys", "sleep 30", "Enter")
	time.Sleep(300 * time.Millisecond)
	var panes []ctlPane
	out := must("--json", "list-panes")
	var r ctlResp
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	panes = r.Panes
	if len(panes) != 1 || panes[0].Idle || panes[0].State != "connected" || panes[0].Width != 120 {
		t.Errorf("while sleeping: %+v", panes)
	}
	must("send-keys", "C-c")
	must("wait", "-p", "-T", "5")

	// split, address panes by id and by tab.pane
	if out := must("split-window", "-h"); !strings.HasPrefix(out, "%2\t1.2") {
		t.Fatalf("split: %q", out)
	}
	must("wait", "-t", "%2", "-p", "-T", "10")
	must("send-keys", "-t", "1.2", "-l", "echo from-two")
	must("send-keys", "-t", "%2", "Enter")
	must("wait", "-t", "%2", "-r", `(?m)^from-two$`, "-T", "5")
	if out := must("capture-pane", "-t", "prod.1"); strings.Contains(out, "from-two") {
		t.Error("pane 1 must not show what was typed in pane 2")
	}
	if out := must("list-panes"); strings.Count(out, "\n") != 2 || !strings.Contains(out, "%2\t1.2\tweb\tconnected") {
		t.Errorf("list-panes: %q", out)
	}
	if _, err := run("send-keys", "-t", "%9", "x"); err == nil || !strings.Contains(err.Error(), "no pane %9") {
		t.Errorf("bad target: %v", err)
	}
	if _, err := run("wait", "-T", "0.5", "nothing-like-this"); err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Errorf("wait timeout: %v", err)
	}

	must("kill-pane", "-t", "%2")
	if out := must("list-tabs"); out != "1: prod, 1 panes (active)\n" {
		t.Errorf("list-tabs: %q", out)
	}
	must("kill-server")
	for i := 0; i < 50; i++ {
		if _, err := os.Stat(sock); err != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("the socket must be removed when the server quits")
}

func TestCtlBusyAndExpired(t *testing.T) {
	m, p, buf := testModel(t)
	p.ID = 1
	// an expired request is dropped, never run
	ex := &atomic.Bool{}
	ex.Store(true)
	reply := make(chan ctlResp, 1)
	m.onCtl(ctlMsg{req: ctlReq{Cmd: "send-keys", Args: []string{"rm -rf x"}}, reply: reply, expired: ex})
	time.Sleep(50 * time.Millisecond)
	if len(reply) != 0 || strings.Contains(buf.String(), "rm") {
		t.Error("an expired request must not run")
	}
	// a dialog on screen: commands that act are refused, reading works
	m.mode = modeConfirm
	if r, _ := m.ctl(ctlReq{Cmd: "send-keys", Args: []string{"x"}}); r.OK || !strings.Contains(r.Error, "busy") {
		t.Errorf("must be busy: %+v", r)
	}
	if r, _ := m.ctl(ctlReq{Cmd: "capture-pane"}); !r.OK {
		t.Error(r.Error)
	}
	m.mode = modeTerm
	// a split while the menu is open on that pane drops the menu
	m.openMenu(m.tabs[0].Focus, 2, 2)
	if r, _ := m.ctl(ctlReq{Cmd: "split-window", Horiz: true}); !r.OK {
		t.Fatal(r.Error)
	}
	if m.menu != nil {
		t.Error("the menu must be closed: its pane is now an inner node")
	}
	if r, _ := m.ctl(ctlReq{Cmd: "capture-pane", Start: "-", Escapes: true}); r.OK {
		t.Error("-e with -S must be refused")
	}
	if r, _ := m.ctl(ctlReq{Cmd: "save-session", Args: []string{lastSessionName}}); r.OK {
		t.Error("the reserved session name must be refused")
	}
}

func TestCtlDirChecks(t *testing.T) {
	d := filepath.Join(t.TempDir(), "run")
	t.Setenv("SSHTUI_CONTROL_DIR", d)
	got, err := ensureCtlDir()
	if err != nil || got != d {
		t.Fatal(err)
	}
	_ = os.Chmod(d, 0o755)
	if _, err := ensureCtlDir(); err == nil {
		t.Error("an existing folder that is not 0700 must be refused, not changed")
	}
	if fi, _ := os.Stat(d); fi.Mode().Perm() != 0o755 {
		t.Error("the folder must not be chmod-ed")
	}
	if liveSockets() != nil {
		t.Error("clients must not use sockets in an open folder")
	}
	_ = os.Chmod(d, 0o700)
	link := filepath.Join(t.TempDir(), "link")
	_ = os.Symlink(d, link)
	t.Setenv("SSHTUI_CONTROL_DIR", link)
	if _, err := ensureCtlDir(); err == nil {
		t.Error("a symlink must be refused")
	}

	// other files in the folder are never removed
	t.Setenv("SSHTUI_CONTROL_DIR", d)
	other := filepath.Join(d, "docker.sock")
	_ = os.WriteFile(other, nil, 0o600)
	cleanStaleSockets(d)
	if _, err := os.Stat(other); err != nil {
		t.Error("cleanStaleSockets removed a file that is not ours")
	}

	// two live instances: the client asks which one
	for _, n := range []string{"111.sock", "222.sock"} {
		ln, err := listenPrivate(filepath.Join(d, n))
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		if fi, _ := os.Stat(filepath.Join(d, n)); fi.Mode().Perm() != 0o600 {
			t.Errorf("socket mode %v", fi.Mode().Perm())
		}
	}
	t.Setenv("SSHTUI_SOCKET", "")
	if _, err := dialCtl(""); err == nil || !strings.Contains(err.Error(), "2 sshtui instances") {
		t.Errorf("must refuse to guess: %v", err)
	}
}
