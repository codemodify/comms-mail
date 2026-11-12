package mailtui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/terminal-ui"
	text "goframework.io/terminal-ui-text"
	widgets "goframework.io/terminal-ui-widgets"
)

// writer is Write: From (an identity), To, Cc, Bcc, Subject, the text,
// and the files attached. Ctrl+S sends, Ctrl+P keeps it as a draft (mutt's
// postpone), Ctrl+O attaches, Ctrl+R takes an attachment off, Ctrl+L
// completes an address from the address book, Escape closes (asking
// first when something is written).
type writer struct {
	u    *UI
	root *ui.Flex

	from                     *widgets.Button
	to, cc, bcc, subject     *widgets.Input
	body                     *text.TextArea
	attached, heading, hints *widgets.Label

	idents    []mailcore.Identity
	ident     int // the identity sending, in idents; -1 for none
	files     []mailcore.AttachedFile
	draft     mailcore.MessageID // the draft this replaces, "" when none
	forwardOf mailcore.MessageID
	base      mailcore.Message // what it started from: threading headers
	saved     string           // the text when last saved or opened, to tell a change
	sending   bool
}

func newWriter(u *UI) *writer {
	w := &writer{u: u}
	w.heading = widgets.NewLabel("Write")
	w.from = widgets.NewButton("", w.chooseFrom)
	w.from.SetFlat(true)
	field := func(placeholder string) *widgets.Input {
		in := widgets.NewInput(placeholder)
		in.SetWidth(ui.Fill(1))
		return in
	}
	w.to = field("name@example.org, …")
	w.cc = field("")
	w.bcc = field("")
	w.subject = field("")
	w.body = text.NewTextArea("Write your message…")
	w.body.SetRows(8, 1000)
	w.body.SetHeight(ui.Fill(1))
	w.body.SetBorder(true, "")
	w.attached = widgets.NewLabel("")
	w.attached.SetWrap(true)
	w.attached.SetHidden(true)
	w.hints = widgets.NewLabel("Ctrl+S send · Ctrl+P keep as a draft · Ctrl+O attach · Ctrl+R take off · Ctrl+L address book · Escape close")
	w.hints.SetTone(widgets.ToneMuted)
	row := func(name string, widget ui.Widget) ui.Widget {
		label := widgets.NewLabel(name)
		label.SetWidth(ui.Cells(9))
		r := ui.Row(label, widget)
		return r
	}
	w.root = ui.Column(w.heading, row("From", w.from), row("To", w.to), row("Cc", w.cc), row("Bcc", w.bcc),
		row("Subject", w.subject), w.attached, w.body, w.hints)
	w.root.SetHeight(ui.Fill(1))
	w.root.SetName("write")
	for _, command := range []ui.Command{
		{Name: "write.send", Title: "Send", Keys: []string{"ctrl+s"}, Run: w.send},
		{Name: "write.draft", Title: "Keep as a draft", Keys: []string{"ctrl+p"}, Run: func() { w.saveDraft(nil) }},
		{Name: "write.attach", Title: "Attach files", Keys: []string{"ctrl+o"}, Run: w.attach},
		{Name: "write.detach", Title: "Take an attachment off", Keys: []string{"ctrl+r"}, Run: w.detach},
		{Name: "write.lookup", Title: "Address book", Keys: []string{"ctrl+l"}, Run: w.lookup},
		{Name: "write.close", Title: "Close", Keys: []string{"escape"}, Run: w.close},
		{Name: "mail.help", Title: "Keys and commands", Keys: []string{"f1"}, Run: u.showHelp},
	} {
		w.root.AddCommand(command)
	}
	return w
}

// open starts a message: empty, or as Prepare started one of kind (a
// reply, a reply to all, a forward of forwardOf).
func (w *writer) open(m mailcore.Message, forwardOf mailcore.MessageID, kind string) {
	w.reset(m)
	w.forwardOf = forwardOf
	switch kind {
	case mailcore.PrepareForward:
		w.heading.SetText("Write · Forward")
	case mailcore.PrepareReply:
		w.heading.SetText("Write · Reply")
	case mailcore.PrepareReplyAll:
		w.heading.SetText("Write · Reply to all")
	default:
		w.heading.SetText("Write")
	}
	w.show()
	if w.to.Text() == "" {
		w.to.Focus()
	} else {
		w.body.Focus()
	}
}

// openDraft goes on with a draft: sending or saving replaces it.
func (w *writer) openDraft(d mailcore.Message) {
	w.reset(d)
	w.draft = d.ID
	w.heading.SetText("Write · Draft")
	w.show()
	w.body.Focus()
}

