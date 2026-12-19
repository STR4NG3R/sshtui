package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Client side of the control socket: "sshtui <command> [flags] [args]",
// with tmux names and flags where they exist.

type ctlCommand struct {
	name    string
	aliases []string
	usage   string
	help    string
}

var ctlCommands = []ctlCommand{
	{"list-panes", []string{"lsp"}, "[-a] [-t tab]", "list panes of the active tab (-a: all tabs)"},
	{"list-tabs", []string{"list-windows", "lsw"}, "", "list tabs"},
	{"list-hosts", nil, "", "list saved hosts"},
	{"list-sessions", []string{"ls"}, "", "list saved sessions (layouts)"},
	{"list-instances", nil, "", "list running sshtui instances with control"},
	{"capture-pane", []string{"capturep"}, "[-t target] [-S -N|-] [-e] [-p]", "print the screen (-S: also N history lines, - for all; -e: keep colors)"},
	{"send-keys", []string{"send"}, "[-t target] [-l] key...", "send keys: text, Enter, C-c, M-x, Up, Tab, Escape, F1... (-l: all literal)"},
	{"wait", []string{"wait-for"}, "[-t target] [-p] [-r regex | text] [-T seconds] [-S -N|-]", "wait until the text/regex shows up (-p: until the shell is back at its prompt)"},
	{"run", nil, "[-t target] [-T seconds] command...", "type a command, wait for the prompt, print its output"},
	{"new-tab", []string{"new-window", "neww"}, "[-n name] host", "open a host in a new tab"},
	{"split-window", []string{"splitw"}, "[-t target] [-h|-v] [host]", "split a pane (-h: left|right, -v: top/bottom; default host: the same)"},
	{"select-pane", []string{"selectp"}, "-t target", "focus a pane"},
	{"select-tab", []string{"select-window", "selectw"}, "-t target", "show a tab"},
	{"rename-tab", []string{"rename-window", "renamew"}, "[-t target] name", "rename a tab"},
	{"kill-pane", []string{"killp"}, "[-t target]", "close a pane"},
	{"kill-tab", []string{"kill-window", "killw"}, "[-t target]", "close a tab"},
	{"reconnect", []string{"respawn-pane", "respawnp"}, "[-t target]", "reconnect a pane"},
	{"save-session", nil, "name", "save the layout"},
	{"load-session", nil, "name", "open a saved layout"},
	{"start-server", []string{"start"}, "[--size WxH] [--restore | --session NAME]", "start a headless sshtui in the background"},
	{"kill-server", nil, "", "quit the sshtui instance"},
}

// ctlAllowedFlags lists the flags of each command (value flags included).
var ctlAllowedFlags = map[string]string{
	"list-panes": "at", "list-tabs": "", "list-hosts": "", "list-sessions": "",
	"capture-pane": "tSep", "send-keys": "tl", "wait": "tprTS", "run": "tT",
	"new-tab": "n", "split-window": "thv", "select-pane": "t", "select-tab": "t",
	"rename-tab": "t", "kill-pane": "t", "kill-tab": "t", "reconnect": "t",
	"save-session": "", "load-session": "", "kill-server": "",
}

// findCtlCommand returns the canonical name of a command word.
func findCtlCommand(w string) (string, bool) {
	for _, c := range ctlCommands {
		if c.name == w {
			return c.name, true
		}
		for _, a := range c.aliases {
			if a == w {
				return c.name, true
			}
		}
	}
	return "", false
}

func ctlUsage(w io.Writer) {
	fmt.Fprintln(w, `Control a running sshtui like tmux (for scripts and AI agents).

  sshtui [--socket PATH] [--json] COMMAND [flags] [args]

Targets (-t): %ID (pane id), TAB (number or name), TAB.PANE (both 1-based,
as on screen). Without -t: the focused pane of the active tab.
Flags go before the other arguments, as in tmux; use -- before text that
starts with -: "send-keys -t %2 -l -- -la".

The instance must have control enabled: "sshtui --control" (with the TUI)
or "sshtui start-server" (headless, in the background).

Commands:`)
	for _, c := range ctlCommands {
		name := c.name
		if len(c.aliases) > 0 {
			name += " (" + strings.Join(c.aliases, ", ") + ")"
		}
		fmt.Fprintf(w, "  %s %s\n      %s\n", name, c.usage, c.help)
	}
}

// ctlFlags parses tmux-style flags: "-t x", "-tx", "-al", stopping at the
// first word that is not a flag (or after "--").
type ctlFlags struct {
	vals  map[string]string
	bools map[byte]bool
	args  []string
}

