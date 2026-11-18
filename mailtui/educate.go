package mailtui

import (
	"fmt"
	"strings"

	"github.com/codemodify/comms-mail/internal/educate"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// educatePage is Settings › Security › Educate in words: the window's
// ticks (what YOU do to the message, TLS or not, what the domains
// publish), what goes wrong with what the road leaves out, its eight steps
// with their standards and points, and email's ports — internal/educate's,
// as the window's picture says them.
func educatePage() ui.Widget {
	l := educate.FirstLesson
	text := widgets.NewLabel("")
	text.SetWrap(true)
	draw := func() { text.SetText(educateText(l)) }
	tick := func(title string, on *bool) *widgets.Checkbox {
		return widgets.NewCheckbox(title, *on, func(v bool) { *on = v; draw() })
	}
	ticks := ui.Row(tick("Signed", &l.Signed), tick("Encrypted", &l.Encrypted), tick("TLS", &l.TLS), tick("MTA-STS", &l.MTASTS), tick("DANE", &l.DANE))
	domains := ui.Row(tick("MX", &l.MX), tick("SPF", &l.SPF), tick("DKIM", &l.DKIM), tick("DMARC", &l.DMARC))
	draw()
	return widgets.NewScrollView(ui.Column(ticks, domains, text))
}

// educateText is a lesson's road in words.
func educateText(l educate.Lesson) string {
	var b strings.Builder
	b.WriteString("What goes wrong\n")
	ps := educate.Problems(l)
	if len(ps) == 0 {
		b.WriteString("  ✓ Nothing on the way reads or changes it\n    Look-alikes still get through: step 8 says what catches them\n")
	}
	for _, p := range ps {
		b.WriteString("  ! " + p.Text + "\n")
		for _, s := range p.Sub {
			b.WriteString("      " + s + "\n")
		}
	}
	for i, st := range educate.Steps(l) {
		fmt.Fprintf(&b, "\n%d. %s\n", i+1, st.Title)
		if len(st.Tags) > 0 {
			var groups []string
			for _, g := range st.Tags {
				groups = append(groups, strings.Join(g, " or "))
			}
			b.WriteString("   " + strings.Join(groups, "  ·  ") + "\n")
		}
		for _, p := range st.Points {
			b.WriteString("   • " + p.Text + "\n")
			for _, s := range p.Sub {
				b.WriteString("       – " + s + "\n")
			}
		}
	}
	b.WriteString("\nPorts, then and now\n")
	for _, p := range educate.Ports {
		b.WriteString("  " + p.Tag + "\n")
		for _, s := range p.Says {
			b.WriteString("      " + s + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