func (w *writer) reset(m mailcore.Message) {
	u := w.u
	w.base, w.files, w.draft, w.forwardOf, w.sending = m, nil, "", "", false
	w.idents, _ = u.cli.Identities("")
	w.ident = -1
	for i, id := range w.idents {
		if id.ID == m.IdentityID && m.IdentityID != "" {
			w.ident = i
		}
	}
	if w.ident < 0 && m.From != "" {
		for i, id := range w.idents {
			if strings.EqualFold(id.Address, mailcore.FirstAddr(m.From)) || strings.Contains(strings.ToLower(m.From), strings.ToLower(id.Address)) {
				w.ident = i
				break
			}
		}
	}
	if w.ident < 0 && len(w.idents) > 0 {
		w.ident = 0
		for i, id := range w.idents {
			if id.Default && (u.folder.AccountID == "" || id.AccountID == u.folder.AccountID) {
				w.ident = i
				break
			}
		}
		for i, id := range w.idents {
			if id.AccountID == u.folder.AccountID {
				w.ident = i
				break
			}
		}
	}
	w.drawFrom()
	w.to.SetText(m.To)
	w.cc.SetText(m.Cc)
	w.bcc.SetText(m.Bcc)
	w.subject.SetText(m.Subject)
	body := m.Body
	if m.ID == "" && m.Body == "" && w.ident >= 0 {
		body = mailcore.SignatureBlock(w.idents[w.ident].Signature)
	}
	w.body.SetText(body)
	w.drawAttached()
	w.saved = w.snapshot()
}

func (w *writer) show() {
	w.u.show(w.root)
}

func (w *writer) drawFrom() {
	if w.ident < 0 {
		w.from.SetTitle("(no identity: add an account with A)")
		return
	}
	title := w.idents[w.ident].DisplayFrom()
	if len(w.idents) > 1 {
		title += "  ▾"
	}
	w.from.SetTitle(title)
}

// chooseFrom picks the identity to send as.
func (w *writer) chooseFrom() {
	if len(w.idents) < 2 {
		return
	}
	var items []widgets.MenuItem
	for i, id := range w.idents {
		i := i
		items = append(items, widgets.MenuItem{Title: id.DisplayFrom(), Run: func() {
			w.ident = i
			w.drawFrom()
		}})
	}
	widgets.ShowMenu(w.u.app, items, ui.Below(w.from))
}

// snapshot is what is written, to tell a change.
func (w *writer) snapshot() string {
	return strings.Join([]string{w.to.Text(), w.cc.Text(), w.bcc.Text(), w.subject.Text(), w.body.Text(), fmt.Sprint(len(w.files))}, "\x00")
}

// message is what is written, as a message.
func (w *writer) message() (mailcore.Message, string, string) {
	m := mailcore.Message{
		To: strings.TrimSpace(w.to.Text()), Cc: strings.TrimSpace(w.cc.Text()), Bcc: strings.TrimSpace(w.bcc.Text()),
		Subject: strings.TrimSpace(w.subject.Text()), Body: w.body.Text(),
		InReplyTo: w.base.InReplyTo, References: w.base.References,
		// the signature is in the text, where it was seen and edited
		SignatureInBody: true,
	}
	account, identity := w.u.folder.AccountID, ""
	if w.ident >= 0 {
		id := w.idents[w.ident]
		m.From, m.IdentityID = id.DisplayFrom(), id.ID
		account, identity = id.AccountID, id.ID
	}
	if account == "" && len(w.u.accounts) > 0 {
		account = w.u.accounts[0].ID
	}
	m.AccountID = account
	return m, account, identity
}

func (w *writer) send() {
	u := w.u
	if w.sending {
		return
	}
	m, account, identity := w.message()
	if m.To == "" && m.Cc == "" && m.Bcc == "" {
		u.say("Who is it to? To is empty")
		u.app.Bell()
		w.to.Focus()
		return
	}
	if account == "" {
		u.say("No account to send from: A adds one")
		u.app.Bell()
		return
	}
	send := func() {
		w.sending = true
		u.say("Sending…")
		files, draft, forwardOf := append([]mailcore.AttachedFile(nil), w.files...), w.draft, w.forwardOf
		u.async(func() (any, error) {
			return u.cli.SendForward(account, identity, m, draft, files, forwardOf)
		}, func(_ any, err error) {
			w.sending = false
			var queued *mailcore.QueuedError
			switch {
			case errors.As(err, &queued):
				u.say("Not sent now, kept in the Outbox: " + queued.Reason)
			case err != nil:
				u.fail("Send", err)
				return
			default:
				u.say("Sent")
			}
			w.saved = w.snapshot()
			u.showIndex()
			u.reloadAll()
		})
	}
	if m.Subject == "" {
		widgets.Confirm(u.app, "No subject", "Send it without a subject?", []string{"Send", "Write one"}, func(i int) {
			if i == 0 {
				send()
			} else {
				w.subject.Focus()
			}
		})
		return
	}
	send()
}