func parseCtlFlags(args []string, withValue string) (ctlFlags, error) {
	f := ctlFlags{vals: map[string]string{}, bools: map[byte]bool{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			f.args = append(f.args, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' || (a[1] >= '0' && a[1] <= '9') {
			f.args = append(f.args, args[i:]...)
			break
		}
		for j := 1; j < len(a); j++ {
			c := a[j]
			if strings.IndexByte(withValue, c) < 0 {
				f.bools[c] = true
				continue
			}
			v := a[j+1:]
			if v == "" {
				if i+1 >= len(args) {
					return f, fmt.Errorf("-%c needs a value", c)
				}
				i++
				v = args[i]
			}
			f.vals[string(c)] = v
			break
		}
	}
	return f, nil
}

// ---------------------------------------------------------- connection

type ctlClient struct {
	conn net.Conn
	sc   *bufio.Scanner
	sock string
}

// liveSockets lists the sockets of running instances, newest first.
func liveSockets() []string {
	d := ctlDir()
	if checkCtlDir(d) != nil {
		return nil
	}
	ents, _ := os.ReadDir(d)
	type sk struct {
		p string
		t time.Time
	}
	var out []sk
	for _, e := range ents {
		p := filepath.Join(d, e.Name())
		if !isOurSocket(p) {
			continue
		}
		c, err := net.DialTimeout("unix", p, 300*time.Millisecond)
		if err != nil {
			continue
		}
		c.Close()
		fi, _ := e.Info()
		var t time.Time
		if fi != nil {
			t = fi.ModTime()
		}
		out = append(out, sk{p, t})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].t.After(out[j].t) })
	var ps []string
	for _, s := range out {
		ps = append(ps, s.p)
	}
	return ps
}

func dialCtl(sock string) (*ctlClient, error) {
	if sock == "" {
		sock = os.Getenv("SSHTUI_SOCKET")
	}
	if sock == "" {
		live := liveSockets()
		switch len(live) {
		case 0:
			return nil, errors.New(`no sshtui with control is running; start one with "sshtui start-server" or "sshtui --control"`)
		case 1:
		default:
			return nil, fmt.Errorf("%d sshtui instances are running; pick one with --socket PATH or SSHTUI_SOCKET:\n  %s",
				len(live), strings.Join(live, "\n  "))
		}
		sock = live[0]
	}
	if err := checkCtlDir(filepath.Dir(sock)); err != nil {
		return nil, err
	}
	c, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		return nil, fmt.Errorf("can not connect to %s: %v", sock, err)
	}
	if !peerIsMe(c) {
		c.Close()
		return nil, fmt.Errorf("%s is served by another user", sock)
	}
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64<<10), 64<<20)
	return &ctlClient{conn: c, sc: sc, sock: sock}, nil
}

