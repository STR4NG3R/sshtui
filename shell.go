package main

import (
	"net/url"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Things sshtui types into the remote shell: the folder tracker (OSC 7) and
// "cd" for a double-clicked folder. Both only run when the shell is waiting
// at an empty prompt, and every name is single-quoted.

// trackerBody makes bash and zsh report their folder (OSC 7) before every
// prompt. It adds to PROMPT_COMMAND / precmd_functions instead of replacing
// them (only once), keeps $? for the prompt and other hooks, and
// percent-encodes "%" in the folder. It starts with a space so shells set to
// ignore such lines keep it out of the history.
const trackerBody = ` _sshtui_osc7() { local r=$?; printf '\033]7;file://%s%s\007' "${HOSTNAME:-$HOST}" "${PWD//\%/%25}"; return $r; }; ` +
	`if [ -n "$ZSH_VERSION" ]; then (( ${precmd_functions[(I)_sshtui_osc7]} )) || precmd_functions+=(_sshtui_osc7); ` +
	`else case ";$PROMPT_COMMAND;" in *";_sshtui_osc7;"*) ;; *) PROMPT_COMMAND="_sshtui_osc7${PROMPT_COMMAND:+;$PROMPT_COMMAND}";; esac; fi; `

// trackerSnippet returns the tracker for a prompt that ends at column cx of
// a pane w columns wide. It ends by erasing its own echo (the lines it took
// on screen), so the output above it, such as an ls, stays as it was.
func trackerSnippet(cx, w int) string {
	if w < 1 {
		w = 80
	}
	rows := 1
	for {
		s := trackerBody + "printf '\\r\\033[" + itoa(rows) + "A\\033[J'"
		need := (cx+len(s)-1)/w + 1
		if need == rows {
			return s + "\r"
		}
		rows = need
	}
}

// promptChars end a typical shell prompt: bash "$ ", root "# ", zsh "% ",
// and the arrows of popular themes. ">" is left out on purpose: it ends the
// prompts of python, node, mysql and the shell's own continuation lines.
const promptChars = "$#%❯➜λ»"

// idlePrompt tells whether a shell waits at an empty prompt: the cursor is
// right after a prompt character and a space, with nothing after it.
func (p *Pane) idlePrompt() bool {
	if p.State() != PaneConnected || p.emu().IsAltScreen() || p.MouseReporting() {
		return false
	}
	em := p.emu()
	cp := em.CursorPosition()
	sb, w, _ := p.geom()
	line := sb + cp.Y
	text := p.SelText(&Sel{Has: true, Start: Pos{line, 0}, End: Pos{line, w - 1}})
	r := []rune(text)
	// SelText trims trailing blanks: the cursor must be one column after
	// the text, i.e. right after "<prompt char><space>".
	if len(r) == 0 || cp.X != ansi.StringWidth(text)+1 {
		return false
	}
	if !strings.ContainsRune(promptChars, r[len(r)-1]) {
		return false
	}
	// "postgres=# " (psql) is not a shell.
	return len(r) < 2 || r[len(r)-2] != '='
}

// loginShell asks the server for the user's login shell (once per
// connection): "bash", "zsh", "fish"...
func (p *Pane) loginShell() string {
	p.mu.Lock()
	client, sh := p.client, p.shell
	p.mu.Unlock()
	if sh != "" || client == nil {
		return sh
	}
	sess, err := client.NewSession()
	if err != nil {
		return ""
	}
	defer sess.Close()
	out, _ := sess.Output(`basename "$SHELL"`)
	sh = strings.TrimSpace(string(out))
	if sh == "" {
		sh = "?"
	}
	p.mu.Lock()
	p.shell = sh
	p.mu.Unlock()
	return sh
}

// trackable: the tracker is bash/zsh syntax; fish, csh and others would
// print an error, so they are left alone.
func trackable(sh string) bool { return sh == "bash" || sh == "zsh" }

// autoTrack installs the folder tracker once per connection when sshtui
// does not know the folder (no OSC 7 and no full path in the prompt, as
// with the default zsh prompt of macOS). It runs in the background because
// it asks the server for the login shell first.
func (m *model) autoTrack(p *Pane) {
	if p.Cwd() != "" || p.promptCwd() != "" || p.tracked.Load() || !p.idlePrompt() {
		return
	}
	p.tracked.Store(true)
	go func() {
		if !trackable(p.loginShell()) {
			return
		}
		if msg := p.typeTracker(); msg != "" {
			send(statusMsg(T("file.autotrack")))
		}
	}()
}

// typeTracker types the tracker if the shell is at an empty prompt.
func (p *Pane) typeTracker() string {
	if !p.idlePrompt() {
		return ""
	}
	cx := p.emu().CursorPosition().X
	w, _ := p.size()
	p.tracked.Store(true)
	p.Write([]byte(trackerSnippet(cx, w)))
	return "ok"
}

// trackCwd types the tracker into the shell of p (menu entry).
func (m *model) trackCwd(p *Pane, _ bool) tea.Cmd {
	if !p.idlePrompt() {
		m.setStatus(T("file.notidle"))
		return nil
	}
	return func() tea.Msg {
		if sh := p.loginShell(); !trackable(sh) {
			return statusMsg(T("file.noshell", sh))
		}
		if p.typeTracker() == "" {
			return statusMsg(T("file.notidle"))
		}
		return statusMsg(T("file.tracking"))
	}
}

// shellSafe tells whether s can be passed to a shell: valid UTF-8 and no
// control characters (a newline would end the command).
func shellSafe(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// shellQuote escapes s so that sh, bash, zsh, ksh and fish all read it as one
// word. It backslash-escapes every ASCII character that is not plainly safe;
// letters are never escaped (fish gives "\e", "\n"... a meaning). Single
// quotes are avoided because fish treats backslashes inside them specially.
// The caller must check shellSafe first.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	var b strings.Builder
	for _, r := range s {
		safe := r >= 0x80 || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			strings.ContainsRune("._/@+=:,-", r)
		if !safe {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// openDir types "cd" for a folder name taken from the screen. The name was
// checked against the folder listing; control characters are refused.
func (m *model) openDir(p *Pane, name string) bool {
	if name == "" || !shellSafe(name) || !p.idlePrompt() {
		return false
	}
	p.Write([]byte("cd -- " + shellQuote(name) + "\r"))
	m.setStatus(T("file.cd", name))
	return true
}

// parseCwd extracts the path of an OSC 7 file:// URL. Shells send it either
// percent-encoded or raw (our tracker sends $PWD as is).
func parseCwd(s string) string {
	rest, ok := strings.CutPrefix(s, "file://")
	if !ok {
		return ""
	}
	i := strings.IndexByte(rest, '/')
	if i < 0 {
		return ""
	}
	p := rest[i:]
	if u, err := url.PathUnescape(p); err == nil {
		p = u
	}
	if !shellSafe(p) {
		return "" // the server controls this text: no escape sequences
	}
	return path.Clean(p)
}
