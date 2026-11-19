package mailtui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/comms-mail/internal/mailwords"
	"github.com/codemodify/comms-mail/internal/secwords"
	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/markdown"
	"goframework.io/terminal-ui-widgets/viewer"
	"goframework.io/vfs"
)

// reader is the window's reader: one message in four tabs — Message (its
// header: subject, From, the security chips, what is worth knowing about
// the sender, To, Cc, Date, its tags; the invitation it carries; the
// attachments' Open, Save, Save All and Open HTML; then its text),
// Security (all there is to say of its security, secwords), Source (the
// raw message, fetched when the tab shows) and Markdown (the message
// rendered). The reading pane is one; a message opened in a tab of its own
// is another.
type reader struct {
	u    *UI
	tab  bool // a message tab, not the reading pane
	root *ui.Flex
	tabs *widgets.Tabs

	subject, head, extra *widgets.Label
	chips                *ui.Flex
	senderNotes          *widgets.Label
	invite               *inviteBox
	actions              *ui.Flex
	attOpen, attSave     *widgets.Button
	attAll, htmlBtn      *widgets.Button
	atts                 *widgets.List
	body                 *viewer.Viewer
	message              *ui.Flex

	secLookup *widgets.Button
	secText   *widgets.Label
	security  *widgets.ScrollView
	source    *viewer.Viewer
	sourceID  mailcore.MessageID
	md        *markdown.Markdown

	msg     mailcore.Message
	report  *mailcore.SecurityReport
	sec     *mailcore.MessageSecurity
	secErr  string
	content *mailcore.Message // what secretvault decrypted
	looking bool
	gen     uint64
	names   []string // the attachments, by name
}

// The reader's tabs.
const (
	readerMessage = iota
	readerSecurity
	readerSource
	readerMarkdown
)

func newReader(u *UI, tab bool) *reader {
	r := &reader{u: u, tab: tab}
	r.subject = widgets.NewLabel("No message selected")
	r.subject.SetTruncate(widgets.TruncateEnd)
	r.head = widgets.NewLabel("")
	r.head.SetWrap(true)
	r.chips = ui.Row()
	r.chips.SetWrap(true)
	r.chips.SetGap(1)
	r.senderNotes = widgets.NewLabel("")
	r.senderNotes.SetWrap(true)
	r.senderNotes.SetHidden(true)
	r.extra = widgets.NewLabel("")
	r.extra.SetTone(widgets.ToneMuted)
	r.invite = newInviteBox(r)
	r.attOpen = widgets.NewButton("Open", func() { r.openAttachment(r.atts.Selected()) })
	r.attSave = widgets.NewButton("Save", func() { r.saveAttachment(r.atts.Selected()) })
	r.attAll = widgets.NewButton("Save All", r.saveAll)
	r.htmlBtn = widgets.NewButton("Open HTML", r.openHTML)
	for _, b := range []*widgets.Button{r.attOpen, r.attSave, r.attAll, r.htmlBtn} {
		b.SetFlat(true)
	}
	r.actions = ui.Row(r.attOpen, r.attSave, r.attAll, r.htmlBtn)
	r.atts = widgets.NewList(0, r.paintAttachment)
	r.atts.SetHeight(ui.Cells(3))
	r.atts.SetName("attachments")
	r.atts.OnActivate(r.openAttachment)
	r.body = viewer.New(strings.NewReader(""), 0)
	r.body.SetWrap(true)
	r.body.SetHeight(ui.Fill(1))
	r.body.SetName("body")
	r.message = ui.Column(r.subject, r.head, r.chips, r.senderNotes, r.extra, r.invite.root, r.actions, r.atts, r.body)
	r.message.SetHeight(ui.Fill(1))

	r.secLookup = widgets.NewButton("", r.lookUpDomain)
	r.secLookup.SetName("lookup")
	r.secText = widgets.NewLabel("")
	r.secText.SetWrap(true)
	r.security = widgets.NewScrollView(ui.Column(r.secLookup, r.secText))
	r.security.SetHeight(ui.Fill(1))
	r.source = viewer.New(strings.NewReader(""), 0)
	r.source.SetWrap(false)
	r.source.SetHeight(ui.Fill(1))
	r.md = markdown.New("")
	r.md.SetHeight(ui.Fill(1))

	r.tabs = widgets.NewTabs()
	r.tabs.AddTab("Message", r.message)
	r.tabs.AddTab("Security", r.security)
	r.tabs.AddTab("Source", r.source)
	r.tabs.AddTab("Markdown", r.md)
	r.tabs.SetHeight(ui.Fill(1))
	r.tabs.OnChange(func(i int) {
		switch i {
		case readerSource:
			u.say("Source")
			r.loadSource()
		case readerMarkdown:
			u.say("Markdown")
		case readerSecurity:
			u.say("Security")
		default:
			u.say("Message")
		}
	})
	r.root = ui.Column(r.tabs)
	r.root.SetHeight(ui.Fill(1))
	r.root.SetName("reader")
	r.clear()
	return r
}

