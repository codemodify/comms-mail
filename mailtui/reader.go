package mailtui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/viewer"
	"goframework.io/vfs"
)

// reader is the screen of one message: its headers, its text (an HTML
// message as text, read by codecs-text-html through mailcore.HTMLToText),
// and its attachments, listed and saved. The text is less's: Space pages,
// / searches, w wraps.
type reader struct {
	u       *UI
	root    *ui.Flex
	headers *widgets.Label
	parts   *widgets.Label
	body    *viewer.Viewer

	msg      mailcore.Message
	html     bool   // the HTML part shown as text, not the plain one
	opened   string // the decrypted text, when it was opened
	security string // what secretvault said of it
}

func newReader(u *UI) *reader {
	r := &reader{u: u}
	r.headers = widgets.NewLabel("")
	r.headers.SetWrap(true)
	r.parts = widgets.NewLabel("")
	r.parts.SetWrap(true)
	r.parts.SetTone(widgets.ToneMuted)
	r.body = viewer.New(strings.NewReader(""), 0)
	r.body.SetWrap(true)
	r.body.SetBorder(true, "")
	r.body.SetHeight(ui.Fill(1))
	r.body.SetName("body")
	r.root = ui.Column(r.headers, r.parts, r.body)
	r.root.SetHeight(ui.Fill(1))
	r.root.SetName("reader")
	for _, command := range []ui.Command{
		{Name: "reader.back", Title: "Back to the list", Keys: []string{"q", "escape", "i"}, Run: u.showIndex},
		{Name: "reader.next", Title: "Next message", Keys: []string{"J", "ctrl+n"}, Run: func() { r.step(1) }},
		{Name: "reader.previous", Title: "Previous message", Keys: []string{"K", "ctrl+p"}, Run: func() { r.step(-1) }},
		{Name: "reader.html", Title: "HTML or plain text", Keys: []string{"h"}, Run: r.toggleHTML},
		{Name: "reader.attachments", Title: "Attachments", Keys: []string{"v"}, Run: r.showAttachments},
		{Name: "reader.decrypt", Title: "Check and open (signed, encrypted)", Keys: []string{"E"}, Run: r.decrypt},
		{Name: "reader.source", Title: "Source", Keys: []string{"S", "ctrl+u"}, Run: r.showSource},
		{Name: "mail.help", Title: "Keys and commands", Keys: []string{"f1"}, Run: u.showHelp},
		{Name: "mail.reply", Title: "Reply", Keys: []string{"r"}, Run: func() { u.prepare(mailcore.PrepareReply) }},
		{Name: "mail.replyAll", Title: "Reply to all", Keys: []string{"R"}, Run: func() { u.prepare(mailcore.PrepareReplyAll) }},
		{Name: "mail.forward", Title: "Forward", Keys: []string{"f"}, Run: func() { u.prepare(mailcore.PrepareForward) }},
		{Name: "mail.delete", Title: "Delete", Keys: []string{"d", "delete"}, Run: u.deleteSelected},
		{Name: "mail.archive", Title: "Archive", Keys: []string{"a"}, Run: func() { u.moveToKind(mailcore.FolderArchive, "Archive", "Archived") }},
		{Name: "mail.junk", Title: "Junk", Keys: []string{"!"}, Run: func() { u.moveToKind(mailcore.FolderJunk, "Junk", "Moved to Junk") }},
		{Name: "mail.move", Title: "Move to…", Keys: []string{"s"}, Run: u.moveSelected},
		{Name: "mail.star", Title: "Star", Keys: []string{"F"}, Run: u.toggleStar},
		{Name: "mail.undo", Title: "Undo", Keys: []string{"u", "ctrl+z"}, Run: u.undo},
		{Name: "mail.palette", Title: "Command palette", Keys: []string{"ctrl+k"}, Hidden: true, Run: func() { widgets.OpenCommandPalette(u.app) }},
		{Name: "mail.muteThread", Title: "Mute Thread", Run: u.muteThread},
		{Name: "mail.addVIP", Title: "Add sender to VIP", Run: u.addVIP},
	} {
		r.root.AddCommand(command)
	}
	return r
}

