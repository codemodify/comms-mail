package mailtui

import (
	"bytes"
	"path/filepath"
	"strings"

	"github.com/codemodify/comms-mail/internal/mailprint"
	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// Print (Ctrl+P, the message menu's Print…) and Save As…. A terminal has
// no printer: the message is laid out as the window prints it
// (internal/mailprint) and written as a PDF, for a PDF viewer to print.
// Save As writes the message exactly as stored, as .eml.

// withFull runs do with the message acted on, its text loaded.
func (u *UI) withFull(what string, do func(mailcore.Message)) {
	m, ok := u.current()
	if !ok {
		u.say("No message")
		return
	}
	u.async(func() (any, error) {
		full, _, err := u.cli.GetMessage(m.ID)
		return full, err
	}, func(v any, err error) {
		if err != nil {
			u.warn(what, err.Error())
			return
		}
		do(v.(mailcore.Message))
	})
}

func (u *UI) printMessage() {
	if u.screen != u.main {
		return
	}
	u.withFull("Print", func(m mailcore.Message) {
		note := widgets.NewLabel("A terminal has no printer: the message is saved as a PDF, laid out as the window prints it, for a PDF viewer to print.")
		note.SetWrap(true)
		note.SetWidth(ui.Cells(60))
		var dialog *widgets.Dialog
		save := widgets.NewButton("Save as PDF…", func() {
			dialog.Close()
			name := strings.TrimSuffix(mailprint.EMLFileName(m), ".eml") + ".pdf"
			u.chooseSave("Print: save the PDF as", name, func(path string) {
				u.async(func() (any, error) {
					var b bytes.Buffer
					if err := mailprint.WritePDF(&b, m); err != nil {
						return nil, err
					}
					return path, mailcore.WriteFileAtomic(path, b.Bytes(), 0o600)
				}, func(v any, err error) {
					if err != nil {
						u.warn("Print", err.Error())
						return
					}
					u.say("Saved " + v.(string) + " to print")
				})
			})
		})
		save.SetName("print-pdf")
		cancel := widgets.NewButton("Cancel", func() { dialog.Close() })
		dialog = widgets.ShowDialog(u.app, "Print", note, save, cancel)
		save.Focus()
	})
}

// saveMessageAs writes the message acted on, exactly as stored, to a
// .eml, where the save dialog says (a name without an extension gets
// .eml), as the window's Save As.
func (u *UI) saveMessageAs() {
	m, ok := u.current()
	if !ok {
		u.say("No message")
		return
	}
	u.chooseSave("Save message as", mailprint.EMLFileName(m), func(path string) {
		if filepath.Ext(path) == "" {
			path += ".eml"
		}
		id := m.ID
		u.async(func() (any, error) {
			raw, err := u.cli.Raw(id)
			if err != nil {
				return nil, err
			}
			return path, mailcore.WriteFileAtomic(path, raw, 0o600)
		}, func(v any, err error) {
			if err != nil {
				u.warn("Save As", err.Error())
				return
			}
			u.say("Saved " + v.(string))
		})
	})
}
