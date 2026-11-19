package mailui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/codemodify/comms-mail/internal/mailprint"
	"github.com/codemodify/comms-mail/mailcore"
	printing "goframework.io/desktop-ui-print"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
)

// Print and Save As. Print goes through goframework's desktop-ui-print:
// the system's print dialog (the print portal on Linux, else CUPS; the
// Print dialog on Windows; the print panel on macOS), the message laid out
// as mailprint lays it out (shared with the terminal UI and the web UI),
// in the toolkit's faces. Save As writes the message exactly as stored, as
// .eml.

// printPattern named the pages an earlier comms-mail handed to the browser
// to print; newSession still removes those left behind, once old.
const printPattern = "comms-mail-print-*.html"

// printMessage prints the primary message through the system's print
// dialog.
func (s *session) printMessage() {
	s.withFull("Print", func(m mailcore.Message) {
		printing.Print(s.win, printJob(m, printing.A4), func(err error) {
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
	widgets.ShowFileDialog(s.win.Content(), widgets.FileDialogOptions{
		Title:      "Save message as",
		Mode:       widgets.FileSave,
		Path:       widgets.SaveFolder(),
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

// printFonts are the faces the window prints in: GoFramework UI Bold for
// the title, Regular for the headers and the text (with the fallback faces
// and shaping the window draws with).
func printFonts() mailprint.Fonts {
	return mailprint.Fonts{
		Title: style.BakeTitleFont(mailprint.TitleSize, paint2d.Black),
		Head:  style.BakeFont(mailprint.HeadSize, paint2d.Black),
		Body:  style.BakeFont(mailprint.BodySize, paint2d.Black),
	}
}

// printPage is a page setup's page.
func printPage(setup platform.PageSetup) mailprint.Page {
	return mailprint.Page{Width: setup.Width, Height: setup.Height, Top: setup.Top, Bottom: setup.Bottom, Left: setup.Left, Right: setup.Right}
}

// printJob is the job Print hands desktop-ui-print: m laid out for the
// page setup the dialog chose (Paginate), the dialog told how many pages
// it has on start (the setup it starts from) as an estimate.
func printJob(m mailcore.Message, start platform.PageSetup) printing.Job {
	fonts := printFonts()
	// The pages as laid out for the setup Paginate was given last; Draw
	// lays them out again for another (a job written twice at once).
	var mu sync.Mutex
	var laidFor platform.PageSetup
	var laid [][]mailprint.Line
	pagesFor := func(setup platform.PageSetup) [][]mailprint.Line {
		mu.Lock()
		defer mu.Unlock()
		if laid == nil || laidFor != setup {
			laidFor, laid = setup, mailprint.Layout(m, fonts, printPage(setup))
		}
		return laid
	}
	return printing.Job{
		Title:    mailprint.Title(m),
		Setup:    start,
		Pages:    len(mailprint.Layout(m, fonts, printPage(start))),
		Paginate: func(setup platform.PageSetup) int { return len(pagesFor(setup)) },
		Draw: func(page int, ctx *paint2d.Context, setup platform.PageSetup) error {
			pages := pagesFor(setup)
			if page >= 0 && page < len(pages) {
				mailprint.DrawPage(ctx, pages[page], printPage(setup))
			}
			return nil
		},
	}
}