// open shows m, asking comms-maild for its text (which may download it),
// and marks it read.
func (r *reader) open(m mailcore.Message) {
	u := r.u
	r.msg, r.html, r.opened, r.security = m, false, "", ""
	r.drawHeaders()
	r.setBody("Loading…")
	u.show(r.root)
	r.body.Focus()
	u.async(func() (any, error) {
		full, _, err := u.cli.GetMessage(m.ID)
		return full, err
	}, func(v any, err error) {
		if r.msg.ID != m.ID {
			return // another message was opened meanwhile
		}
		if err != nil {
			r.setBody("This message cannot be read: " + err.Error())
			u.fail("Read", err)
			return
		}
		r.msg = v.(mailcore.Message)
		r.drawHeaders()
		r.drawBody()
		if !r.msg.Read {
			read := true
			go u.cli.SetFlags(m.ID, mailcore.FlagPatch{Read: &read})
		}
	})
}

// step reads the next (1) or the previous (-1) message of the list.
func (r *reader) step(by int) {
	if m, ok := r.u.step(by); ok {
		r.open(m)
		return
	}
	r.u.say("No more messages")
}

func (r *reader) drawHeaders() {
	m := r.msg
	var b strings.Builder
	line := func(name, value string) {
		if strings.TrimSpace(value) != "" {
			fmt.Fprintf(&b, "%-8s %s\n", name+":", value)
		}
	}
	line("From", m.From)
	line("To", m.To)
	line("Cc", m.Cc)
	line("Date", m.Date.Local().Format("Mon 2 Jan 2006 15:04"))
	subject := m.Subject
	if subject == "" {
		subject = "(no subject)"
	}
	if m.Starred {
		subject += "  ★"
	}
	line("Subject", subject)
	var notes []string
	if m.Signed {
		notes = append(notes, "signed")
	}
	if m.Encrypted {
		notes = append(notes, "encrypted")
	}
	if m.Auth == mailcore.AuthFail {
		why := "the sender's domain does not vouch for it"
		if m.AuthWhy != "" {
			why += " (" + m.AuthWhy + ")"
		}
		notes = append(notes, "careful: "+why)
	}
	if r.security != "" {
		notes = append(notes, r.security)
	}
	if len(notes) > 0 {
		line("Note", strings.Join(notes, " · ")+"  (E checks)")
	}
	r.headers.SetText(strings.TrimRight(b.String(), "\n"))
	r.drawParts()
}

// attachments are the parts of the message a person saves: those with a
// file name, or not text.
func (r *reader) attachments() []mailcore.Part {
	var out []mailcore.Part
	for _, p := range r.msg.Parts {
		if p.Filename != "" || !strings.HasPrefix(p.MIMEType, "text/") && !strings.HasPrefix(p.MIMEType, "multipart/") && !p.Inline {
			out = append(out, p)
		}
	}
	return out
}

func (r *reader) drawParts() {
	parts := r.attachments()
	var names []string
	for _, p := range parts {
		names = append(names, fmt.Sprintf("%s (%s)", partName(p), size(p.Size)))
	}
	if len(parts) == 0 {
		// a message whose parts are not read yet names its attachments
		names = r.msg.Attachments
	}
	if len(names) == 0 {
		r.parts.SetHidden(true)
		return
	}
	r.parts.SetText("Attached: " + strings.Join(names, ", ") + "  (v lists and saves)")
	r.parts.SetHidden(false)
}

func partName(p mailcore.Part) string {
	if p.Filename != "" {
		return p.Filename
	}
	return "part " + p.ID + " (" + p.MIMEType + ")"
}

