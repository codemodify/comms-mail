package mailtui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/terminal-ui"
	text "goframework.io/terminal-ui-text"
	widgets "goframework.io/terminal-ui-widgets"
)

// writer is the window's Write: Send, Save and Attach over From (an
// identity), To, Cc, Bcc (each suggesting from the address book as it is
// typed), Subject, Security (Sign, Encrypt: while secretvault signs and
// encrypts), the files attached (× takes one off), and the text. Ctrl+Enter
// sends (Alt+Enter in a terminal that cannot send Ctrl+Enter), Ctrl+S
// saves a draft; a draft is kept as it is written, every ten seconds.
type writer struct {
	u    *UI
	root *ui.Flex

	from                 *widgets.Button
	to, cc, bcc, subject *widgets.Input
	suggest              *widgets.List
	suggestFor           *widgets.Input
	suggestions          []mailcore.Contact
	sign, encrypt        *widgets.Checkbox
	keyNote              *widgets.Label
	protectRow           *ui.Flex
	attachedRow          *ui.Flex
	body                 *text.TextArea
	status               *widgets.Label

	idents      []mailcore.Identity
	ident       int // the identity sending, in idents; -1 for none
	files       []mailcore.AttachedFile
	draft       mailcore.MessageID // the draft this replaces, "" when none
	forwardOf   mailcore.MessageID
	base        mailcore.Message // what it started from: threading headers
	saved       string           // the text when last saved or opened, to tell a change
	autoOnly    bool             // the draft is autosave's alone
	keys        mailcore.SigningKeys
	signTouched bool
	sending     bool
	saving      bool
	timer       *ui.Timer
}

// autosaveEvery is how often a changed message is kept in Drafts, as the
// window's.
var autosaveEvery = 10 * time.Second

