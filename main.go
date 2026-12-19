package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

var version = "dev"

func main() {
	lang := flag.String("lang", "", "interface language: en, es (default: saved setting, then $LANG)")
	restore := flag.Bool("restore", false, "restore the last session on start")
	session := flag.String("session", "", "load a saved session by name on start")
	scrollback := flag.Int("scrollback", 0, fmt.Sprintf("lines of history per pane, %d-%d (saved; default %d)", minScrollback, maxScrollback, defaultScrollback))
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("sshtui", version)
		return
	}
	st, err := OpenStore()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	switch {
	case *lang != "":
		if !validLang(*lang) {
			fmt.Fprintf(os.Stderr, "unsupported language %q (available: %v)\n", *lang, languages)
			os.Exit(2)
		}
		setLang(*lang)
		st.Cfg.Lang = *lang
		_ = st.SaveConfig()
	case validLang(st.Cfg.Lang):
		setLang(st.Cfg.Lang)
	default:
		setLang(detectLang())
	}

	if *scrollback != 0 {
		if !validScrollback(*scrollback) {
			fmt.Fprintf(os.Stderr, "--scrollback must be between %d and %d\n", minScrollback, maxScrollback)
			os.Exit(2)
		}
		st.Cfg.Scrollback = *scrollback
		_ = st.SaveConfig()
	}
	applyScrollback(st.Cfg.Scrollback)

	m := newModel(st, options{restore: *restore, session: *session})
	prog = tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseAllMotion())
	if _, err := prog.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
