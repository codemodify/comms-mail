package mailui

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/codemodify/comms-mail/mailcore"
	printing "goframework.io/desktop-ui-print"
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/graphics-paint2d"
)

// Print and Save As. Print goes through goframework's desktop-ui-print:
// the system's print dialog (the print portal on Linux, else CUPS; the
// Print dialog on Windows; the print panel on macOS), the message drawn as
// pages of text — its subject, its headers, then its text (an HTML message
// as text) — kept as text in the PDF the printer gets, so a page printed
// to a file can be searched. Nothing is loaded: no remote image, no style,
// no browser. Save As writes the message exactly as stored, as .eml.

// printPattern named the pages an earlier comms-mail handed to the browser
// to print; newSession still removes those left behind, once old.
const printPattern = "comms-mail-print-*.html"

// The sizes of the printed message, in points.
const (
	printTitleSize = 14
	printHeadSize  = 9.5
	printBodySize  = 10.5
	printGap       = 6 // between the headers and the text
)

// printLine is one line of a printed message.
type printLine struct {
	text string
	font *style.Font
	tint paint2d.Color
	rule bool    // a rule across the column, in place of text
	gap  float32 // room above the line
}

// height is the room the line takes on the page.
func (l printLine) height() float32 {
	if l.rule {
		return l.gap + 1
	}
	return l.gap + l.font.Height()
}

// printFonts are the faces a printed message is drawn in.
type printFonts struct{ title, head, body *style.Font }

func bakePrintFonts() printFonts {
	return printFonts{
		title: style.BakeTitleFont(printTitleSize, paint2d.Black),
		head:  style.BakeFont(printHeadSize, paint2d.Black),
		body:  style.BakeFont(printBodySize, paint2d.Black),
	}
}

// printLines are m's lines wrapped to width: the subject, the headers, a
// rule, then the text.
func printLines(m mailcore.Message, fonts printFonts, width float32) []printLine {
	var out []printLine
	wrap := func(text string, font *style.Font, tint paint2d.Color, gap float32) {
		for i, line := range font.Wrap(text, width) {
			l := printLine{text: line, font: font, tint: tint}
			if i == 0 {
				l.gap = gap
			}
			out = append(out, l)
		}
	}
	if subject := strings.TrimSpace(m.Subject); subject != "" {
		wrap(subject, fonts.title, paint2d.Black, 0)
	}
	headGray := paint2d.Gray(0.25)
	rows := [][2]string{{"From", m.From}, {"To", m.To}, {"Cc", m.Cc}}
	if !m.Date.IsZero() {
		rows = append(rows, [2]string{"Date", m.Date.Format("Monday, 2 January 2006 15:04 MST")})
	}
	if len(m.Attachments) > 0 {
		rows = append(rows, [2]string{"Attachments", strings.Join(m.Attachments, ", ")})
	}
	for i, row := range rows {
		if v := strings.TrimSpace(row[1]); v != "" {
			gap := float32(0)
			if i == 0 && len(out) > 0 {
				gap = printGap / 2
			}
			wrap(row[0]+":  "+v, fonts.head, headGray, gap)
		}
	}
	out = append(out, printLine{rule: true, gap: printGap, tint: paint2d.Gray(0.6)})
	body := strings.ReplaceAll(mailcore.DisplayBody(m), "\r\n", "\n")
	for i, para := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		gap := float32(0)
		if i == 0 {
			gap = printGap
		}
		para = strings.ReplaceAll(para, "\t", "    ")
		if strings.TrimSpace(para) == "" {
			out = append(out, printLine{text: "", font: fonts.body, tint: paint2d.Black, gap: gap})
			continue
		}
		wrap(para, fonts.body, paint2d.Black, gap)
	}
	return out
}

// paginate splits lines into pages of height; a line taller than a page
// gets a page of its own.
func paginate(lines []printLine, height float32) [][]printLine {
	var pages [][]printLine
	var page []printLine
	used := float32(0)
	for _, l := range lines {
		h := l.height()
		if len(page) > 0 && used+h > height {
			pages = append(pages, page)
			page, used = nil, 0
			l.gap, h = 0, l.height()-l.gap // a page starts with no room above
		}
		page = append(page, l)
		used += h
	}
	if len(page) > 0 {
		pages = append(pages, page)
	}
	return pages
}

// messagePrintJob is the job Print hands desktop-ui-print: m laid out
// for the page setup the dialog chose (Paginate), the dialog told how
// many pages it has on start (the setup it starts from) as an estimate.
func messagePrintJob(m mailcore.Message, start platform.PageSetup) printing.Job {
	fonts := bakePrintFonts()
	layout := func(setup platform.PageSetup) [][]printLine {
		width := float32(setup.Width - setup.Left - setup.Right)
		height := float32(setup.Height - setup.Top - setup.Bottom)
		return paginate(printLines(m, fonts, width), height)
	}
	title := strings.TrimSpace(m.Subject)
	if title == "" {
		title = "Message"
	}
	// The pages as laid out for the setup Paginate was given last; Draw
	// lays them out again for another (a job written twice at once).
	var mu sync.Mutex
	var laidFor platform.PageSetup
	var laid [][]printLine
	pagesFor := func(setup platform.PageSetup) [][]printLine {
		mu.Lock()
		defer mu.Unlock()
		if laid == nil || laidFor != setup {
			laidFor, laid = setup, layout(setup)
		}
		return laid
	}
	return printing.Job{
		Title:    title,
		Setup:    start,
		Pages:    len(layout(start)),
		Paginate: func(setup platform.PageSetup) int { return len(pagesFor(setup)) },
		Draw: func(page int, ctx *paint2d.Context, setup platform.PageSetup) error {
			pages := pagesFor(setup)
			if page < 0 || page >= len(pages) {
				return nil
			}
			width := float32(setup.Width - setup.Left - setup.Right)
			ctx.Save()
			defer ctx.Restore()
			ctx.Translate(float32(setup.Left), float32(setup.Top))
			y := float32(0)
			for _, l := range pages[page] {
				y += l.gap
				if l.rule {
					ctx.DrawLine(paint2d.Pt(0, y+0.5), paint2d.Pt(width, y+0.5), paint2d.StrokePaint(l.tint, 0.75))
					y++
					continue
				}
				l.font.Draw(ctx, l.text, paint2d.Pt(0, y), l.tint)
				y += l.font.Height()
			}
			return nil
		},
	}
}

// printMessage prints the primary message through the system's print
// dialog.
func (s *session) printMessage() {
	s.withFull("Print", func(m mailcore.Message) {
		printing.Print(s.win, messagePrintJob(m, printing.A4), func(err error) {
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
		Name:       emlFileName(m),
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

var unsafeFileChars = regexp.MustCompile(`[/\\:*?"<>|\x00-\x1f]+`)

// emlFileName is a file name for m: its subject, made safe, and .eml.
func emlFileName(m mailcore.Message) string {
	name := strings.Join(strings.Fields(unsafeFileChars.ReplaceAllString(m.Subject, " ")), " ")
	name = strings.Trim(name, ". ")
	if r := []rune(name); len(r) > 80 {
		name = strings.TrimSpace(string(r[:80]))
	}
	if name == "" {
		name = "message"
	}
	return name + ".eml"
}