func size(n int) string {
	switch {
	case n <= 0:
		return "size not known"
	case n < 1024:
		return fmt.Sprintf("%d bytes", n)
	case n < 1<<20:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
}

// drawBody shows the text: the plain part, or the HTML part read as text.
func (r *reader) drawBody() {
	m := r.msg
	text := m.Body
	switch {
	case r.opened != "":
		text = r.opened
	case r.html && m.HTML != "":
		text = mailcore.HTMLToText(m.HTML)
	}
	if strings.TrimSpace(text) == "" {
		switch {
		case m.Encrypted:
			text = "This message is encrypted: E opens it (secretvault asks first)."
		case m.HTML != "" && !r.html:
			r.html = true
			text = mailcore.HTMLToText(m.HTML)
		default:
			text = "(no text)"
		}
	}
	r.body.SetLabel(r.bodyLabel())
	r.setBody(text)
}

func (r *reader) bodyLabel() string {
	switch {
	case r.opened != "":
		return "opened"
	case r.html:
		return "HTML as text · h for the plain text"
	case r.msg.HTML != "":
		return "plain text · h for the HTML as text"
	}
	return ""
}

func (r *reader) setBody(text string) {
	r.body.SetSource(strings.NewReader(text), int64(len(text)))
	r.body.Home()
}

func (r *reader) toggleHTML() {
	if r.msg.HTML == "" {
		r.u.say("This message has no HTML part")
		return
	}
	r.html = !r.html
	r.opened = ""
	r.drawBody()
}

// decrypt has secretvault check the message and open it.
func (r *reader) decrypt() {
	u, m := r.u, r.msg
	if !m.Signed && !m.Encrypted {
		u.say("This message is neither signed nor encrypted")
		return
	}
	u.say("Asking secretvault…")
	u.async(func() (any, error) { return u.cli.MessageSecurity(m.ID, m.Encrypted) }, func(v any, err error) {
		if err != nil {
			u.fail("Check", err)
			return
		}
		if r.msg.ID != m.ID {
			return
		}
		sec := v.(mailcore.MessageSecurity)
		r.security = securityWords(sec)
		if sec.Content != nil {
			text := sec.Content.Body
			if strings.TrimSpace(text) == "" && sec.Content.HTML != "" {
				text = mailcore.HTMLToText(sec.Content.HTML)
			}
			r.opened = text
		}
		r.drawHeaders()
		r.drawBody()
		u.say(r.security)
	})
}

// securityWords says what secretvault found, in a line.
func securityWords(sec mailcore.MessageSecurity) string {
	if !sec.Checked {
		if sec.Why != "" {
			return "not checked: " + sec.Why
		}
		return "not checked"
	}
	var words []string
	for _, s := range sec.Signatures {
		switch {
		case s.Status == "valid":
			words = append(words, "signed by "+s.Signer)
		case s.Problem != "":
			words = append(words, "a signature that does not hold: "+s.Problem)
		default:
			words = append(words, "a signature that does not hold ("+s.Status+")")
		}
	}
	switch {
	case sec.Decrypted:
		words = append(words, "decrypted")
	case sec.DecryptError != "":
		words = append(words, "not decrypted: "+sec.DecryptError)
	}
	if len(words) == 0 {
		return "checked"
	}
	return strings.Join(words, " · ")
}

// showAttachments lists the attachments: Enter saves one (in a folder
// chosen), o opens it with the desktop's program where there is one.
func (r *reader) showAttachments() {
	u := r.u
	parts := r.attachments()
	if len(parts) == 0 {
		u.say("No attachments")
		return
	}
	var items []widgets.MenuItem
	for _, p := range parts {
		p := p
		items = append(items, widgets.MenuItem{
			Title: partName(p), Subtitle: p.MIMEType + " · " + size(p.Size),
			Submenu: []widgets.MenuItem{
				{Title: "&Save…", Run: func() { r.save(p) }},
				{Title: "&Open", Run: func() { r.openPart(p) }},
			},
		})
	}
	if len(parts) > 1 {
		items = append(items, widgets.MenuItem{Separator: true}, widgets.MenuItem{Title: "Save &all…", Run: func() { r.saveAll(parts) }})
	}
	widgets.ShowMenu(u.app, items, ui.Centered())
}

// save asks for a folder (the Downloads folder first), then writes p
// there under its own name, never over a file.
func (r *reader) save(p mailcore.Part) { r.saveAll([]mailcore.Part{p}) }

func (r *reader) saveAll(parts []mailcore.Part) {
	r.chooseFolder(func(dir string) { r.saveIn(dir, parts) })
}

// saveIn writes parts in dir, in the background.
func (r *reader) saveIn(dir string, parts []mailcore.Part) {
	u, m := r.u, r.msg
	{
		u.say("Saving…")
		u.async(func() (any, error) {
			var saved []string
			for _, p := range parts {
				data, err := u.cli.GetPart(m.ID, p.ID)
				if err != nil {
					return saved, err
				}
				path, err := writeNew(dir, mailcore.AttachFileName(partName(p)), data.Data)
				if err != nil {
					return saved, err
				}
				saved = append(saved, path)
			}
			return saved, nil
		}, func(v any, err error) {
			if err != nil {
				u.fail("Save", err)
				return
			}
			saved := v.([]string)
			if len(saved) == 1 {
				u.say("Saved " + saved[0])
			} else {
				u.say(fmt.Sprintf("Saved %d files in %s", len(saved), dir))
			}
		})
	}
}

// chooseFolder asks for a folder, the Downloads folder (or the home
// folder) first.
func (r *reader) chooseFolder(done func(dir string)) {
	start := downloads()
	picker := widgets.NewFilePicker(os.DirFS("/"), strings.TrimPrefix(filepath.ToSlash(start), "/"), widgets.ChooseFolder)
	widgets.ShowFilePicker(r.u.app, "Save in", picker, func(paths []string) {
		if len(paths) == 1 {
			done("/" + strings.TrimPrefix(paths[0], "/"))
		}
	})
}

// downloads is the user's Downloads folder, else their home folder.
func downloads() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "/"
	}
	if d := filepath.Join(home, "Downloads"); isDir(d) {
		return d
	}
	return home
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// writeNew writes data in dir as name, or its numbered name when that is
// taken (goframework vfs.AutoName, the suite's: name-01.ext, name-02.ext…):
// a save never writes over a file.
func writeNew(dir, name string, data []byte) (string, error) {
	for i := 0; i <= vfs.MaxAutoNumber; i++ {
		candidate := name
		if i > 0 {
			candidate = vfs.AutoName(name, false, i)
		}
		path := filepath.Join(dir, candidate)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := f.Write(data); err != nil {
			f.Close()
			os.Remove(path)
			return "", err
		}
		if err := f.Close(); err != nil {
			os.Remove(path)
			return "", err
		}
		return path, nil
	}
	return "", fmt.Errorf("%s: a thousand files of that name already", name)
}

