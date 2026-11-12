package mailui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
	"goframework.io/graphics-paint2d"
)

// A message that went closes its Write window: no dialog to dismiss after
// every send, as in Thunderbird. It is in Sent.
func TestSentMessageClosesTheWriteWindow(t *testing.T) {
	cli := demoClient(t)
	a, w, fields, body, _, _ := openWriteForAutosave(t, cli, ComposeOptions{})
	fields["To"].SetText("bob@example.com")
	fields["Subject"].SetText("Straight out")
	body.SetText("hello")

	var send func()
	widget.Walk(w.Content(), func(c widget.Component) {
		if tb, ok := c.(*widgets.ToolBar); ok {
			for _, it := range tb.Items() {
				if it.Text == "Send" {
					send = it.OnClick
				}
			}
		}
	})
	if send == nil {
		t.Fatal("no Send on the Write window's toolbar")
	}
	send()
	a.PumpOnce()
	if w.Overlay() != nil {
		t.Fatal("a dialog is up after the message went")
	}
	for _, open := range a.Windows() {
		if open == w {
			t.Fatal("the Write window is still open")
		}
	}
	sent, _ := cli.ListMessages(mailcore.FolderAdaSent, mailcore.Filter{Query: "Straight out"})
	if len(sent) != 1 {
		t.Fatalf("Sent has %d copies", len(sent))
	}
}

// Files attached in Write are listed under the fields, each with its
// remove button; the ones left are what goes with the message. The Attach
// button opens the file dialog (it once said the dialog was a stub).
func TestWriteListsAndRemovesAttachments(t *testing.T) {
	cli := demoClient(t)
	a, w, fields, body, _, _ := openWriteForAutosave(t, cli, ComposeOptions{})
	dir := t.TempDir()
	keep, drop := filepath.Join(dir, "keep.txt"), filepath.Join(dir, "drop.txt")
	for _, path := range []string{keep, drop} {
		if err := os.WriteFile(path, []byte("attached "+filepath.Base(path)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	off, ok := w.Surface().(*platform.Offscreen)
	if !ok {
		t.Skip("no offscreen surface")
	}
	o := widget.DeviceOrigin(body)
	b := body.LocalBounds()
	off.SimulateDrop(paint2d.Pt(o.X+b.Dx()/2, o.Y+b.Dy()/2), map[string][]byte{
		"text/uri-list": []byte("file://" + filepath.ToSlash(keep) + "\r\nfile://" + filepath.ToSlash(drop) + "\r\n"),
	})
	a.PumpOnce()
	chips := func() map[string]*widgets.ToolButton {
		found := map[string]*widgets.ToolButton{}
		widget.Walk(w.Content(), func(c widget.Component) {
			if tb, ok := c.(*widgets.ToolButton); ok && strings.HasPrefix(tb.Tip, "Remove ") && tb.Visible() {
				found[tb.Text] = tb
			}
		})
		return found
	}
	listed := chips()
	if len(listed) != 2 || listed["keep.txt"] == nil || listed["drop.txt"] == nil {
		t.Fatalf("attachments listed: %v", listed)
	}
	listed["drop.txt"].OnClick()
	a.PumpOnce()
	if listed = chips(); len(listed) != 1 || listed["keep.txt"] == nil {
		t.Fatalf("after removing drop.txt: %v", listed)
	}

	var attachBtn, send func()
	widget.Walk(w.Content(), func(c widget.Component) {
		if tb, ok := c.(*widgets.ToolBar); ok {
			for _, it := range tb.Items() {
				switch it.Text {
				case "Attach":
					attachBtn = it.OnClick
				case "Send":
					send = it.OnClick
				}
			}
		}
	})
	if attachBtn == nil || send == nil {
		t.Fatal("no Attach or Send on the toolbar")
	}
	attachBtn()
	a.PumpOnce()
	// the toolkit's chooser (an overlay holding its path field), in the
	// home folder
	home, _ := os.UserHomeDir()
	var path *widgets.TextField
	for _, layer := range w.Overlays() {
		widget.Walk(layer, func(c widget.Component) {
			if tf, ok := c.(*widgets.TextField); ok && tf.Placeholder == "Path" {
				path = tf
			}
		})
	}
	if path == nil {
		t.Fatal("Attach did not open the file dialog")
	}
	if path.Text != home {
		t.Fatalf("the dialog opened in %q, want the home folder %q", path.Text, home)
	}
	for len(w.Overlays()) > 0 {
		w.PopOverlay(w.Overlay())
	}
	a.PumpOnce()

	fields["To"].SetText("bob@example.com")
	fields["Subject"].SetText("With one file")
	send()
	a.PumpOnce()
	sent, _ := cli.ListMessages(mailcore.FolderAdaSent, mailcore.Filter{Query: "With one file"})
	if len(sent) != 1 {
		t.Fatalf("Sent has %d copies", len(sent))
	}
	if got := sent[0].Attachments; len(got) != 1 || got[0] != "keep.txt" {
		t.Fatalf("sent with attachments %v, want keep.txt alone", got)
	}
}
