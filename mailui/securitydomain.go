package mailui

import (
	"github.com/codemodify/comms-mail/internal/secwords"
	"github.com/codemodify/comms-mail/mailcore"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// The Security tab's say on what the sender's domain publishes about its
// mail (mailcore.DomainReport) — looked up in DNS only when asked, as the
// resolver sees which domain is looked up; an answer is kept an hour, and
// shows for every message from that domain meanwhile.

// secSectionDomain is the tab's section on the sender's domain.
const secSectionDomain = secwords.SectionDomain

// domainRows are the section: what it is, the button to look it up — or
// what was found.
func domainRows(dom string, d *mailcore.DomainReport, looking bool, lookup func(string)) []widget.Component {
	if dom == "" {
		return lineRows(secwords.Domain(dom, d))
	}
	var rows []widget.Component
	if lookup != nil {
		btn := newButton(secwords.LookUpWords(dom, d, false), func() { lookup(dom) })
		btn.Icon = style.IconSearch
		btn.SetEnabled(!looking)
		if looking {
			btn.Text = secwords.LookUpWords(dom, d, true)
		}
		rows = append(rows, widgets.NewRow(btn))
	}
	return append(rows, lineRows(secwords.Domain(dom, d))...)
}

// lookUpDomain looks domain up, and shows what it publishes in the
// Security tab of the message showing, if it is still from there.
func (r *reader) lookUpDomain(domain string) {
	v := r.secView
	v.looking = true
	v.show(r.msg)
	gen := r.gen
	r.s.async(func() (any, error) { return r.s.cli.CheckDomain(domain) }, func(res any, err error) {
		if gen != r.gen {
			return
		}
		v.looking = false
		if err == nil && v.report != nil && fromDomain(r.msg) == domain {
			d := res.(mailcore.DomainReport)
			v.report.Domain = &d
			v.jump = secSectionDomain
		}
		v.show(r.msg)
	})
}
