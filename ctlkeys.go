package main

import (
	"fmt"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
)

// tmux key names for send-keys. A word that is not a key name is sent as
// text, like tmux does; with -l everything is text.
var ctlKeyNames = map[string]rune{
	"enter": uv.KeyEnter, "cr": uv.KeyEnter, "escape": uv.KeyEscape, "esc": uv.KeyEscape,
	"tab": uv.KeyTab, "bspace": uv.KeyBackspace, "backspace": uv.KeyBackspace, "space": uv.KeySpace,
	"up": uv.KeyUp, "down": uv.KeyDown, "left": uv.KeyLeft, "right": uv.KeyRight,
	"home": uv.KeyHome, "end": uv.KeyEnd,
	"pageup": uv.KeyPgUp, "pgup": uv.KeyPgUp, "ppage": uv.KeyPgUp,
	"pagedown": uv.KeyPgDown, "pgdn": uv.KeyPgDown, "npage": uv.KeyPgDown,
	"ic": uv.KeyInsert, "insert": uv.KeyInsert, "dc": uv.KeyDelete, "delete": uv.KeyDelete,
	"f1": uv.KeyF1, "f2": uv.KeyF2, "f3": uv.KeyF3, "f4": uv.KeyF4, "f5": uv.KeyF5, "f6": uv.KeyF6,
	"f7": uv.KeyF7, "f8": uv.KeyF8, "f9": uv.KeyF9, "f10": uv.KeyF10, "f11": uv.KeyF11, "f12": uv.KeyF12,
}

// parseCtlKey turns "Enter", "C-c", "M-x", "C-M-Left", "S-Tab" or "BTab"
// into a key. ok is false for words that are not key names.
func parseCtlKey(s string) (uv.KeyPressEvent, bool) {
	if strings.EqualFold(s, "BTab") {
		return uv.KeyPressEvent{Code: uv.KeyTab, Mod: uv.ModShift}, true
	}
	var mod uv.KeyMod
	rest := s
	for len(rest) > 2 && rest[1] == '-' {
		switch rest[0] {
		case 'C', 'c':
			mod |= uv.ModCtrl
		case 'M', 'm':
			mod |= uv.ModAlt
		case 'S', 's':
			mod |= uv.ModShift
		default:
			return uv.KeyPressEvent{}, false
		}
		rest = rest[2:]
	}
	if code, ok := ctlKeyNames[strings.ToLower(rest)]; ok {
		return uv.KeyPressEvent{Code: code, Mod: mod}, true
	}
	r := []rune(rest)
	if mod != 0 && len(r) == 1 {
		k := uv.KeyPressEvent{Code: r[0], Mod: mod}
		if mod&uv.ModCtrl != 0 {
			k.Code = []rune(strings.ToLower(rest))[0]
		} else {
			k.Text = rest
		}
		return k, true
	}
	return uv.KeyPressEvent{}, false
}

// sendKeys sends tmux-style keys to the pane.
func sendKeys(p *Pane, keys []string, literal bool) error {
	if len(keys) == 0 {
		return fmt.Errorf("send-keys: no keys")
	}
	em := p.emu()
	for _, k := range keys {
		if !literal {
			if ev, ok := parseCtlKey(k); ok {
				if ev.Code == uv.KeySpace && ev.Mod == 0 {
					em.SendText(" ")
				} else {
					em.SendKey(ev)
				}
				continue
			}
		}
		em.SendText(k)
	}
	return nil
}
