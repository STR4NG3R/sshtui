package main

import (
	"os"
	"strings"
	"unicode/utf8"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func useSystemClipboard() bool { return os.Getenv("SSHTUI_NOCLIP") == "" }

func inSSHSession() bool {
	return os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != ""
}

// copyText puts s in the system clipboard. When there is no clipboard tool
// (or sshtui itself runs over SSH) it also emits an OSC 52 sequence, which
// most modern terminals turn into a clipboard write. An internal buffer is
// always kept so paste works inside sshtui regardless.
func (m *model) copyText(s string) tea.Cmd {
	if s == "" {
		return nil
	}
	m.clip = s
	ok := useSystemClipboard() && clipboard.WriteAll(s) == nil
	if (!ok || inSSHSession()) && useSystemClipboard() && len(s) < 1<<20 {
		_, _ = os.Stdout.WriteString(ansi.SetSystemClipboard(s))
	}
	m.setStatus(T("msg.copied", utf8.RuneCountInString(s)))
	return nil
}

// pasteText sends the clipboard (or the internal buffer) to the focused pane.
func (m *model) pasteText() tea.Cmd {
	p := m.focusedPane()
	if p == nil || p.State() != PaneConnected {
		return nil
	}
	s := ""
	if useSystemClipboard() {
		s, _ = clipboard.ReadAll()
	}
	if s == "" {
		s = m.clip
	}
	if s == "" {
		m.setStatus(T("msg.pasteempty"))
		return nil
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r")
	p.setSel(nil)
	p.Scroll = 0
	p.emu().Paste(s)
	return nil
}
