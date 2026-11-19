// Package mailprint is a message laid out on pages, as comms-mail prints
// it: its subject, its headers, a rule, then its text (an HTML message as
// text), kept as text in the PDF a printer gets, so a page printed to a
// file can be searched. Nothing is loaded: no remote image, no style, no
// browser. The layout is drawn in any Face: the window's print (mailui,
// through the system's print dialog) draws it in desktop-ui's faces; the
// terminal UI, which has no printer, and the web UI, whose browser prints
// a PDF, write it as a PDF in graphics-paint2d-glyphs' faces (WritePDF),
// so neither links desktop-ui (goframework R334). EMLFileName names a
// message saved as .eml.
package mailprint

import (
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/codemodify/comms-mail/mailcore"
	pdf "goframework.io/codecs-document-pdf"
	"goframework.io/codecs-font-opentype/woff"
	"goframework.io/graphics-fonts/goframeworkui"
	paint2d "goframework.io/graphics-paint2d"
	glyphs "goframework.io/graphics-paint2d-glyphs"
	pdfdraw "goframework.io/graphics-pdf"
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
	Font Face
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

// Face is a face at a size a printed message is drawn in: desktop-ui's
// (*style.Font) or graphics-paint2d-glyphs' (*glyphs.Face), which measure,
// wrap and draw alike; Draw's origin is the line's top left.
type Face interface {
	Advance(text string) float32
	Wrap(text string, width float32) []string
	Height() float32
	Draw(ctx *paint2d.Context, text string, origin paint2d.Point, tint paint2d.Color)
}

// Fonts are the faces a printed message is drawn in.
type Fonts struct{ Title, Head, Body Face }

// PDFFonts are WritePDF's faces: GoFramework UI Bold for the title,
// Regular for the headers and the text, at their sizes, without
// desktop-ui (the same faces desktop-ui draws the window's print in).
var PDFFonts = sync.OnceValues(func() (Fonts, error) {
	regular, err := woff.Decode(goframeworkui.RegularWOFF2())
	if err != nil {
		return Fonts{}, err
	}
	bold, err := woff.Decode(goframeworkui.BoldWOFF2())
	if err != nil {
		return Fonts{}, err
	}
	// One program a weight, so the PDF embeds one subset of each.
	title, err := glyphs.NewFace(bold, 0, TitleSize)
	if err != nil {
		return Fonts{}, err
	}
	head, err := glyphs.NewFace(regular, 0, HeadSize)
	if err != nil {
		return Fonts{}, err
	}
	body, err := glyphs.NewFace(regular, 0, BodySize)
	if err != nil {
		return Fonts{}, err
	}
	return Fonts{Title: title, Head: head, Body: body}, nil
})

// Lines are m's lines wrapped to width: the subject, the headers, a
// rule, then the text.
func Lines(m mailcore.Message, fonts Fonts, width float32) []Line {
	var out []Line
	wrap := func(text string, font Face, tint paint2d.Color, gap float32) {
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

// Paginate splits lines into pages of height; a line taller than a page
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

// Page is a page's size and the margins left round its column, in
// points; a landscape page is wider than high.
type Page struct{ Width, Height, Top, Bottom, Left, Right float64 }

// A4 is the page WritePDF writes: upright, margins of a quarter of an
// inch.
var A4 = Page{Width: 595.28, Height: 841.89, Top: 18, Bottom: 18, Left: 18, Right: 18}

// Column is the width and height of page's column, inside its margins.
func (thisRef Page) Column() (width, height float32) {
	return float32(thisRef.Width - thisRef.Left - thisRef.Right), float32(thisRef.Height - thisRef.Top - thisRef.Bottom)
}

// Layout is m laid out in fonts for page: each page's lines (Lines, then
// Paginate).
func Layout(m mailcore.Message, fonts Fonts, page Page) [][]Line {
	width, height := page.Column()
	return Paginate(Lines(m, fonts, width), height)
}

// DrawPage draws a page's lines into ctx, its device space the page's
// from its top left, in points.
func DrawPage(ctx *paint2d.Context, lines []Line, page Page) {
	width, _ := page.Column()
	ctx.Save()
	defer ctx.Restore()
	ctx.Translate(float32(page.Left), float32(page.Top))
	y := float32(0)
	for _, l := range lines {
		y += l.Gap
		if l.Rule {
			ctx.DrawLine(paint2d.Pt(0, y+0.5), paint2d.Pt(width, y+0.5), paint2d.StrokePaint(l.Tint, 0.75))
			y++
			continue
		}
		l.Font.Draw(ctx, l.Text, paint2d.Pt(0, y), l.Tint)
		y += l.Font.Height()
	}
}

// Title is the printed message's title: its subject, else "Message".
func Title(m mailcore.Message) string {
	if title := strings.TrimSpace(m.Subject); title != "" {
		return title
	}
	return "Message"
}

// WritePDF writes m laid out on A4 pages as a PDF, for a PDF viewer to
// print: the terminal's and the web page's Print, where there is no print
// dialog. Its text is kept as text, in subsets of PDFFonts' faces.
func WritePDF(w io.Writer, m mailcore.Message) error {
	fonts, err := PDFFonts()
	if err != nil {
		return err
	}
	writer := pdfdraw.NewWriter(w, pdf.WriterOptions{Info: pdf.DocumentInfo{Title: Title(m)}})
	for _, lines := range Layout(m, fonts, A4) {
		device := pdfdraw.NewWriterDevice(writer, A4.Width, A4.Height, pdfdraw.PageOptions{})
		DrawPage(paint2d.NewContextDevice(device), lines, A4)
		if err := device.Close(); err != nil {
			writer.Close()
			return err
		}
	}
	return writer.Close()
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
