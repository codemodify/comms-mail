package mailui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-mail/internal/mailprint"
	"github.com/codemodify/comms-mail/mailcore"
	pdf "goframework.io/codecs-document-pdf"
	printing "goframework.io/desktop-ui-print"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
)

func printTestMessage(paragraphs int) mailcore.Message {
	var body strings.Builder
	for i := 0; i < paragraphs; i++ {
		body.WriteString("Paragraph of the weekly letter, long enough to wrap across the column more than once, so the layout has to break it.\n\n")
	}
	return mailcore.Message{
		From: "News <n@example.com>", To: "ada@example.com", Subject: "Weekly <b>&</b>",
		Date:        time.Date(2026, 9, 10, 8, 0, 0, 0, time.UTC),
		Body:        body.String(),
		Attachments: []string{"a.pdf"},
	}
}

// The message is laid out as its subject, its headers, a rule, then its
// text, every line within the column; a long one runs to several pages,
// each within the page's height.
func TestPrintLayout(t *testing.T) {
	if err := style.LoadEmbeddedFonts(); err != nil {
		t.Skip(err)
	}
	fonts := mailprint.BakeFonts()
	setup := printing.A4
	width := float32(setup.Width - setup.Left - setup.Right)
	height := float32(setup.Height - setup.Top - setup.Bottom)
	lines := mailprint.Lines(printTestMessage(3), fonts, width)
	var texts []string
	rules := 0
	for _, l := range lines {
		if l.Rule {
			rules++
			continue
		}
		if w := l.Font.Advance(l.Text); w > width+0.5 {
			t.Fatalf("line %q is %.1f wide, the column %.1f", l.Text, w, width)
		}
		texts = append(texts, l.Text)
	}
	all := strings.Join(texts, "\n")
	for _, want := range []string{"Weekly <b>&</b>", "From:  News <n@example.com>", "To:  ada@example.com", "Attachments:  a.pdf", "Date:  Thursday, 10 September 2026 08:00 UTC", "Paragraph of the weekly letter"} {
		if !strings.Contains(all, want) {
			t.Fatalf("the printed lines lack %q:\n%s", want, all)
		}
	}
	if rules != 1 {
		t.Fatalf("%d rules", rules)
	}
	if pages := mailprint.Paginate(lines, height); len(pages) != 1 {
		t.Fatalf("a short message on %d pages", len(pages))
	}

	long := mailprint.Lines(printTestMessage(80), fonts, width)
	pages := mailprint.Paginate(long, height)
	if len(pages) < 2 {
		t.Fatalf("a long message on %d page", len(pages))
	}
	n := 0
	for i, page := range pages {
		used := float32(0)
		for j, l := range page {
			if j == 0 && l.Gap != 0 {
				t.Fatalf("page %d starts with room above", i)
			}
			used += l.Height()
		}
		if used > height+0.5 {
			t.Fatalf("page %d holds %.1f of %.1f", i, used, height)
		}
		n += len(page)
	}
	if n != len(long) {
		t.Fatalf("%d lines on the pages of %d", n, len(long))
	}
}

// The job desktop-ui-print gets draws the message as text: a PDF of it
// reads back the subject, the headers and the text, on every page; the
// dialog is told the pages on A4 (where it starts) as an estimate, and the
// message is laid out again for the paper chosen (Paginate, R74): as
// many pages as Letter, or A4 turned, gives it, every one drawn.
func TestPrintJobWritesTheMessage(t *testing.T) {
	if err := style.LoadEmbeddedFonts(); err != nil {
		t.Skip(err)
	}
	m := printTestMessage(80)
	job := mailprint.Job(m, printing.A4)
	if job.Pages < 2 || job.Title != m.Subject || job.Paginate == nil {
		t.Fatalf("job of %d pages, title %q", job.Pages, job.Title)
	}
	fonts := mailprint.BakeFonts()
	turned := printing.A4
	turned.Width, turned.Height, turned.Landscape = turned.Height, turned.Width, true
	counts := map[string]int{}
	for _, paper := range []struct {
		name  string
		setup platform.PageSetup
	}{{"A4", printing.A4}, {"Letter", printing.Letter}, {"A4 turned", turned}} {
		setup := paper.setup
		want := len(mailprint.Paginate(mailprint.Lines(m, fonts, float32(setup.Width-setup.Left-setup.Right)), float32(setup.Height-setup.Top-setup.Bottom)))
		if got := job.Paginate(setup); got != want {
			t.Fatalf("%s: paginated to %d pages, laid out %d", paper.name, got, want)
		}
		counts[paper.name] = want
		var out bytes.Buffer
		if err := printing.WritePDF(&out, job, setup); err != nil {
			t.Fatalf("%s: %v", paper.name, err)
		}
		document, err := pdf.Open(bytes.NewReader(out.Bytes()), int64(out.Len()), pdf.Options{})
		if err != nil {
			t.Fatalf("%s: %v", paper.name, err)
		}
		if document.NumPages() != want {
			t.Fatalf("%s: %d pages written, %d laid out", paper.name, document.NumPages(), want)
		}
		first, err := document.Page(0)
		if err != nil {
			t.Fatal(err)
		}
		text, err := first.Text()
		if err != nil {
			t.Fatal(err)
		}
		// The PDF's text comes back with a space wherever glyphs stand apart.
		got := strings.ReplaceAll(text.String(), " ", "")
		for _, want := range []string{"Weekly<b>&</b>", "From:News<n@example.com>", "Attachments:a.pdf", "Paragraphoftheweeklyletter"} {
			if !strings.Contains(got, want) {
				t.Fatalf("%s: page 1 lacks %q: %q", paper.name, want, got)
			}
		}
		last, err := document.Page(want - 1)
		if err != nil {
			t.Fatalf("%s: no page %d: %v", paper.name, want, err)
		}
		if text, _ := last.Text(); !strings.Contains(strings.ReplaceAll(text.String(), " ", ""), "Paragraph") {
			t.Fatalf("%s: the last page is empty", paper.name)
		}
	}
	// The estimate is A4's; each paper's count is its own layout's (checked
	// above), and they differ. Whether A4 turned takes more pages than A4
	// depends on the face (a paragraph that wraps to two lines upright may
	// take one turned): not checked (R196's last line, 2026-11-15).
	if counts["A4"] != job.Pages || counts["A4"] == counts["Letter"] && counts["A4"] == counts["A4 turned"] {
		t.Fatalf("pages %v, the estimate %d", counts, job.Pages)
	}
}

func TestEMLFileName(t *testing.T) {
	for subj, want := range map[string]string{
		"Re: Invoice 3/2026 <final>": "Re Invoice 3 2026 final.eml",
		"":                           "message.eml",
		"...":                        "message.eml",
	} {
		if got := mailprint.EMLFileName(mailcore.Message{Subject: subj}); got != want {
			t.Fatalf("%q → %q want %q", subj, got, want)
		}
	}
}