// setBorder frames the reading pane as the density says.
func (r *reader) setBorder(border bool, pad ui.Edges) {
	r.root.SetBorder(border, "")
	r.root.SetPadding(pad)
}

func (r *reader) focus() { r.body.Focus() }

// clear shows no message.
func (r *reader) clear() {
	r.gen++
	r.msg, r.report, r.sec, r.secErr, r.content, r.sourceID = mailcore.Message{}, nil, nil, "", nil, ""
	r.subject.SetText("No message selected")
	r.head.SetText("")
	r.extra.SetText("")
	r.senderNotes.SetHidden(true)
	r.chips.Clear()
	r.invite.clear()
	r.names = nil
	r.syncActions()
	r.setBody("Select a message (plain text)")
	r.md.SetMarkdown("")
	r.drawSecurity()
}

// open shows m, asking comms-maild for its text (which may download it),
// then what is said of its security, its sender and its invitation.
func (r *reader) open(m mailcore.Message) {
	u := r.u
	r.clear()
	r.msg = m
	r.drawHeaders()
	r.setBody("Loading…")
	gen := r.gen
	u.async(func() (any, error) {
		full, _, err := u.cli.GetMessage(m.ID)
		return full, err
	}, func(v any, err error) {
		if gen != r.gen {
			return // another message was opened meanwhile
		}
		if err != nil {
			r.setBody("Couldn't load this message.\n\n" + err.Error())
			return
		}
		r.msg = v.(mailcore.Message)
		r.drawHeaders()
		r.showBody()
		r.loadSender()
		if r.msg.Signed || r.msg.Encrypted || r.msg.Autocrypt {
			r.loadSecurity()
		}
		r.invite.show(r.msg)
		if r.tabs.Selected() == readerSource {
			r.loadSource()
		}
	})
}

// drawHeaders is the header: the subject, From, the chips, To, Cc, Date,
// and the tags, attachments and what was done with it.
func (r *reader) drawHeaders() {
	m := r.msg
	if m.ID == "" {
		return
	}
	subject := m.Subject
	if r.content != nil && r.sec != nil && r.sec.Subject != "" {
		subject = r.sec.Subject
	}
	r.subject.SetText(subject)
	var b strings.Builder
	b.WriteString("From: " + m.From)
	b.WriteString("\nTo: " + m.To)
	if strings.TrimSpace(m.Cc) != "" {
		b.WriteString("\nCc: " + m.Cc)
	}
	b.WriteString("\nDate: " + m.Date.Format("Mon, 02 Jan 2006 15:04 MST"))
	r.head.SetText(b.String())
	var extra []string
	var tags []string
	for _, t := range m.Tags {
		if !mailcore.IsSystemTag(t) {
			tags = append(tags, t)
		}
	}
	if len(tags) > 0 {
		extra = append(extra, "Tags: "+strings.Join(tags, ", "))
	}
	if len(m.Attachments) > 0 {
		extra = append(extra, secwords.Pluralize(len(m.Attachments), "attachment"))
	}
	switch {
	case m.Answered && m.Forwarded:
		extra = append(extra, "You replied and forwarded")
	case m.Answered:
		extra = append(extra, "You replied")
	case m.Forwarded:
		extra = append(extra, "You forwarded")
	}
	r.extra.SetText(strings.Join(extra, "  ·  "))
	r.extra.SetHidden(len(extra) == 0)
	r.names = append([]string(nil), m.Attachments...)
	r.atts.SetCount(len(r.names))
	r.syncActions()
	r.drawChips()
}