func (c *ctlClient) do(r ctlReq) (ctlResp, error) {
	b, _ := json.Marshal(r)
	_ = c.conn.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := c.conn.Write(append(b, '\n')); err != nil {
		return ctlResp{}, err
	}
	if !c.sc.Scan() {
		if c.sc.Err() != nil {
			return ctlResp{}, c.sc.Err()
		}
		return ctlResp{}, errors.New("sshtui closed the connection")
	}
	var resp ctlResp
	if err := json.Unmarshal(c.sc.Bytes(), &resp); err != nil {
		return ctlResp{}, err
	}
	if !resp.OK {
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}

// ------------------------------------------------------------- main

// runCtl runs a client command; it returns the process exit code.
func runCtl(args []string, stdout, stderr io.Writer) int {
	sock, asJSON := "", false
	for len(args) > 0 {
		switch {
		case args[0] == "--json":
			asJSON = true
			args = args[1:]
			continue
		case args[0] == "--socket" && len(args) > 1:
			sock = args[1]
			args = args[2:]
			continue
		case strings.HasPrefix(args[0], "--socket="):
			sock = strings.TrimPrefix(args[0], "--socket=")
			args = args[1:]
			continue
		}
		break
	}
	if len(args) == 0 {
		ctlUsage(stderr)
		return 2
	}
	name, ok := findCtlCommand(args[0])
	if !ok {
		fmt.Fprintf(stderr, "sshtui: unknown command %q\n", args[0])
		return 2
	}
	err := ctlDispatch(name, args[1:], sock, asJSON, stdout, stderr)
	var ue usageError
	switch {
	case errors.As(err, &ue):
		fmt.Fprintf(stderr, "sshtui %s: %v\n", name, err)
		return 2
	case err != nil:
		fmt.Fprintf(stderr, "sshtui %s: %v\n", name, err)
		return 1
	}
	return 0
}

type usageError struct{ error }

func ctlDispatch(name string, args []string, sock string, asJSON bool, out, errw io.Writer) error {
	switch name {
	case "start-server":
		return startServer(args, out)
	case "list-instances":
		live := liveSockets()
		if asJSON {
			return json.NewEncoder(out).Encode(live)
		}
		for _, s := range live {
			fmt.Fprintln(out, s)
		}
		return nil
	}

	f, err := parseCtlFlags(args, "tSnTr")
	if err != nil {
		return usageError{err}
	}
	if allowed, ok := ctlAllowedFlags[name]; ok {
		for b := range f.bools {
			if strings.IndexByte(allowed, b) < 0 {
				return usageError{fmt.Errorf("unknown flag -%c (use -- before text that starts with -)", b)}
			}
		}
		for v := range f.vals {
			if !strings.Contains(allowed, v) {
				return usageError{fmt.Errorf("unknown flag -%s", v)}
			}
		}
	}
	c, err := dialCtl(sock)
	if err != nil {
		return err
	}
	defer c.conn.Close()
	t := f.vals["t"]

	print := func(r ctlResp, text func()) error {
		if asJSON {
			return json.NewEncoder(out).Encode(r)
		}
		text()
		return nil
	}

	switch name {
	case "wait":
		return ctlWait(c, f, out)
	case "run":
		return ctlRun(c, f, out)
	}

	req := ctlReq{Cmd: name, Target: t, Args: f.args, Literal: f.bools['l'], Escapes: f.bools['e'],
		Start: f.vals["S"], All: f.bools['a'], Name: f.vals["n"], Horiz: f.bools['h']}
	if name == "rename-tab" {
		if len(f.args) != 1 {
			return usageError{errors.New("give the new name")}
		}
		req.Name = f.args[0]
	}
	r, err := c.do(req)
	if err != nil {
		return err
	}
	return print(r, func() {
		switch name {
		case "list-panes":
			for _, p := range r.Panes {
				flags := ""
				if p.Active {
					flags += " active"
				}
				if p.Idle {
					flags += " idle"
				}
				if p.AltScr {
					flags += " fullscreen"
				}
				cwd := p.Cwd
				if cwd == "" {
					cwd = "-"
				}
				fmt.Fprintf(out, "%%%d\t%s\t%s\t%s\t%s\t%dx%d%s\n", p.ID, p.Target, p.Host, p.State, cwd, p.Width, p.Height, flags)
			}
		case "list-tabs":
			for _, tb := range r.Tabs {
				a := ""
				if tb.Active {
					a = " (active)"
				}
				fmt.Fprintf(out, "%d: %s, %d panes%s\n", tb.Index, tb.Name, tb.Panes, a)
			}
		case "list-hosts":
			for _, h := range r.Hosts {
				fmt.Fprintf(out, "%s\t%s@%s:%d\t%s\n", h.Name, h.User, h.Addr, h.Port, h.ID)
			}
		case "list-sessions":
			for _, s := range r.Sessions {
				fmt.Fprintln(out, s)
			}
		case "capture-pane":
			fmt.Fprintln(out, strings.TrimRight(r.Text, "\n"))
		case "new-tab", "split-window":
			if r.Pane != nil {
				fmt.Fprintf(out, "%%%d\t%s\n", r.Pane.ID, r.Pane.Target)
			}
		}
	})
}

func timeoutFlag(f ctlFlags) (time.Duration, error) {
	s, ok := f.vals["T"]
	if !ok {
		return 30 * time.Second, nil
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 {
		return 0, usageError{errors.New("-T wants seconds")}
	}
	return time.Duration(n * float64(time.Second)), nil
}

// ctlWait polls the pane until the text or regex appears, or (-p) until a
// shell prompt is back. It prints the screen when done.
func ctlWait(c *ctlClient, f ctlFlags, out io.Writer) error {
	timeout, err := timeoutFlag(f)
	if err != nil {
		return err
	}
	var re *regexp.Regexp
	switch {
	case f.vals["r"] != "":
		if re, err = regexp.Compile(f.vals["r"]); err != nil {
			return usageError{err}
		}
	case len(f.args) > 0:
		re = regexp.MustCompile(regexp.QuoteMeta(strings.Join(f.args, " ")))
	case !f.bools['p']:
		return usageError{errors.New("give a text, -r regex or -p")}
	}
	deadline := time.Now().Add(timeout)
	for {
		r, err := c.do(ctlReq{Cmd: "capture-pane", Target: f.vals["t"], Start: f.vals["S"]})
		if err != nil {
			return err
		}
		done := (re == nil || re.MatchString(r.Text)) && (!f.bools['p'] || r.Pane != nil && r.Pane.Idle)
		if done {
			fmt.Fprintln(out, strings.TrimRight(r.Text, "\n"))
			return nil
		}
		if r.Pane != nil && r.Pane.State == "dead" {
			return fmt.Errorf("pane %%%d is dead:\n%s", r.Pane.ID, strings.TrimRight(r.Text, "\n"))
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timeout after %s; screen:\n%s", timeout, strings.TrimRight(r.Text, "\n"))
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// ctlRun types a command, waits for the shell to return to its prompt and
// prints only what the command wrote. The output is found between the
// prompt line where the command was typed (the last line of the screen
// before it ran) and the new prompt, so text in the output that looks like
// the command does not confuse it.
func ctlRun(c *ctlClient, f ctlFlags, out io.Writer) error {
	timeout, err := timeoutFlag(f)
	if err != nil {
		return err
	}
	cmd := strings.Join(f.args, " ")
	if strings.TrimSpace(cmd) == "" {
		return usageError{errors.New("give a command")}
	}
	if strings.ContainsAny(cmd, "\r\n") {
		return usageError{errors.New("one line only")}
	}
	before, err := c.do(ctlReq{Cmd: "capture-pane", Target: f.vals["t"], Start: "-" + strconv.Itoa(runHistory)})
	if err != nil {
		return err
	}
	if before.Pane == nil || !before.Pane.Idle {
		return errors.New("the pane is not at an empty shell prompt (see capture-pane)")
	}
	t := "%" + strconv.Itoa(before.Pane.ID) // stay on this pane
	sb := before.Pane.History
	if _, err := c.do(ctlReq{Cmd: "send-keys", Target: t, Args: []string{cmd}, Literal: true}); err != nil {
		return err
	}
	if _, err := c.do(ctlReq{Cmd: "send-keys", Target: t, Args: []string{"Enter"}}); err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	for {
		time.Sleep(150 * time.Millisecond)
		// From the prompt line on: history grows as the command prints.
		r, err := c.do(ctlReq{Cmd: "capture-pane", Target: t, From: sb + before.Pane.CursorY})
		if err != nil {
			return err
		}
		lines := strings.Split(strings.TrimRight(r.Text, "\n"), "\n")
		if r.Pane.Idle && len(lines) > 1 {
			fmt.Fprint(out, outputBetween(lines, cmd))
			return nil
		}
		if r.Pane.State == "dead" {
			return fmt.Errorf("the connection ended:\n%s", tail(r.Text, 20))
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timeout after %s; the command may still run. Screen:\n%s", timeout, tail(r.Text, 20))
		}
	}
}

// runHistory: lines of history read before "run", only to know the size.
const runHistory = 0

// outputBetween drops the echo of the command at the top and the new
// prompt at the bottom. The echo can take several lines: a long command
// wraps, and some shells (bash 3.2 on macOS) redraw it over two lines. So
// lines are dropped until, joined, they contain the whole command.
func outputBetween(lines []string, cmd string) string {
	end := len(lines) - 1
	for end > 0 && strings.TrimSpace(lines[end]) == "" {
		end--
	}
	start := 1
	var echo strings.Builder
	for i := 0; i < end; i++ {
		echo.WriteString(strings.TrimRight(lines[i], " "))
		if strings.Contains(echo.String(), cmd) {
			start = i + 1
			break
		}
	}
	if start >= end {
		return ""
	}
	return strings.Join(lines[start:end], "\n") + "\n"
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// startServer runs "sshtui --headless" in the background and waits until
// its socket answers.
func startServer(args []string, out io.Writer) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, append([]string{"--headless"}, args...)...)
	cmd.SysProcAttr = detachAttr()
	d, err := ensureCtlDir()
	if err != nil {
		return err
	}
	logf, err := os.CreateTemp(d, "start-*.log")
	if err == nil {
		cmd.Stdout, cmd.Stderr = logf, logf
		defer func() { logf.Close(); _ = os.Remove(logf.Name()) }()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sock := filepath.Join(ctlDir(), strconv.Itoa(cmd.Process.Pid)+".sock")
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for i := 0; i < 100; i++ {
		select {
		case err := <-done:
			msg := ""
			if logf != nil {
				b, _ := os.ReadFile(logf.Name())
				msg = strings.TrimSpace(string(b))
			}
			return fmt.Errorf("the server exited (%v): %s", err, msg)
		case <-time.After(50 * time.Millisecond):
		}
		if c, err := net.DialTimeout("unix", sock, 200*time.Millisecond); err == nil {
			c.Close()
			fmt.Fprintln(out, sock)
			return nil
		}
	}
	_ = cmd.Process.Kill()
	return fmt.Errorf("the server did not open %s in time", sock)
}
