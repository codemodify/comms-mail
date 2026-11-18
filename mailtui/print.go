package mailtui

import (
	"bytes"
	"os"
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
			u.chooseFolder("Print: save the PDF in", func(dir string) {
				name := strings.TrimSuffix(mailprint.EMLFileName(m), ".eml") + ".pdf"
				u.async(func() (any, error) {
					var b bytes.Buffer
					if err := mailprint.WritePDF(&b, m); err != nil {
						return nil, err
					}
					return writeNew(dir, name, b.Bytes())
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
// .eml: a folder, then the name.
func (u *UI) saveMessageAs() {
	m, ok := u.current()
	if !ok {
		u.say("No message")
		return
	}
	home, _ := os.UserHomeDir()
	_ = home
	u.chooseFolder("Save message as", func(dir string) {
		u.prompt("Save message as: the file's name", mailprint.EMLFileName(m), func(name string) {
			if filepath.Ext(name) == "" {
				name += ".eml"
			}
			id := m.ID
			u.async(func() (any, error) {
				raw, err := u.cli.Raw(id)
				if err != nil {
					return nil, err
				}
				return writeNew(dir, name, raw)
			}, func(v any, err error) {
				if err != nil {
					u.warn("Save As", err.Error())
					return
				}
				u.say("Saved " + v.(string))
			})
		})
	})
}