// drawChips are the security chips under From: each opens the Security
// tab.
func (r *reader) drawChips() {
	r.chips.Clear()
	for _, c := range secwords.Chips(r.msg, r.report, r.sec) {
		b := widgets.NewButton(markGlyph(c.Mark)+" "+c.Text, func() { r.tabs.Select(readerSecurity) })
		b.SetFlat(true)
		r.chips.Add(b)
	}
}

// markGlyph is a mark of secwords as a terminal draws it.
func markGlyph(m secwords.Mark) string {
	switch m {
	case secwords.MarkCheck:
		return "✓"
	case secwords.MarkError:
		return "✗"
	case secwords.MarkWarning:
		return "!"
	case secwords.MarkQuestion:
		return "?"
	case secwords.MarkMail:
		return "✉"
	case secwords.MarkKey:
		return "⚷"
	case secwords.MarkLock:
		return "▣"
	case secwords.MarkForward:
		return "→"
	}
	return "·"
}

// showBody puts the text in the Message and Markdown tabs: what
// secretvault decrypted, once it did.
func (r *reader) showBody() {
	m := r.msg
	if r.content != nil {
		m = *r.content
	}
	text := mailcore.DisplayBody(m)
	if strings.TrimSpace(text) == "" {
		text = "This message has no text"
		if r.msg.Encrypted && r.content == nil {
			text = "This message is encrypted. Asking secretvault to open it…"
		}
	}
	r.setBody(text)
	r.md.SetMarkdown(mailcore.BodyMarkdown(m))
	r.drawSecurity()
}

func (r *reader) setBody(text string) {
	r.body.SetSource(strings.NewReader(text), int64(len(text)))
	r.body.Home()
}

// syncActions shows the actions that apply: the attachments' for a
// message with attachments, Open HTML for one with HTML.
func (r *reader) syncActions() {
	has := len(r.names) > 0
	html := strings.TrimSpace(r.msg.HTML) != ""
	r.attOpen.SetHidden(!has)
	r.attSave.SetHidden(!has)
	r.attAll.SetHidden(!has)
	r.htmlBtn.SetHidden(!html)
	r.actions.SetHidden(!has && !html)
	r.atts.SetHidden(!has)
}

func (r *reader) paintAttachment(painter *ui.Painter, i int, style ui.Style) {
	if i >= 0 && i < len(r.names) {
		painter.Text(1, 0, r.names[i], style)
	}
}

// ------------------------------------------------------------- security

// loadSender asks for the message's security report: the warnings under
// From, the rest to the chips and the Security tab.
func (r *reader) loadSender() {
	u, gen, id := r.u, r.gen, r.msg.ID
	u.async(func() (any, error) { return u.cli.SecurityReport(id) }, func(v any, err error) {
		if err != nil || gen != r.gen {
			return
		}
		rep := v.(mailcore.SecurityReport)
		r.report = &rep
		var notes []string
		for _, l := range secwords.SenderNotes(rep.Sender) {
			notes = append(notes, markGlyph(l.Mark)+" "+l.Text)
		}
		r.senderNotes.SetText(strings.Join(notes, "\n"))
		r.senderNotes.SetHidden(len(notes) == 0)
		r.drawChips()
		r.drawSecurity()
	})
}

// loadSecurity has secretvault check the message (signed, encrypted, or
// carrying a key) and open what is encrypted to you.
func (r *reader) loadSecurity() {
	u, gen, m := r.u, r.gen, r.msg
	u.async(func() (any, error) { return u.cli.MessageSecurity(m.ID, m.Encrypted) }, func(v any, err error) {
		if gen != r.gen {
			return
		}
		if err != nil {
			r.secErr = err.Error()
			r.sec = &mailcore.MessageSecurity{Signed: "none", Encrypted: "none"}
		} else {
			sec := v.(mailcore.MessageSecurity)
			r.sec, r.secErr = &sec, ""
			if sec.Content != nil {
				r.content = sec.Content
			}
		}
		r.drawHeaders()
		r.showBody()
		if r.content == nil && m.Encrypted {
			r.setBody("This message is encrypted, and was not opened.")
		}
	})
}

