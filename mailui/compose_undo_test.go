package mailui

import (
	"testing"

	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
)

// Write's body takes typing back a word at a time (desktop-ui-widgets R104),
// with Ctrl+Z in the body and with Edit › Undo and Redo.
func TestWriteBodyUndoes(t *testing.T) {
	cli := demoClient(t)
	_, w, _, body, _, _ := openWriteForAutosave(t, cli, ComposeOptions{})
	var edit *widgets.Menu
	widget.Walk(w.Content(), func(c widget.Component) {
		if bar, ok := c.(*widgets.MenuBar); ok {
			for _, m := range bar.Menus() {
				if m.Title == "&Edit" {
					edit = m
				}
			}
		}
	})
	item := func(text string) func() {
		for _, it := range edit.Items {
			if it.Text == text {
				return it.OnClick
			}
		}
		t.Fatalf("Edit has no %q", text)
		return nil
	}
	start := body.Text
	body.SetSelection(0, 0)
	for _, r := range "Dear team " {
		body.TextInput(r)
	}
	body.KeyPress(widget.KeyEvent{Key: platform.KeyZ, Mods: platform.ModCtrl})
	if body.Text != "Dear "+start {
		t.Fatalf("Ctrl+Z left %q", body.Text)
	}
	item("&Undo")()
	if body.Text != start {
		t.Fatalf("Edit › Undo left %q", body.Text)
	}
	item("&Redo")()
	if body.Text != "Dear "+start {
		t.Fatalf("Edit › Redo gave %q", body.Text)
	}
}