// saveDraft keeps what is written in Drafts; then runs after.
func (w *writer) saveDraft(after func()) {
	u := w.u
	m, account, _ := w.message()
	if account == "" {
		u.say("No account to keep drafts in: A adds one")
		return
	}
	draft := w.draft
	u.async(func() (any, error) { return u.cli.SaveDraft(account, m, draft) }, func(v any, err error) {
		if err != nil {
			u.fail("Draft", err)
			return
		}
		w.draft = v.(mailcore.MessageID)
		w.saved = w.snapshot()
		if len(w.files) > 0 {
			u.say("Kept in Drafts (attachments are kept only when it is sent)")
		} else {
			u.say("Kept in Drafts")
		}
		if after != nil {
			after()
		}
	})
}

// close leaves Write, asking first when something written is not kept.
func (w *writer) close() {
	u := w.u
	if w.snapshot() == w.saved {
		u.showIndex()
		return
	}
	widgets.Confirm(u.app, "Close Write", "Keep what is written as a draft?", []string{"Keep as a draft", "Discard", "Go on writing"}, func(i int) {
		switch i {
		case 0:
			w.saveDraft(u.showIndex)
		case 1:
			u.showIndex()
		}
	})
}

// attach chooses files, from the home folder.
func (w *writer) attach() {
	u := w.u
	home, err := os.UserHomeDir()
	if err != nil {
		home = "/"
	}
	picker := widgets.NewFilePicker(os.DirFS("/"), strings.TrimPrefix(filepath.ToSlash(home), "/"), widgets.ChooseFiles)
	widgets.ShowFilePicker(u.app, "Attach · Space marks several", picker, func(paths []string) {
		var full []string
		for _, p := range paths {
			full = append(full, "/"+strings.TrimPrefix(p, "/"))
		}
		files, err := mailcore.ReadAttachments(full)
		if err != nil {
			u.fail("Attach", err)
			return
		}
		for _, f := range files {
			if !w.has(f) {
				w.files = append(w.files, f)
			}
		}
		w.drawAttached()
		w.body.Focus()
	})
}

// has reports whether f is attached already (a file chosen twice is
// attached once).
func (w *writer) has(f mailcore.AttachedFile) bool {
	for _, g := range w.files {
		if g.Name == f.Name && len(g.Data) == len(f.Data) && string(g.Data) == string(f.Data) {
			return true
		}
	}
	return false
}

// detach takes an attachment off.
func (w *writer) detach() {
	if len(w.files) == 0 {
		w.u.say("Nothing attached")
		return
	}
	var items []widgets.MenuItem
	for i, f := range w.files {
		i := i
		items = append(items, widgets.MenuItem{Title: f.Name, Subtitle: size(len(f.Data)), Run: func() {
			w.files = append(w.files[:i:i], w.files[i+1:]...)
			w.drawAttached()
		}})
	}
	widgets.ShowMenu(w.u.app, items, ui.Centered())
}

func (w *writer) drawAttached() {
	if len(w.files) == 0 {
		w.attached.SetHidden(true)
		return
	}
	var names []string
	for _, f := range w.files {
		names = append(names, fmt.Sprintf("%s (%s)", f.Name, size(len(f.Data))))
	}
	w.attached.SetText("Attached: " + strings.Join(names, ", "))
	w.attached.SetHidden(false)
}

// lookup completes the address being typed in To, Cc or Bcc from the
// address book.
func (w *writer) lookup() {
	u := w.u
	field := w.to
	switch {
	case w.cc.HasFocus():
		field = w.cc
	case w.bcc.HasFocus():
		field = w.bcc
	}
	typed := field.Text()
	head, token := "", strings.TrimSpace(typed)
	if i := strings.LastIndex(typed, ","); i >= 0 {
		head, token = typed[:i+1]+" ", strings.TrimSpace(typed[i+1:])
	}
	contacts, err := u.cli.SuggestContacts(token, 12)
	if err != nil {
		u.fail("Address book", err)
		return
	}
	if len(contacts) == 0 {
		u.say("No one in the address book matches " + fmt.Sprintf("%q", token))
		return
	}
	var items []widgets.MenuItem
	for _, c := range contacts {
		c := c
		items = append(items, widgets.MenuItem{Title: c.Display(), Run: func() {
			field.SetText(head + c.Display() + ", ")
			field.Focus()
		}})
	}
	widgets.ShowMenu(u.app, items, ui.Below(field))
}