// drawSecurity is the Security tab: secwords' sections, in the window's
// words.
func (r *reader) drawSecurity() {
	if r.msg.ID == "" {
		r.secLookup.SetHidden(true)
		r.secText.SetText("")
		return
	}
	dom := secwords.FromDomain(r.msg)
	r.secLookup.SetHidden(r.report == nil || dom == "")
	if r.report != nil {
		r.secLookup.SetTitle(secwords.LookUpWords(dom, r.report.Domain, r.looking))
		r.secLookup.SetDisabled(r.looking)
	}
	var b strings.Builder
	for i, s := range secwords.Tab(r.msg, r.report, r.sec, r.secErr) {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(s.Title)
		for _, l := range s.Lines {
			b.WriteString("\n" + markGlyph(l.Mark) + " " + l.Text)
		}
	}
	r.secText.SetText(b.String())
}

// lookUpDomain looks the sender's domain up in DNS, when asked.
func (r *reader) lookUpDomain() {
	dom := secwords.FromDomain(r.msg)
	if dom == "" || r.report == nil {
		return
	}
	r.looking = true
	r.drawSecurity()
	u, gen := r.u, r.gen
	u.async(func() (any, error) { return u.cli.CheckDomain(dom) }, func(v any, err error) {
		if gen != r.gen {
			return
		}
		r.looking = false
		if err == nil && r.report != nil {
			d := v.(mailcore.DomainReport)
			r.report.Domain = &d
		} else if err != nil {
			u.say("Look up: " + err.Error())
		}
		r.drawSecurity()
	})
}

// loadSource fills the Source tab when it shows.
func (r *reader) loadSource() {
	id := r.msg.ID
	if id == "" || r.sourceID == id {
		return
	}
	r.sourceID = id
	gen, u := r.gen, r.u
	text := "Loading source…"
	r.source.SetSource(strings.NewReader(text), int64(len(text)))
	u.async(func() (any, error) { return u.cli.GetSource(id) }, func(v any, err error) {
		if gen != r.gen {
			return
		}
		if err != nil {
			r.sourceID = ""
			text := "Couldn't load the source.\n\n" + err.Error()
			r.source.SetSource(strings.NewReader(text), int64(len(text)))
			return
		}
		s := v.(string)
		r.source.SetSource(strings.NewReader(s), int64(len(s)))
	})
}

// showSource is Ctrl+U: the Source tab of the message acted on.
func (u *UI) showSource() {
	if u.screen != u.main {
		return
	}
	r := u.activeTab()
	if r == nil {
		if _, ok := u.selected(); !ok {
			u.say("No message")
			return
		}
		r = u.preview
	}
	r.tabs.Select(readerSource)
	r.loadSource()
	u.say("Message Source")
}

// ------------------------------------------------------------- attachments

// partID is attachment i's MIME part: by its name, then by its place
// among the parts with names (the window's attachPartID).
func (r *reader) partID(i int) string {
	if i < 0 || i >= len(r.names) {
		return ""
	}
	want := r.names[i]
	var parts []mailcore.Part
	for _, p := range r.msg.Parts {
		if strings.TrimSpace(p.Filename) != "" {
			parts = append(parts, p)
		}
	}
	for _, p := range parts {
		if p.Filename == want && p.ID != "" {
			return p.ID
		}
	}
	if i < len(parts) && parts[i].ID != "" {
		return parts[i].ID
	}
	return fmt.Sprintf("att-%d", i+1)
}

// openAttachment has comms-maild open attachment i with the desktop's
// program.
func (r *reader) openAttachment(i int) {
	u, m := r.u, r.msg
	if m.ID == "" || i < 0 || i >= len(r.names) {
		return
	}
	name, pid := r.names[i], r.partID(i)
	u.say("Opening " + name + "…")
	u.async(func() (any, error) { return u.cli.OpenPart(m.ID, pid) }, func(v any, err error) {
		if err != nil {
			u.say("Open: " + err.Error())
			return
		}
		if p := v.(mailcore.PartData); p.Path != "" {
			u.say("Opened " + p.Path)
			return
		}
		u.say("Attachment: " + name)
	})
}

// partBytes is a part's bytes, or the file comms-maild spilled it to.
func (u *UI) partBytes(id mailcore.MessageID, pid string) ([]byte, error) {
	p, err := u.cli.GetPart(id, pid)
	if err != nil {
		return nil, err
	}
	if len(p.Data) == 0 && p.Path != "" {
		return os.ReadFile(p.Path)
	}
	return p.Data, nil
}

