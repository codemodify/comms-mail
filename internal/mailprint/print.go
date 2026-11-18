// Package mailprint is a message laid out on pages, as comms-mail prints
// it: its subject, its headers, a rule, then its text (an HTML message as
// text), kept as text in the PDF a printer gets, so a page printed to a
// file can be searched. Nothing is loaded: no remote image, no style, no
// browser. The window hands Job to the system's print dialog; the terminal
// UI, which has no printer, and the web UI, whose browser prints a PDF,
// write it as a PDF (WritePDF). EMLFileName names a message saved as .eml.
package mailprint

import (
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/codemodify/comms-mail/mailcore"
	printing "goframework.io/desktop-ui-print"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
)

// The sizes of the printed message, in points.
const (
	TitleSize = 14
	HeadSize  = 9.5
	BodySize  = 10.5
	Gap       = 6 // between the headers and the text
)

// Line is one line of a printed message.
type Line struct {
	Text string
	Font *style.Font
	Tint paint2d.Color
	Rule bool    // a rule across the column, in place of text
	Gap  float32 // room above the line
}

// Height is the room the line takes on the page.
func (l Line) Height() float32 {
	if l.Rule {
		return l.Gap + 1
	}
	return l.Gap + l.Font.Height()
}

// Fonts are the faces a printed message is drawn in.
type Fonts struct{ Title, Head, Body *style.Font }

func BakeFonts() Fonts {
	return Fonts{
		Title: style.BakeTitleFont(TitleSize, paint2d.Black),
		Head:  style.BakeFont(HeadSize, paint2d.Black),
		Body:  style.BakeFont(BodySize, paint2d.Black),
	}
}

// Lines are m's lines wrapped to width: the subject, the headers, a
// rule, then the text.
func Lines(m mailcore.Message, fonts Fonts, width float32) []Line {
	var out []Line
	wrap := func(text string, font *style.Font, tint paint2d.Color, gap float32) {
		for i, line := range font.Wrap(text, width) {
			l := Line{Text: line, Font: font, Tint: tint}
			if i == 0 {
				l.Gap = gap
			}
			out = append(out, l)
		}
	}
	if subject := strings.TrimSpace(m.Subject); subject != "" {
		wrap(subject, fonts.Title, paint2d.Black, 0)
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
				gap = Gap / 2
			}
			wrap(row[0]+":  "+v, fonts.Head, headGray, gap)
		}
	}
	out = append(out, Line{Rule: true, Gap: Gap, Tint: paint2d.Gray(0.6)})
	body := strings.ReplaceAll(mailcore.DisplayBody(m), "\r\n", "\n")
	for i, para := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		gap := float32(0)
		if i == 0 {
			gap = Gap
		}
		para = strings.ReplaceAll(para, "\t", "    ")
		if strings.TrimSpace(para) == "" {
			out = append(out, Line{Text: "", Font: fonts.Body, Tint: paint2d.Black, Gap: gap})
			continue
		}
		wrap(para, fonts.Body, paint2d.Black, gap)
	}
	return out
}

// paginate splits lines into pages of height; a line taller than a page
// gets a page of its own.
func Paginate(lines []Line, height float32) [][]Line {
	var pages [][]Line
	var page []Line
	used := float32(0)
	for _, l := range lines {
		h := l.Height()
		if len(page) > 0 && used+h > height {
			pages = append(pages, page)
			page, used = nil, 0
			l.Gap, h = 0, l.Height()-l.Gap // a page starts with no room above
		}
		page = append(page, l)
		used += h
	}
	if len(page) > 0 {
		pages = append(pages, page)
	}
	return pages
}

// Job is the job Print hands desktop-ui-print: m laid out
// for the page setup the dialog chose (Paginate), the dialog told how
// many pages it has on start (the setup it starts from) as an estimate.
func Job(m mailcore.Message, start platform.PageSetup) printing.Job {
	fonts := BakeFonts()
	layout := func(setup platform.PageSetup) [][]Line {
		width := float32(setup.Width - setup.Left - setup.Right)
		height := float32(setup.Height - setup.Top - setup.Bottom)
		return Paginate(Lines(m, fonts, width), height)
	}
	title := strings.TrimSpace(m.Subject)
	if title == "" {
		title = "Message"
	}
	// The pages as laid out for the setup Paginate was given last; Draw
	// lays them out again for another (a job written twice at once).
	var mu sync.Mutex
	var laidFor platform.PageSetup
	var laid [][]Line
	pagesFor := func(setup platform.PageSetup) [][]Line {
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
				y += l.Gap
				if l.Rule {
					ctx.DrawLine(paint2d.Pt(0, y+0.5), paint2d.Pt(width, y+0.5), paint2d.StrokePaint(l.Tint, 0.75))
					y++
					continue
				}
				l.Font.Draw(ctx, l.Text, paint2d.Pt(0, y), l.Tint)
				y += l.Font.Height()
			}
			return nil
		},
	}
}

// WritePDF writes m laid out on A4 pages as a PDF, for a PDF viewer to
// print: the window's Print, where there is no print dialog.
func WritePDF(w io.Writer, m mailcore.Message) error {
	return printing.WritePDF(w, Job(m, printing.A4), printing.A4)
}

var unsafeFileChars = regexp.MustCompile(`[/\\:*?"<>|\x00-\x1f]+`)

// EMLFileName is a file name for m: its subject, made safe, and .eml.
func EMLFileName(m mailcore.Message) string {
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
