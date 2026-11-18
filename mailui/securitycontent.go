package mailui

import (
	"github.com/codemodify/comms-mail/internal/secwords"
	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// The Security tab's say on what a message's content does
// (mailcore.ContentReport): its links, the images that report it was
// opened and what else its HTML would load, its forms, its attachments,
// and its other headers. An encrypted message's are checked here, on what
// was decrypted, which never leaves the window.

// The tab's content sections.
const (
	secSectionLinks   = secwords.SectionLinks
	secSectionRemote  = secwords.SectionRemote
	secSectionAttach  = secwords.SectionAttach
	secSectionHeaders = secwords.SectionHeaders
)

// contentOf is what to say of m's content: the report's, or — once an
// encrypted message is opened — what was decrypted, with the outer
// message's headers.
func contentOf(m mailcore.Message, r *mailcore.SecurityReport, sec *mailcore.MessageSecurity) (mailcore.ContentReport, bool) {
	return secwords.ContentOf(m, r, sec)
}

// quoted is a link's text, shortened, in quotes; "a link" with none.
func quoted(s string) string { return secwords.Quoted(s) }

// linkLine is one link worth a word — and more like it — in words, with
// its mark.
func linkLine(l mailcore.LinkIssue, more int) (style.ToolIcon, string) {
	line := secwords.LinkLine(l, more)
	return markIcon(line.Mark), line.Text
}

// linkRows are the Links section.
func linkRows(c mailcore.ContentReport) []widget.Component {
	return lineRows(secwords.Links(c))
}

// maxLinkLines is as many kinds of link as the Links section says one by
// one.
const maxLinkLines = secwords.MaxLinkLines

// remoteRows are the Images and what it would load section, and its
// forms.
func remoteRows(c mailcore.ContentReport) []widget.Component {
	return lineRows(secwords.Remote(c))
}

// attachRows are the Attachments section; none for a message with none.
func attachRows(m mailcore.Message, c mailcore.ContentReport) []widget.Component {
	return lineRows(secwords.Attach(m, c))
}

// realEnding is an attachment's ending as it really is: the last after
// its right-to-left letters are taken out.
func realEnding(name string) string { return secwords.RealEnding(name) }

// headerRows are the Other headers section; none when they say nothing.
func headerRows(m mailcore.Message, c mailcore.ContentReport) []widget.Component {
	return lineRows(secwords.Headers(m, c))
}

// contentChips are the chips for the content: risky links, tracking
// images, a form, risky attachments.
func contentChips(c mailcore.ContentReport, add func(secTone, style.ToolIcon, string, string)) {
	secwords.ContentChips(c, func(t secwords.Tone, m secwords.Mark, text, section string) {
		add(secTone(t), markIcon(m), text, section)
	})
}