// openPart has comms-maild open the part with the desktop's program.
func (r *reader) openPart(p mailcore.Part) {
	u, m := r.u, r.msg
	u.async(func() (any, error) { return u.cli.OpenPart(m.ID, p.ID) }, func(v any, err error) {
		if err != nil {
			u.fail("Open", err)
			return
		}
		d := v.(mailcore.PartData)
		if d.Opened {
			u.say("Opened " + partName(p))
		} else {
			u.say("Nothing here opens it (no desktop): saved as " + d.Path)
		}
	})
}

// showSource shows the message's source.
func (r *reader) showSource() { r.u.sourceOf(r.msg) }

// showSource shows the source of the message acted on (the window's
// Ctrl+U), from the list as from the reader.
func (u *UI) showSource() {
	if m, ok := u.current(); ok {
		u.sourceOf(m)
	}
}

// sourceOf shows m's source.
func (u *UI) sourceOf(m mailcore.Message) {
	u.async(func() (any, error) { return u.cli.GetSource(m.ID) }, func(v any, err error) {
		if err != nil {
			u.fail("Source", err)
			return
		}
		source := v.(string)
		view := viewer.New(strings.NewReader(source), int64(len(source)))
		view.SetBorder(true, "Source · q closes")
		view.SetWidth(ui.Fill(1))
		view.SetHeight(ui.Fill(1))
		var layer *ui.Layer
		view.AddCommand(ui.Command{Name: "source.close", Title: "Close", Keys: []string{"q", "escape"}, Run: func() { layer.Close() }})
		layer = u.app.Open(view, ui.Centered(), ui.Dialog)
		view.Focus()
	})
}