// saveAttachment is Save: where, in the framework's save dialog (the
// folder browsed, the name under it, a question before a file there is
// replaced), then written there, as the window's Save As.
func (r *reader) saveAttachment(i int) {
	u, m := r.u, r.msg
	if m.ID == "" || i < 0 || i >= len(r.names) {
		return
	}
	name, pid := mailcore.AttachFileName(r.names[i]), r.partID(i)
	u.chooseSave("Save As", name, func(path string) {
		u.async(func() (any, error) {
			data, err := u.partBytes(m.ID, pid)
			if err != nil {
				return nil, err
			}
			return path, mailcore.WriteFileAtomic(path, data, 0o600)
		}, func(v any, err error) {
			if err != nil {
				u.say("Save As: " + err.Error())
				return
			}
			u.say("Saved " + v.(string))
		})
	})
}

// saveAll is Save All, as the window's: every attachment collected, then
// one folder asked for (the folder picker), every one written there under
// its own name (0600), over a file of that name there as the window does;
// two of one name in the message get the suite's numbered names
// (uniqueAttachName).
func (r *reader) saveAll() {
	u, m := r.u, r.msg
	if m.ID == "" || len(r.names) == 0 {
		return
	}
	names := append([]string(nil), r.names...)
	pids := make([]string, len(names))
	for i := range names {
		pids[i] = r.partID(i)
	}
	u.say("Collecting attachments…")
	u.async(func() (any, error) {
		items := make([][]byte, len(names))
		for i := range names {
			data, err := u.partBytes(m.ID, pids[i])
			if err != nil {
				return nil, err
			}
			items[i] = data
		}
		return items, nil
	}, func(v any, err error) {
		if err != nil {
			u.say("Save All: " + err.Error())
			return
		}
		items := v.([][]byte)
		u.chooseFolder("Save all attachments in", func(dir string) {
			u.async(func() (any, error) {
				used := map[string]bool{}
				for i, data := range items {
					if err := mailcore.WriteFileAtomic(filepath.Join(dir, uniqueAttachName(names[i], used)), data, 0o600); err != nil {
						return nil, err
					}
				}
				return nil, nil
			}, func(_ any, err error) {
				if err != nil {
					u.say("Save All: " + err.Error())
					return
				}
				u.say(fmt.Sprintf("Saved %d attachment(s) to %s", len(items), dir))
			})
		})
	})
}

// uniqueAttachName is an attachment's file name, numbered the suite's way
// (goframework vfs.AutoName: a-01.txt) when another of the message's has
// taken it, as the window's Save All.
func uniqueAttachName(name string, used map[string]bool) string {
	name = mailcore.AttachFileName(name)
	candidate := name
	for i := 1; used[candidate]; i++ {
		candidate = vfs.AutoName(name, false, i)
	}
	used[candidate] = true
	return candidate
}

// openHTML opens the message's HTML in the browser, as it was sent
// (scripts blocked), as the window's Open HTML.
func (r *reader) openHTML() {
	u, m := r.u, r.msg
	if m.ID == "" {
		return
	}
	u.say("Opening the HTML in your browser…")
	u.async(func() (any, error) {
		raw, err := u.cli.Raw(m.ID)
		if err != nil {
			return nil, err
		}
		html, ok := mailcore.OriginalHTML(raw)
		if !ok {
			html = m.HTML
		}
		imgs, _ := u.cli.InlineImages(m.ID)
		mailcore.RemoveOld(filepath.Join(os.TempDir(), mailwords.HTMLViewPattern), mailcore.PrintedKeep)
		f, err := os.CreateTemp("", mailwords.HTMLViewPattern)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if _, err := f.WriteString(mailwords.BrowserPage(html, imgs)); err != nil {
			return nil, err
		}
		if !mailcore.OpenWithDesktop(f.Name()) {
			return nil, fmt.Errorf("no browser to open it with — the page is %s", f.Name())
		}
		return nil, nil
	}, func(_ any, err error) {
		if err != nil {
			u.warn("Open HTML", err.Error())
			return
		}
		u.say("Opened in your browser")
	})
}

// chooseFolder asks for a folder, the Downloads folder (or the home
// folder) first.
func (u *UI) chooseFolder(title string, done func(dir string)) {
	start := downloads()
	picker := widgets.NewFilePicker(os.DirFS("/"), strings.TrimPrefix(filepath.ToSlash(start), "/"), widgets.ChooseFolder)
	widgets.ShowFilePicker(u.app, title, picker, func(paths []string) {
		if len(paths) == 1 {
			done("/" + strings.TrimPrefix(paths[0], "/"))
		}
	})
}

