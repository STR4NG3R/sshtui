package main

import (
	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
)

type keyDef struct {
	code rune
	mod  uv.KeyMod
}

var specialKeys = map[tea.KeyType]keyDef{
	tea.KeyUp:             {uv.KeyUp, 0},
	tea.KeyDown:           {uv.KeyDown, 0},
	tea.KeyLeft:           {uv.KeyLeft, 0},
	tea.KeyRight:          {uv.KeyRight, 0},
	tea.KeyShiftUp:        {uv.KeyUp, uv.ModShift},
	tea.KeyShiftDown:      {uv.KeyDown, uv.ModShift},
	tea.KeyShiftLeft:      {uv.KeyLeft, uv.ModShift},
	tea.KeyShiftRight:     {uv.KeyRight, uv.ModShift},
	tea.KeyCtrlUp:         {uv.KeyUp, uv.ModCtrl},
	tea.KeyCtrlDown:       {uv.KeyDown, uv.ModCtrl},
	tea.KeyCtrlLeft:       {uv.KeyLeft, uv.ModCtrl},
	tea.KeyCtrlRight:      {uv.KeyRight, uv.ModCtrl},
	tea.KeyCtrlShiftUp:    {uv.KeyUp, uv.ModCtrl | uv.ModShift},
	tea.KeyCtrlShiftDown:  {uv.KeyDown, uv.ModCtrl | uv.ModShift},
	tea.KeyCtrlShiftLeft:  {uv.KeyLeft, uv.ModCtrl | uv.ModShift},
	tea.KeyCtrlShiftRight: {uv.KeyRight, uv.ModCtrl | uv.ModShift},
	tea.KeyHome:           {uv.KeyHome, 0},
	tea.KeyEnd:            {uv.KeyEnd, 0},
	tea.KeyPgUp:           {uv.KeyPgUp, 0},
	tea.KeyPgDown:         {uv.KeyPgDown, 0},
	tea.KeyDelete:         {uv.KeyDelete, 0},
	tea.KeyInsert:         {uv.KeyInsert, 0},
	tea.KeyShiftTab:       {uv.KeyTab, uv.ModShift},
	tea.KeyF1:             {uv.KeyF1, 0},
	tea.KeyF2:             {uv.KeyF2, 0},
	tea.KeyF3:             {uv.KeyF3, 0},
	tea.KeyF4:             {uv.KeyF4, 0},
	tea.KeyF5:             {uv.KeyF5, 0},
	tea.KeyF6:             {uv.KeyF6, 0},
	tea.KeyF7:             {uv.KeyF7, 0},
	tea.KeyF8:             {uv.KeyF8, 0},
	tea.KeyF9:             {uv.KeyF9, 0},
	tea.KeyF10:            {uv.KeyF10, 0},
	tea.KeyF11:            {uv.KeyF11, 0},
	tea.KeyF12:            {uv.KeyF12, 0},
}

// sendKeyToPane translates a Bubble Tea key into the byte sequence the remote
// expects. The emulator encodes it so modes such as application-cursor keys
// are honoured.
func sendKeyToPane(p *Pane, msg tea.KeyMsg) {
	em := p.emu()
	alt := uv.KeyMod(0)
	if msg.Alt {
		alt = uv.ModAlt
	}
	if msg.Paste {
		em.Paste(string(msg.Runes))
		return
	}
	t := msg.Type
	switch {
	case t == tea.KeyRunes:
		if len(msg.Runes) == 0 {
			return
		}
		if msg.Alt {
			em.SendKey(uv.KeyPressEvent{Code: msg.Runes[0], Text: string(msg.Runes), Mod: alt})
			return
		}
		em.SendText(string(msg.Runes))
	case t == tea.KeySpace:
		em.SendText(" ")
	case t == tea.KeyEnter:
		em.SendKey(uv.KeyPressEvent{Code: uv.KeyEnter, Mod: alt})
	case t == tea.KeyTab:
		em.SendKey(uv.KeyPressEvent{Code: uv.KeyTab, Mod: alt})
	case t == tea.KeyBackspace:
		em.SendKey(uv.KeyPressEvent{Code: uv.KeyBackspace, Mod: alt})
	case t == tea.KeyEsc:
		em.SendKey(uv.KeyPressEvent{Code: uv.KeyEscape, Mod: alt})
	case t >= tea.KeyCtrlA && t <= tea.KeyCtrlZ:
		em.SendKey(uv.KeyPressEvent{Code: rune('a' + int(t) - int(tea.KeyCtrlA)), Mod: uv.ModCtrl | alt})
	default:
		if d, ok := specialKeys[t]; ok {
			em.SendKey(uv.KeyPressEvent{Code: d.code, Mod: d.mod | alt})
			return
		}
		if t >= 0 && t < 32 { // remaining control characters (Ctrl+@, Ctrl+\, ...)
			p.Write([]byte{byte(t)})
		}
	}
}