func newWriter(u *UI) *writer {
	w := &writer{u: u}
	send := widgets.NewButton("Send", w.send)
	send.SetName("send")
	save := widgets.NewButton("Save", func() { w.saveDraft(false, nil) })
	save.SetName("save")
	attach := widgets.NewButton("Attach", w.attach)
	attach.SetName("attach")
	closeBtn := widgets.NewButton("Close", w.close)
	closeBtn.SetName("close-write")
	tools := ui.Row(send, save, attach, closeBtn)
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
	for _, f := range []*widgets.Input{w.to, w.cc, w.bcc} {
		f := f
		f.OnChange(func(string) { w.lookup(f) })
		f.AddCommand(ui.Command{Name: "write.suggestDown", Title: "Next suggestion", Keys: []string{"down"}, Hidden: true, Handle: func() bool { return w.moveSuggestion(f, 1) }})
		f.AddCommand(ui.Command{Name: "write.suggestUp", Title: "Previous suggestion", Keys: []string{"up"}, Hidden: true, Handle: func() bool { return w.moveSuggestion(f, -1) }})
		f.AddCommand(ui.Command{Name: "write.suggestTake", Title: "Take the suggestion", Keys: []string{"enter", "tab"}, Hidden: true, Handle: func() bool { return w.takeSuggestion(f) }})
		f.AddCommand(ui.Command{Name: "write.suggestClose", Title: "Close the suggestions", Keys: []string{"escape"}, Hidden: true, Handle: func() bool { return w.closeSuggestions() }})
	}
	w.suggest = widgets.NewList(0, func(painter *ui.Painter, i int, style ui.Style) {
		if i >= 0 && i < len(w.suggestions) {
			painter.Text(1, 0, w.suggestions[i].Display(), style)
		}
	})
	w.suggest.SetHeight(ui.Cells(4))
	w.suggest.SetHidden(true)
	w.sign = widgets.NewCheckbox("Sign", false, func(on bool) {
		if on && w.keys.Available && !w.keys.Locked && !w.keys.CanSign {
			w.sign.SetChecked(false) // no key to sign with: off, as the window greys it
			return
		}
		w.signTouched = true
	})
	w.encrypt = widgets.NewCheckbox("Encrypt", false, nil)
	w.keyNote = widgets.NewLabel("")
	w.keyNote.SetTone(widgets.ToneMuted)
	w.body = text.NewTextArea("Write your message…")
	w.body.SetRows(8, 1000)
	w.body.SetHeight(ui.Fill(1))
	w.body.SetBorder(true, "")
	w.attachedRow = ui.Row()
	w.status = widgets.NewLabel("Write a message.")
	w.status.SetTone(widgets.ToneMuted)
	row := func(name string, widget ui.Widget) *ui.Flex {
		label := widgets.NewLabel(name)
		label.SetWidth(ui.Cells(9))
		return ui.Row(label, widget)
	}
	w.protectRow = row("Security", ui.Row(w.sign, w.encrypt, w.keyNote))
	w.protectRow.SetHidden(true)
	attached := row("Attached", w.attachedRow)
	w.attachedRow.SetName("attached")
	w.root = ui.Column(tools, row("From", w.from), row("To", w.to), row("Cc", w.cc), row("Bcc", w.bcc), w.suggest,
		row("Subject", w.subject), w.protectRow, attached, w.body, w.status)
	w.root.SetHeight(ui.Fill(1))
	w.root.SetName("write")
	for _, command := range []ui.Command{
		{Name: "write.send", Title: "Send Now", Keys: []string{"ctrl+enter"}, Run: w.send},
		{Name: "write.sendLegacy", Title: "Send Now", Keys: []string{"alt+enter"}, Hidden: true, Handle: u.onlyLegacy(w.send)},
		{Name: "write.draft", Title: "Save as Draft", Keys: []string{"ctrl+s"}, Run: func() { w.saveDraft(false, nil) }},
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
	if d.Protect != nil {
		w.sign.SetChecked(d.Protect.Sign || d.Protect.SignIfKey)
		w.encrypt.SetChecked(d.Protect.Encrypt)
		w.signTouched = true
	}
	w.show()
	w.body.Focus()
}

func (w *writer) reset(m mailcore.Message) {
	u := w.u
	w.base, w.files, w.draft, w.forwardOf, w.sending, w.autoOnly = m, nil, "", "", false, false
	w.sign.SetChecked(false)
	w.encrypt.SetChecked(m.Encrypted)
	w.signTouched = false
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
		acct := u.accountID()
		for i, id := range w.idents {
			if id.AccountID == acct {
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
	w.closeSuggestions()
	w.drawAttached()
	w.status.SetText("Write a message.")
	w.saved = w.snapshot()
	w.checkKeys()
}

func (w *writer) show() {
	w.u.show(w.root)
	if w.timer != nil {
		w.timer.Stop()
	}
	w.timer = w.u.app.Every(autosaveEvery, w.autosave)
}

// leave goes back to the main screen.
func (w *writer) leave() {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.u.showIndex()
}

func (w *writer) drawFrom() {
	if w.ident < 0 {
		w.from.SetTitle("(no identity: add an account in Settings › Accounts)")
		return
	}
	title := w.idents[w.ident].DisplayFrom()
	if len(w.idents) > 1 {
		title += "  ▾"
	}
	w.from.SetTitle(title)
}

// chooseFrom picks the identity to send as; its signature takes the
// other's place, and whether it can sign is asked again.
func (w *writer) chooseFrom() {
	if len(w.idents) < 2 {
		return
	}
	var items []widgets.MenuItem
	for i, id := range w.idents {
		i := i
		items = append(items, widgets.MenuItem{Title: id.DisplayFrom(), Run: func() {
			if w.ident >= 0 {
				old := mailcore.SignatureBlock(w.idents[w.ident].Signature)
				if old != "" && strings.HasSuffix(w.body.Text(), old) {
					w.body.SetText(strings.TrimSuffix(w.body.Text(), old) + mailcore.SignatureBlock(w.idents[i].Signature))
				}
			}
			w.ident = i
			w.drawFrom()
			w.checkKeys()
		}})
	}
	widgets.ShowMenu(w.u.app, items, ui.Below(w.from))
}

// checkKeys asks whether secretvault can sign as From: Security shows
// while it signs and encrypts, Sign on when it holds a key, as the
// window's.
func (w *writer) checkKeys() {
	u := w.u
	from := ""
	if w.ident >= 0 {
		from = w.idents[w.ident].DisplayFrom()
	}
	u.async(func() (any, error) { return u.cli.SigningKeys(from) }, func(v any, err error) {
		if err != nil {
			return
		}
		clean := w.snapshot() == w.saved
		w.keys = v.(mailcore.SigningKeys)
		w.protectRow.SetHidden(!w.keys.Available)
		switch {
		case w.keys.Locked:
			w.keyNote.SetText("secretvault is locked: signed if it holds a key for this address")
		case w.keys.CanSign:
			w.keyNote.SetText("")
			if !w.signTouched {
				w.sign.SetChecked(true)
			}
		default:
			w.keyNote.SetText("secretvault holds no key for this address")
			w.sign.SetChecked(false)
		}
		if clean {
			w.saved = w.snapshot() // what the keys set is no edit
		}
	})
}

// protection is how the message goes: signed, encrypted, as the window's.
func (w *writer) protection() *mailcore.Protection {
	if !w.keys.Available {
		return w.base.Protect
	}
	p := mailcore.Protection{Encrypt: w.encrypt.Checked()}
	switch {
	case !w.sign.Checked():
	case w.signTouched || w.keys.CanSign:
		p.Sign = true
	default:
		p.SignIfKey = true
	}
	if !p.Sign && !p.SignIfKey && !p.Encrypt {
		return nil
	}
	return &p
}

// snapshot is what is written, to tell a change.
func (w *writer) snapshot() string {
	return strings.Join([]string{w.to.Text(), w.cc.Text(), w.bcc.Text(), w.subject.Text(), w.body.Text(), fmt.Sprint(len(w.files)),
		fmt.Sprint(w.sign.Checked(), w.encrypt.Checked())}, "\x00")
}

// message is what is written, as a message.
func (w *writer) message() (mailcore.Message, string, string) {
	m := mailcore.Message{
		To: strings.TrimSpace(w.to.Text()), Cc: strings.TrimSpace(w.cc.Text()), Bcc: strings.TrimSpace(w.bcc.Text()),
		Subject: strings.TrimSpace(w.subject.Text()), Body: w.body.Text(),
		InReplyTo: w.base.InReplyTo, References: w.base.References,
		// the signature is in the text, where it was seen and edited
		SignatureInBody: true,
		Protect:         w.protection(),
	}
	account, identity := w.u.accountID(), ""
	if w.ident >= 0 {
		id := w.idents[w.ident]
		m.From, m.IdentityID = id.DisplayFrom(), id.ID
		account, identity = id.AccountID, id.ID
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
	if strings.TrimSpace(w.to.Text()) == "" {
		u.warn("Send", "Please enter a To: address.")
		return
	}
	w.sending = true
	w.status.SetText("Sending…")
	files, draft, forwardOf := append([]mailcore.AttachedFile(nil), w.files...), w.draft, w.forwardOf
	u.async(func() (any, error) {
		return u.cli.SendForward(account, identity, m, draft, files, forwardOf)
	}, func(_ any, err error) {
		var queued *mailcore.QueuedError
		switch {
		case errors.As(err, &queued):
			// not lost and not to be sent again: it waits in the Outbox
			w.leave()
			u.reloadAll()
			u.warn("Not sent yet", "The server could not be reached, so the message is in the Outbox and will be sent when it answers.\n\n"+queued.Reason)
			return
		case err != nil:
			w.sending = false
			w.status.SetText("Send failed")
			u.warn("Send", err.Error())
			return
		}
		w.saved = w.snapshot()
		w.leave()
		u.reloadAll()
	})
}

// autosave keeps a changed message in Drafts, every ten seconds.
func (w *writer) autosave() {
	if w.u.screen != w.root || w.sending || w.snapshot() == w.saved {
		return
	}
	w.saveDraft(true, nil)
}

// saveDraft keeps what is written in Drafts (auto: autosave's); then
// runs after.
func (w *writer) saveDraft(auto bool, after func()) {
	u := w.u
	if w.saving {
		return
	}
	m, account, _ := w.message()
	if account == "" {
		u.warn("Save Draft", "No account to keep drafts in: add one in Settings › Accounts.")
		return
	}
	draft := w.draft
	w.saving = true
	if !auto {
		w.status.SetText("Saving draft…")
	}
	snap := w.snapshot()
	u.async(func() (any, error) { return u.cli.SaveDraft(account, m, draft) }, func(v any, err error) {
		w.saving = false
		if err != nil {
			if auto {
				w.status.SetText("Autosave failed: " + err.Error())
			} else {
				u.warn("Save Draft", err.Error())
			}
			return
		}
		if draft == "" {
			w.autoOnly = auto
		} else if !auto {
			w.autoOnly = false
		}
		w.draft = v.(mailcore.MessageID)
		w.saved = snap
		if auto {
			w.status.SetText("Draft autosaved at " + time.Now().Format("15:04"))
		} else {
			w.status.SetText("Saved draft")
		}
		if after != nil {
			after()
		}
	})
}

// close leaves Write, asking first when something written is not kept, or
// only autosave kept it.
func (w *writer) close() {
	u := w.u
	if w.snapshot() == w.saved && !w.autoOnly {
		w.leave()
		return
	}
	widgets.Confirm(u.app, "Close write window?", "Save this message as a draft?", []string{"Yes", "No"}, func(i int) {
		if i == 0 {
			w.saveDraft(false, w.leave)
			return
		}
		if w.autoOnly && w.draft != "" {
			id := w.draft
			u.async(func() (any, error) { return nil, u.cli.Delete([]mailcore.MessageID{id}) }, nil)
		}
		w.leave()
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
	widgets.ShowFilePicker(u.app, "Attach", picker, func(paths []string) {
		var full []string
		for _, p := range paths {
			full = append(full, "/"+strings.TrimPrefix(p, "/"))
		}
		files, err := mailcore.ReadAttachments(full)
		if err != nil {
			u.warn("Attach", err.Error())
			return
		}
		added := 0
		for _, f := range files {
			if !w.has(f) {
				w.files = append(w.files, f)
				added++
			}
		}
		switch {
		case added == 1:
			w.status.SetText("Attached " + full[0])
		case added > 1:
			w.status.SetText(fmt.Sprintf("Attached %d files", added))
		default:
			w.status.SetText("Already attached")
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

// drawAttached is the files attached, each with its × to take it off.
func (w *writer) drawAttached() {
	w.attachedRow.Clear()
	for i, f := range w.files {
		i, f := i, f
		b := widgets.NewButton(fmt.Sprintf("%s (%s) ×", f.Name, size(len(f.Data))), func() {
			w.files = append(w.files[:i:i], w.files[i+1:]...)
			w.status.SetText("Removed " + f.Name)
			w.drawAttached()
		})
		b.SetFlat(true)
		w.attachedRow.Add(b)
	}
	w.attachedRow.Parent().(*ui.Flex).SetHidden(len(w.files) == 0)
}

// lookup suggests addresses from the address book for what is typed in
// field, as the window's recipient fields do.
func (w *writer) lookup(field *widgets.Input) {
	u := w.u
	typed := field.Text()
	token := strings.TrimSpace(typed)
	if i := strings.LastIndex(typed, ","); i >= 0 {
		token = strings.TrimSpace(typed[i+1:])
	}
	if len(token) < 2 {
		w.closeSuggestions()
		return
	}
	u.async(func() (any, error) { return u.cli.SuggestContacts(token, 8) }, func(v any, err error) {
		if err != nil || field.Text() != typed {
			return
		}
		w.suggestions = v.([]mailcore.Contact)
		w.suggestFor = field
		w.suggest.SetCount(len(w.suggestions))
		w.suggest.SetSelected(0)
		w.suggest.SetHidden(len(w.suggestions) == 0)
	})
}

func (w *writer) moveSuggestion(field *widgets.Input, by int) bool {
	if w.suggest.Hidden() || w.suggestFor != field {
		return false
	}
	i := w.suggest.Selected() + by
	if i >= 0 && i < len(w.suggestions) {
		w.suggest.SetSelected(i)
	}
	return true
}

func (w *writer) takeSuggestion(field *widgets.Input) bool {
	if w.suggest.Hidden() || w.suggestFor != field {
		return false
	}
	i := w.suggest.Selected()
	if i < 0 || i >= len(w.suggestions) {
		return false
	}
	typed := field.Text()
	head := ""
	if j := strings.LastIndex(typed, ","); j >= 0 {
		head = typed[:j+1] + " "
	}
	field.SetText(head + w.suggestions[i].Display() + ", ")
	w.closeSuggestions()
	return true
}

func (w *writer) closeSuggestions() bool {
	if w.suggest.Hidden() {
		return false
	}
	w.suggest.SetHidden(true)
	w.suggestions = nil
	return true
}