// chooseSave asks where to save a file named name, in terminal-ui-widgets'
// file picker in its save mode (goframework R313): the Downloads folder
// (or the home folder) first, the name under the list, chosen up to its
// extension; a name typed as a full path (/…, ~/…) is that path (the
// picker's own, on os.DirFS); before a file there is replaced it asks.
// done gets the path to write.
func (u *UI) chooseSave(title, name string, done func(path string)) {
	u.chooseSaveIn(title, downloads(), name, done)
}

// chooseSaveIn is chooseSave from the folder start.
func (u *UI) chooseSaveIn(title, start, name string, done func(path string)) {
	picker := widgets.NewFilePicker(os.DirFS("/"), strings.TrimPrefix(filepath.ToSlash(start), "/"), widgets.ChooseSave)
	picker.SetFileName(name)
	widgets.ShowFilePicker(u.app, title, picker, func(paths []string) {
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

// ------------------------------------------------------------- invitations

// inviteBox is the window's invitation card: what, when, who, the answer
// given, Yes / Maybe / No (or Decline Proposal), Tell the organizer, a
// note, Answer as, Open in Calendar, Less / More.
type inviteBox struct {
	r                       *reader
	root                    *ui.Flex
	what, when, who, state  *widgets.Label
	yes, maybe, no, decline *widgets.Button
	calendar, more, as      *widgets.Button
	tell                    *widgets.Checkbox
	note                    *widgets.Input
	opts, btns              *ui.Flex
	inv                     mailcore.Invite
	idents                  []mailcore.Identity
	asIdent                 int
	sending                 bool
	gen                     uint64
}

func newInviteBox(r *reader) *inviteBox {
	c := &inviteBox{r: r}
	c.what = widgets.NewLabel("")
	c.when = widgets.NewLabel("")
	c.when.SetWrap(true)
	c.who = widgets.NewLabel("")
	c.who.SetWrap(true)
	c.state = widgets.NewLabel("")
	c.state.SetWrap(true)
	c.yes = widgets.NewButton("Yes", func() { c.answer(mailcore.PartStatAccepted) })
	c.maybe = widgets.NewButton("Maybe", func() { c.answer(mailcore.PartStatTentative) })
	c.no = widgets.NewButton("No", func() { c.answer(mailcore.PartStatDeclined) })
	c.decline = widgets.NewButton("Decline Proposal", func() { c.answer("DECLINECOUNTER") })
	c.calendar = widgets.NewButton("Open in Calendar", c.openInCalendar)
	c.more = widgets.NewButton("Less", func() {
		u := r.u
		u.prefs.InviteCompact = !u.prefs.InviteCompact
		u.savePrefs()
		c.set(c.inv)
	})
	c.as = widgets.NewButton("", c.chooseIdentity)
	c.tell = widgets.NewCheckbox("Tell the organizer", true, nil)
	c.note = widgets.NewInput("Add a note (optional)")
	c.note.SetWidth(ui.Fill(1))
	c.opts = ui.Column(ui.Row(c.tell, c.as), c.note)
	c.btns = ui.Row(c.yes, c.maybe, c.no, c.decline)
	c.root = ui.Column(c.what, c.when, c.who, c.opts, c.state, c.btns, ui.Row(c.calendar, c.more))
	c.root.SetBorder(true, "Calendar invitation")
	c.root.SetHidden(true)
	return c
}

func (c *inviteBox) clear() {
	c.gen++
	c.inv = mailcore.Invite{}
	c.sending = false
	c.root.SetHidden(true)
}

// show asks for m's invitation when it carries one.
func (c *inviteBox) show(m mailcore.Message) {
	c.clear()
	if !mailcore.HasInvitePart(m) {
		return
	}
	u, gen, id := c.r.u, c.gen, m.ID
	u.async(func() (any, error) {
		inv, err := u.cli.Invite(id)
		if err != nil || inv == nil {
			return nil, err
		}
		idents, _ := u.cli.Identities("")
		return struct {
			inv    mailcore.Invite
			idents []mailcore.Identity
		}{*inv, idents}, nil
	}, func(v any, err error) {
		if gen != c.gen || err != nil || v == nil {
			return
		}
		l := v.(struct {
			inv    mailcore.Invite
			idents []mailcore.Identity
		})
		c.idents, c.asIdent = l.idents, 0
		c.note.SetText("")
		c.tell.SetChecked(true)
		c.set(l.inv)
	})
}

// set fills the card from inv.
func (c *inviteBox) set(inv mailcore.Invite) {
	c.inv = inv
	compact := c.r.u.prefs.InviteCompact
	c.what.SetText(mailwords.Heading(inv) + ": " + mailwords.Summary(inv))
	c.when.SetText(mailwords.When(inv, time.Local))
	c.who.SetText(mailwords.Who(inv))
	c.who.SetHidden(compact)
	state := mailwords.State(inv, time.Now())
	if inv.Note != "" {
		state += " " + inv.Note
	}
	c.state.SetText(state)
	c.more.SetTitle("Less")
	if compact {
		c.more.SetTitle("More")
	}
	c.calendar.SetHidden(!mailwords.CanOpenInCalendar(inv))
	needs := inv.NeedsReply()
	counter := inv.Method == "COUNTER" && inv.Answer != "DECLINECOUNTER"
	c.btns.SetHidden(!needs && !counter)
	for _, b := range []struct {
		btn *widgets.Button
		ps  string
	}{{c.yes, mailcore.PartStatAccepted}, {c.maybe, mailcore.PartStatTentative}, {c.no, mailcore.PartStatDeclined}} {
		// the answer already given is not offered again
		b.btn.SetHidden(!needs)
		b.btn.SetDisabled(!needs || c.sending || inv.Answer == b.ps)
	}
	c.decline.SetHidden(!counter)
	c.decline.SetDisabled(c.sending)
	pick := needs && inv.You == "" && len(c.idents) > 1
	c.as.SetHidden(!pick)
	if pick {
		c.as.SetTitle("Answer as " + c.idents[c.asIdent].DisplayFrom() + "  ▾")
	}
	c.tell.SetHidden(!needs)
	c.opts.SetHidden(compact || !needs && !counter)
	c.root.SetHidden(false)
}

func (c *inviteBox) chooseIdentity() {
	var items []widgets.MenuItem
	for i, id := range c.idents {
		i := i
		items = append(items, widgets.MenuItem{Title: id.DisplayFrom(), Run: func() {
			c.asIdent = i
			c.set(c.inv)
		}})
	}
	widgets.ShowMenu(c.r.u.app, items, ui.Below(c.as))
}

// answer sends ps (or, with Tell the organizer off, only keeps it).
func (c *inviteBox) answer(ps string) {
	u, m, inv, gen := c.r.u, c.r.msg, c.inv, c.gen
	if m.ID == "" || c.sending {
		return
	}
	ans := mailcore.InviteAnswer{PartStat: ps, Comment: strings.TrimSpace(c.note.Text())}
	if ps != "DECLINECOUNTER" && !c.tell.Hidden() && !c.tell.Checked() {
		ans.NoSend = true
	}
	if !c.as.Hidden() && c.asIdent >= 0 && c.asIdent < len(c.idents) {
		ans.IdentityID = c.idents[c.asIdent].ID
	}
	c.sending = true
	c.set(inv)
	c.state.SetText(mailwords.Sending(ps, ans.NoSend, inv))
	u.async(func() (any, error) { return u.cli.AnswerInvite(m.ID, ans) }, func(v any, err error) {
		if gen != c.gen {
			return
		}
		c.sending = false
		if err != nil {
			c.set(inv)
			u.warn("Invitation", "Your answer was not sent.\n\n"+err.Error())
			return
		}
		got := v.(mailcore.Invite)
		c.note.SetText("")
		c.set(got)
		u.say(mailwords.Answered(ps, ans.NoSend, got))
	})
}

// openInCalendar hands the event to the desktop's calendar application.
func (c *inviteBox) openInCalendar() {
	u, inv := c.r.u, c.inv
	if inv.MessageID == "" || inv.PartID == "" {
		return
	}
	u.async(func() (any, error) { return u.cli.OpenPart(inv.MessageID, inv.PartID) }, func(_ any, err error) {
		if err != nil {
			u.warn("Open in Calendar", err.Error())
			return
		}
		u.say("Opened “" + inv.Summary + "” in your calendar application")
	})
}
