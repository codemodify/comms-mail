package mailui

import (
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
	"goframework.io/graphics-paint2d"
)

// The window's keys (when focus is not a text field): handleKey in ui.go,
// listed for people in ShortcutHelp below.

type shortcutRoot struct {
	widget.Base
	onKey   func(widget.KeyEvent) bool
	onReady func(widget.Component)
	ready   bool
}

func wrapShortcuts(col *widgets.FlexBox, on func(widget.KeyEvent) bool) widget.Component {
	return wrapShortcutsReady(col, on, nil)
}

func wrapShortcutsReady(col *widgets.FlexBox, on func(widget.KeyEvent) bool, ready func(widget.Component)) widget.Component {
	s := &shortcutRoot{onKey: on, onReady: ready}
	s.Init(s)
	if col != nil {
		s.Add(col)
	}
	return s
}

func (s *shortcutRoot) Measure(c layout.Constraints) paint2d.Point {
	if len(s.Children()) == 0 {
		return paint2d.Point{}
	}
	return s.Children()[0].Measure(c)
}

func (s *shortcutRoot) Arrange(r paint2d.Rect) {
	s.SetBounds(r)
	if len(s.Children()) > 0 {
		s.Children()[0].Arrange(paint2d.XYWH(0, 0, r.Dx(), r.Dy()))
	}
	if !s.ready && s.Host() != nil && s.onReady != nil {
		s.ready = true
		s.onReady(s)
	}
}

func (s *shortcutRoot) Paint(*paint2d.Context) {}

func (s *shortcutRoot) KeyPress(e widget.KeyEvent) bool {
	if s.onKey != nil && s.onKey(e) {
		return true
	}
	return false
}

func isTextFocus(c widget.Component) bool {
	switch t := c.(type) {
	case *widgets.TextField, *widgets.NumberField:
		return true
	case *widgets.TextArea:
		return !t.ReadOnly
	default:
		return false
	}
}

func isHashDelete(e widget.KeyEvent) bool {
	if e.Key == platform.KeyHash {
		return true
	}
	return e.Key == platform.Key3 && e.Mods.Shift() && !e.Mods.Ctrl()
}

// ShortcutHelp is documented in docs/mail.md. The owner, 2026-11-18: F5,
// Ctrl+N, Ctrl+L and F7/F8 out (no code handles them), and the keys
// handleKey has that it did not list in; then Ctrl+R Reply out (no code
// handles it either; the owner, 2026-11-18, answer 21).
const ShortcutHelp = `Thunderbird-like (thread list focused, not a text field)
  n / p     next / previous message
  e         open the message in a tab of its own
  #         delete (also d, Del)
  r         reply
  Shift+R   reply all (also Ctrl+Shift+R)
  f         forward
  c         compose (Write)
  m         mark as read
  s         star / unstar
  t         tag the message (the tag menu)
  a         archive (move to Archive)
  j         junk (move to Junk)
  Ctrl+Z    undo the last move or delete

Menus
  Ctrl+F    Search
  Ctrl+P    Print the message
  Ctrl+,    Settings
  F10       the app menu
  Ctrl+Q    Quit
  Ctrl+U    Message Source (raw RFC822)
  Esc       closes a tooltip, popup or overlay`
