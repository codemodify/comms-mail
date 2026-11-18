package mailui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/codemodify/comms-mail/internal/mailprint"
	"github.com/codemodify/comms-mail/mailcore"
	printing "goframework.io/desktop-ui-print"
	widgets "goframework.io/desktop-ui-widgets"
)

// Print and Save As. Print goes through goframework's desktop-ui-print:
// the system's print dialog (the print portal on Linux, else CUPS; the
// Print dialog on Windows; the print panel on macOS), the message laid out
// as mailprint lays it out (shared with the terminal UI and the web UI).
// Save As writes the message exactly as stored, as .eml.

// printPattern named the pages an earlier comms-mail handed to the browser
// to print; newSession still removes those left behind, once old.
const printPattern = "comms-mail-print-*.html"

// printMessage prints the primary message through the system's print
// dialog.
func (s *session) printMessage() {
	s.withFull("Print", func(m mailcore.Message) {
		printing.Print(s.win, mailprint.Job(m, printing.A4), func(err error) {
			switch {
			case err == nil:
				s.mark("Sent to the printer")
			case errors.Is(err, printing.ErrCancelled):
			case errors.Is(err, printing.ErrNoPrinting):
				widgets.Warn(s.win.Content(), "Print", "Nothing to print with: no printer or print service answers on this system.", nil)
			default:
				widgets.Warn(s.win.Content(), "Print", err.Error(), nil)
			}
		})
	})
}

// saveMessageAs writes the primary message, exactly as stored, to a .eml.
func (s *session) saveMessageAs() {
	m, ok := s.primary()
	if !ok {
		s.mark("No message")
		return
	}
	home, _ := os.UserHomeDir()
	widgets.ShowFileDialog(s.win.Content(), widgets.FileDialogOptions{
		Title:      "Save message as",
		Mode:       widgets.FileSave,
		Path:       home,
		Name:       mailprint.EMLFileName(m),
		OnNavigate: mailDirEntries,
		OnPick: func(path string) {
			if strings.TrimSpace(path) == "" {
				return
			}
			if filepath.Ext(path) == "" {
				path += ".eml"
			}
			id := m.ID
			s.async(func() (any, error) {
				raw, err := s.cli.Raw(id)
				if err != nil {
					return nil, err
				}
				return nil, os.WriteFile(path, raw, 0o600)
			}, func(_ any, err error) {
				if err != nil {
					widgets.Warn(s.win.Content(), "Save As", err.Error(), nil)
					return
				}
				s.mark("Saved " + path)
			})
		},
	})
}
