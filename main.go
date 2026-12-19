package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

var version = "dev"

func main() {
	defer func() { os.Exit(exitCode) }() // after the deferred socket cleanup
	run()
}

func run() {
	// "sshtui list-panes ...": client of a running instance.
	if len(os.Args) > 1 {
		a := os.Args[1]
		if _, ok := findCtlCommand(a); ok || a == "--json" || a == "--socket" || strings.HasPrefix(a, "--socket=") {
			exitCode = runCtl(os.Args[1:], os.Stdout, os.Stderr)
			return
		}
		if a == "help" || a == "ctl-help" {
			ctlUsage(os.Stdout)
			return
		}
	}
	lang := flag.String("lang", "", "interface language: en, es (default: saved setting, then $LANG)")
	restore := flag.Bool("restore", false, "restore the last session on start")
	session := flag.String("session", "", "load a saved session by name on start")
	scrollback := flag.Int("scrollback", 0, fmt.Sprintf("lines of history per pane, %d-%d (saved; default %d)", minScrollback, maxScrollback, defaultScrollback))
	control := flag.Bool("control", os.Getenv("SSHTUI_CONTROL") == "1", "let scripts and agents drive this instance through a control socket (see: sshtui help)")
	headless := flag.Bool("headless", false, "run without a terminal, driven only through the control socket")
	size := flag.String("size", "200x50", "screen size in headless mode, WxH")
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

	var w, h int
	if *headless {
		if _, err := fmt.Sscanf(*size, "%dx%d", &w, &h); err != nil || w < 20 || h < 5 || w > 1000 || h > 500 {
			fmt.Fprintln(os.Stderr, "--size must be WxH, for example 200x50")
			os.Exit(2)
		}
	}
	m := newModel(st, options{restore: *restore, session: *session, headless: *headless, w: w, h: h})
	if *headless {
		prog = tea.NewProgram(m, tea.WithInput(nil), tea.WithoutRenderer(), tea.WithOutput(io.Discard))
	} else {
		prog = tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseAllMotion())
	}
	if *control || *headless {
		sock, stop, err := startControl()
		if err != nil {
			fmt.Fprintln(os.Stderr, "control socket:", err)
			os.Exit(1)
		}
		defer stop()
		if *headless {
			fmt.Println(sock)
		} else {
			m.setStatus(T("ctl.on", sock))
		}
	}
	if _, err := prog.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		exitCode = 1
	}
}

var exitCode int
