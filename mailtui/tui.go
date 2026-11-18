// Package mailtui is comms-mail's terminal front end, on goframework.io's
// terminal-ui. It is a client of comms-maild over the same socket and the
// same API (mailcore.Mail) as the desktop window: everything it shows came
// from a call, everything it changes is a call, and a change made in the
// window shows here as it is made (the daemon's events), and the other way
// round.
//
// It is meant for a whole day over ssh, as mutt and aerc are: keyboard
// first, their keys where they have them (j and k, Enter, r, R, f, d, s,
// /, ?), every command in the help screen (?) and the command palette
// (Ctrl+K).
//
// Three screens: the index (the folders, the messages), the reader (one
// message, its attachments) and Write. Accounts are a dialog.
package mailtui

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/codemodify/comms-mail/mailcore"
	colors "goframework.io/terminal-colors"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// UI is the whole terminal front end. Its widgets belong to the app's
// goroutine: what arrives from the daemon is handed to it with App.Do.
type UI struct {
	app *ui.App
	cli *mailcore.Client

	root   *ui.Flex // holds the screen showing, then the bars
	screen ui.Widget

	// the index
	index    *ui.Flex
	folders  *widgets.List
	messages *widgets.Table
	heading  *widgets.Label
	undoBar  *widgets.Label
	status   *widgets.StatusBar

	reader *reader
	writer *writer

	// what the index shows; the UI goroutine's alone
	accounts   []mailcore.Account
	folderRows []folderRow
	folder     mailcore.Folder
	rows       []mailcore.Message
	query      string // the search showing, "" for none
	everywhere bool   // the search is of every folder
	unread     map[mailcore.FolderID]int
	pending    []mailcore.Pending
	note       string // the status bar's last word, until the next

	mu sync.Mutex
	up bool // comms-maild answers
}

// folderRow is a row of the folder list: an account's heading, or a folder
// under it.
type folderRow struct {
	account mailcore.Account // a heading when folder.ID is ""
	folder  mailcore.Folder
	depth   int
}

const (
	folderWidth = 30
	// Columns of the message list.
	colFlags, colDate, colFrom, colSubject = 0, 1, 2, 3
)

// New builds the terminal UI over a connected client, in app.
func New(app *ui.App, cli *mailcore.Client) *UI {
	u := &UI{app: app, cli: cli, up: true, unread: map[mailcore.FolderID]int{}}
	u.build()
	return u
}

// Root is the UI's widget, to run in the app.
func (u *UI) Root() ui.Widget { return u.root }

func (u *UI) build() {
	u.folders = widgets.NewList(0, u.paintFolder)
	u.folders.SetBorder(true, "Folders")
	u.folders.SetWidth(ui.Cells(folderWidth))
	u.folders.SetName("folders")
	u.folders.OnActivate(func(i int) { u.openFolderRow(i, true) })

	u.messages = widgets.NewTable([]widgets.Column{
		{Title: "", Width: ui.Cells(3)},
		{Title: "Date", Width: ui.Cells(12)},
		{Title: "From", Width: ui.Cells(24)},
		{Title: "Subject", Width: ui.Fill(1)},
	}, 0, u.cell)
	u.messages.SetBorder(true, "")
	u.messages.SetName("messages")
	u.messages.SetHeight(ui.Fill(1))
	u.messages.SetRowStyle(u.rowStyle)
	u.messages.OnActivate(func(int) { u.openSelected() })
	u.messages.OnSelect(func(int) { u.drawStatus() })

	u.heading = widgets.NewLabel("")
	u.heading.SetTruncate(widgets.TruncateEnd)
	u.undoBar = widgets.NewLabel("")
	u.undoBar.SetTone(widgets.ToneAccent)
	u.undoBar.SetHidden(true)

	right := ui.Column(u.heading, u.messages, u.undoBar)
	right.SetWidth(ui.Fill(1))
	u.index = ui.Row(u.folders, right)
	u.index.SetHeight(ui.Fill(1))
	u.index.SetName("index")

	u.status = widgets.NewStatusBar()
	u.screen = u.index
	u.root = ui.Column(u.index, u.status)
	u.root.SetWidth(ui.Fill(1))
	u.root.SetHeight(ui.Fill(1))

	u.reader = newReader(u)
	u.writer = newWriter(u)

	// mutt's and aerc's j and k beside the arrows, in every list
	for _, prefix := range []string{"table", "list"} {
		u.app.Bind(prefix+".down", "down", "j")
		u.app.Bind(prefix+".up", "up", "k")
		u.app.Bind(prefix+".first", "home", "g")
		u.app.Bind(prefix+".last", "end", "G")
	}
	for _, command := range []ui.Command{
		{Name: "mail.help", Title: "Keys and commands", Keys: []string{"?", "f1"}, Run: u.showHelp},
		{Name: "mail.quit", Title: "Quit", Keys: []string{"q"}, Run: u.quit},
		{Name: "mail.focusFolders", Title: "Folders", Keys: []string{"c"}, Run: func() { u.folders.Focus() }},
		{Name: "mail.switchPane", Title: "Folders or messages", Keys: []string{"tab"}, Hidden: true, Run: u.switchPane},
		{Name: "mail.compose", Title: "Write", Keys: []string{"m", "C"}, Run: func() { u.writer.open(mailcore.Message{}, "", "") }},
		{Name: "mail.reply", Title: "Reply", Keys: []string{"r"}, Run: func() { u.prepare(mailcore.PrepareReply) }},
		{Name: "mail.replyAll", Title: "Reply to all", Keys: []string{"R"}, Run: func() { u.prepare(mailcore.PrepareReplyAll) }},
		{Name: "mail.forward", Title: "Forward", Keys: []string{"f"}, Run: func() { u.prepare(mailcore.PrepareForward) }},
		{Name: "mail.delete", Title: "Delete", Keys: []string{"d", "delete"}, Run: u.deleteSelected},
		{Name: "mail.archive", Title: "Archive", Keys: []string{"a"}, Run: func() { u.moveToKind(mailcore.FolderArchive, "Archive", "Archived") }},
		{Name: "mail.junk", Title: "Junk", Keys: []string{"!"}, Run: func() { u.moveToKind(mailcore.FolderJunk, "Junk", "Moved to Junk") }},
		{Name: "mail.move", Title: "Move to…", Keys: []string{"s"}, Run: u.moveSelected},
		{Name: "mail.undo", Title: "Undo", Keys: []string{"u", "ctrl+z"}, Run: u.undo},
		{Name: "mail.read", Title: "Read or unread", Keys: []string{"N"}, Run: u.toggleRead},
		{Name: "mail.star", Title: "Star", Keys: []string{"F"}, Run: u.toggleStar},
		{Name: "mail.search", Title: "Search this folder", Keys: []string{"/"}, Run: func() { u.askSearch(false) }},
		{Name: "mail.searchAll", Title: "Search every folder", Keys: []string{"\\"}, Run: func() { u.askSearch(true) }},
		{Name: "mail.clearSearch", Title: "Clear the search", Keys: []string{"escape"}, Hidden: true, Run: u.clearSearch},
		{Name: "mail.fetch", Title: "Get messages", Keys: []string{"$", "f5"}, Run: u.fetch},
		{Name: "mail.accounts", Title: "Accounts", Keys: []string{"A"}, Run: u.showAccounts},
		{Name: "mail.palette", Title: "Command palette", Keys: []string{"ctrl+k"}, Hidden: true, Run: func() { widgets.OpenCommandPalette(u.app) }},
		// the window's keys a terminal has too (the owner signed the
		// window off, 2026-11-17): Ctrl+F searches, Ctrl+U the source,
		// # deletes, E reads
		{Name: "mail.searchWindow", Title: "Search this folder", Keys: []string{"ctrl+f"}, Hidden: true, Run: func() { u.askSearch(false) }},
		{Name: "mail.source", Title: "Message Source", Keys: []string{"ctrl+u"}, Run: u.showSource},
		{Name: "mail.deleteHash", Title: "Delete", Keys: []string{"#"}, Hidden: true, Run: u.deleteSelected},
		{Name: "mail.open", Title: "Read it", Keys: []string{"e"}, Hidden: true, Run: u.openSelected},
	} {
		u.index.AddCommand(command)
	}
	for _, c := range u.folderCommands() {
		u.index.AddCommand(ui.Command{Name: c.name, Title: c.title, Run: c.run})
	}
}

// Start connects the events, shows what the daemon has and puts the cursor
// in the message list. It runs on the app's goroutine (App.Do).
func (u *UI) Start() {
	// events from now on, then everything read: the client was connected
	// before this handler was set, and a change told meanwhile shows all
	// the same
	u.cli.OnEvent(u.onEvent)
	u.cli.AutoReconnect(func(up bool) {
		u.mu.Lock()
		u.up = up
		u.mu.Unlock()
		u.app.Do(func() {
			if up {
				u.reloadAll()
			}
			u.drawStatus()
		})
	})
	u.reloadAll()
	if waiting, err := u.cli.PendingRemovals(); err == nil {
		u.showPending(waiting)
	}
	u.messages.Focus()
	if len(u.accounts) == 0 {
		u.say("No account yet: A adds one.")
	}
}

// show puts screen in place of the one showing.
func (u *UI) show(screen ui.Widget) {
	if screen == u.screen {
		return
	}
	u.root.Remove(u.screen)
	u.root.Remove(u.status)
	u.root.Add(screen)
	u.root.Add(u.status)
	u.screen = screen
}

// showIndex goes back to the index, its list focused.
func (u *UI) showIndex() {
	u.show(u.index)
	u.messages.Focus()
	u.drawStatus()
}

func (u *UI) quit() { u.app.Quit() }

func (u *UI) switchPane() {
	if u.folders.HasFocus() {
		u.messages.Focus()
	} else {
		u.folders.Focus()
	}
}

// async runs work off the app's goroutine, then done on it.
func (u *UI) async(work func() (any, error), done func(any, error)) {
	go func() {
		v, err := work()
		u.app.Do(func() { done(v, err) })
	}()
}

// say puts a word in the status bar until the next.
func (u *UI) say(text string) {
	u.note = text
	u.drawStatus()
}

// fail says what went wrong, in the daemon's words, and rings the bell.
func (u *UI) fail(what string, err error) {
	if mailcore.IsLocked(err) {
		u.unlockSecrets(nil)
		return
	}
	u.say(what + ": " + err.Error())
	u.app.Bell()
}

// ------------------------------------------------------------- events

func (u *UI) onEvent(ev mailcore.Event) {
	switch ev.Method {
	case mailcore.EventChanged, mailcore.EventFetched, mailcore.EventSynced:
		u.app.Do(func() {
			u.reloadFolders()
			u.reloadMessages()
		})
	case mailcore.EventProgress:
		if ev.Title != "" {
			u.app.Do(func() { u.say(ev.Title) })
		}
	case mailcore.EventNotify:
		u.app.Do(func() {
			text := ev.Title
			if ev.Body != "" {
				text += ": " + ev.Body
			}
			if text == "" {
				text = "New mail"
			}
			u.say(text)
			u.app.Bell()
		})
	case mailcore.EventPending:
		u.app.Do(func() {
			u.showPending(ev.Pending)
			switch ev.Reason {
			case mailcore.PendingFailed:
				u.fail(ev.Title, fmt.Errorf("%s", ev.Body))
			case mailcore.PendingCommitted:
				u.say(ev.Title)
			case mailcore.PendingUndone:
				u.say("Undone: " + ev.Title)
			}
		})
	}
}

// ------------------------------------------------------------- loading

func (u *UI) reloadAll() {
	u.reloadFolders()
	u.reloadMessages()
	u.drawStatus()
}

// reloadFolders reads the accounts, their folders and the unread counts.
func (u *UI) reloadFolders() {
	accounts, err := u.cli.Accounts()
	if err != nil {
		u.fail("Accounts", err)
		return
	}
	u.accounts = accounts
	var rows []folderRow
	for _, a := range accounts {
		folders, err := u.cli.ListFolders(a.ID)
		if err != nil {
			continue
		}
		rows = append(rows, folderRow{account: a})
		rows = append(rows, orderFolders(folders)...)
	}
	if counts, _, err := u.cli.UnreadAll(); err == nil {
		u.unread = counts
	}
	keep := u.folder.ID
	// The cursor stays on the row it was on (a refresh, as mail is
	// fetched or a move lands, must not take it back to the open folder
	// while one is choosing another: e2e TestSmoke's flake, 2026-11-15).
	cursor := -1
	if i := u.folders.Selected(); i >= 0 && i < len(u.folderRows) {
		was := u.folderRows[i]
		for j, r := range rows {
			if r.folder.ID == was.folder.ID && r.account.ID == was.account.ID {
				cursor = j
				break
			}
		}
	}
	u.folderRows = rows
	u.folders.SetCount(len(rows))
	at := -1
	for i, r := range rows {
		if r.folder.ID != "" && r.folder.ID == keep {
			at = i
		}
	}
	if at < 0 {
		// the first Inbox, else the first folder
		for i, r := range rows {
			if r.folder.ID != "" && (at < 0 || r.folder.Kind == mailcore.FolderInbox && rows[at].folder.Kind != mailcore.FolderInbox) {
				at = i
			}
		}
		if at >= 0 {
			u.folder = rows[at].folder
		} else {
			u.folder = mailcore.Folder{}
		}
	}
	if cursor >= 0 {
		u.folders.SetSelected(cursor)
	} else if at >= 0 {
		u.folders.SetSelected(at)
	}
}

// orderFolders is an account's folders as the sidebar lists them: the
// special ones first (Inbox, Drafts, Sent, Archive, Junk, Trash), then the
// others by name, each followed by those under it, indented.
func orderFolders(folders []mailcore.Folder) []folderRow {
	children := map[mailcore.FolderID][]mailcore.Folder{}
	known := map[mailcore.FolderID]bool{}
	for _, f := range folders {
		known[f.ID] = true
	}
	for _, f := range folders {
		if f.Virtual {
			continue
		}
		parent := f.Parent
		if !known[parent] {
			parent = ""
		}
		children[parent] = append(children[parent], f)
	}
	rank := map[mailcore.FolderKind]int{mailcore.FolderInbox: 0, mailcore.FolderDrafts: 1, mailcore.FolderSent: 2,
		mailcore.FolderArchive: 3, mailcore.FolderJunk: 4, mailcore.FolderTrash: 5, mailcore.FolderCustom: 6}
	var out []folderRow
	var walk func(parent mailcore.FolderID, depth int)
	walk = func(parent mailcore.FolderID, depth int) {
		list := children[parent]
		sort.SliceStable(list, func(i, j int) bool {
			ri, rj := rank[list[i].Kind], rank[list[j].Kind]
			if depth > 0 || ri == rj {
				return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
			}
			return ri < rj
		})
		for _, f := range list {
			out = append(out, folderRow{folder: f, depth: depth})
			walk(f.ID, depth+1)
		}
	}
	walk("", 0)
	return out
}

// reloadMessages reads the list of the folder showing, or the search's.
func (u *UI) reloadMessages() {
	var (
		rows []mailcore.Message
		err  error
	)
	switch {
	case u.query != "" && u.everywhere:
		rows, err = u.cli.Search(mailcore.SearchQuery{Filter: mailcore.Filter{Query: u.query}})
	case u.folder.ID == "":
		rows = nil
	default:
		rows, err = u.cli.ListMessages(u.folder.ID, mailcore.Filter{Query: u.query})
	}
	if err != nil {
		u.fail("Messages", err)
		return
	}
	// newest first, as every mail client lists them
	slices.SortStableFunc(rows, func(a, b mailcore.Message) int { return b.Date.Compare(a.Date) })
	selected := u.selectedID()
	u.rows = rows
	u.messages.SetCount(len(rows))
	if i := slices.IndexFunc(rows, func(m mailcore.Message) bool { return m.ID == selected }); i >= 0 {
		u.messages.SetSelected(i)
	}
	u.drawHeading()
	u.drawStatus()
}

// openFolderRow shows the folder of row i; with focus, the message list
// takes the focus.
func (u *UI) openFolderRow(i int, focus bool) {
	if i < 0 || i >= len(u.folderRows) || u.folderRows[i].folder.ID == "" || u.folderRows[i].folder.NoSelect {
		return
	}
	u.folder = u.folderRows[i].folder
	u.query, u.everywhere = "", false
	u.messages.SetSelected(0)
	u.reloadMessages()
	go u.cli.FocusFolder(u.folder.ID) // IDLE on it
	if focus {
		u.messages.Focus()
	}
}

// ------------------------------------------------------------- drawing

func (u *UI) paintFolder(painter *ui.Painter, i int, style ui.Style) {
	if i < 0 || i >= len(u.folderRows) {
		return
	}
	r := u.folderRows[i]
	theme := painter.Theme()
	if r.folder.ID == "" {
		heading := withGround(theme.Muted, style)
		painter.Text(1, 0, accountTitle(r.account), heading)
		return
	}
	x := 2 + 2*r.depth
	name := r.folder.Name
	if r.folder.ID == u.folder.ID {
		name = "▸ " + name
	}
	x += painter.Text(x, 0, name, style)
	if n := u.unread[r.folder.ID]; n > 0 {
		bold := style
		bold.Attributes |= colors.Bold
		painter.Text(x, 0, fmt.Sprintf(" (%d)", n), bold)
	}
}

// accountTitle is an account as the sidebar names it: its name, else its
// address.
func accountTitle(a mailcore.Account) string {
	if strings.TrimSpace(a.Name) != "" {
		return a.Name
	}
	return a.Address
}

// cell is a message list cell's text.
func (u *UI) cell(row, column int) string {
	if row < 0 || row >= len(u.rows) {
		return ""
	}
	m := u.rows[row]
	switch column {
	case colFlags:
		return flags(m)
	case colDate:
		return mailcore.FormatDate(m.Date, u.app.Now())
	case colFrom:
		if u.folder.Kind == mailcore.FolderSent || u.folder.Kind == mailcore.FolderDrafts {
			return "To " + mailcore.DisplayName(mailcore.FirstAddr(m.To))
		}
		return mailcore.DisplayName(m.From)
	case colSubject:
		if m.Subject == "" {
			return "(no subject)"
		}
		return m.Subject
	}
	return ""
}

// flags are a message's marks, mutt's way: N new, * starred, + an
// attachment, r answered.
func flags(m mailcore.Message) string {
	b := []byte("   ")
	if !m.Read {
		b[0] = 'N'
	} else if m.Answered {
		b[0] = 'r'
	}
	if m.Starred {
		b[1] = '*'
	}
	if m.HasAttach {
		b[2] = '+'
	}
	return string(b)
}

// rowStyle draws unread messages bold.
func (u *UI) rowStyle(row int, style ui.Style) ui.Style {
	if row >= 0 && row < len(u.rows) && !u.rows[row].Read {
		style.Attributes |= colors.Bold
	}
	return style
}

// withGround is role's colours on the row's ground, so a selected row
// stays one band.
func withGround(role, row ui.Style) ui.Style {
	role.Background = row.Background
	return role
}

func (u *UI) drawHeading() {
	switch {
	case u.query != "" && u.everywhere:
		u.heading.SetText(fmt.Sprintf(" Search of every folder: %q · %s · Escape clears", u.query, count(len(u.rows), "message")))
	case u.query != "":
		u.heading.SetText(fmt.Sprintf(" %s: %q · %s · Escape clears", u.folder.Name, u.query, count(len(u.rows), "message")))
	case u.folder.ID == "":
		u.heading.SetText(" No folder")
	default:
		u.heading.SetText(fmt.Sprintf(" %s · %s", u.folder.Name, count(len(u.rows), "message")))
	}
}

func (u *UI) drawStatus() {
	u.mu.Lock()
	up := u.up
	u.mu.Unlock()
	if !up {
		u.status.SetLeft("comms-maild is not answering — reconnecting…")
		u.status.SetRight("")
		return
	}
	left := u.note
	if left == "" && u.folder.ID != "" {
		left = u.folder.Name
		if n := u.unread[u.folder.ID]; n > 0 {
			left += fmt.Sprintf(" · %d unread", n)
		}
	}
	u.status.SetLeft(left)
	u.status.SetRight("? keys   m write   / search   A accounts   q quit")
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// ------------------------------------------------------------- selection

func (u *UI) selectedID() mailcore.MessageID {
	if m, ok := u.selected(); ok {
		return m.ID
	}
	return ""
}

func (u *UI) selected() (mailcore.Message, bool) {
	i := u.messages.Selected()
	if i < 0 || i >= len(u.rows) {
		return mailcore.Message{}, false
	}
	return u.rows[i], true
}

// current is the message acted on: the one read, else the one selected.
func (u *UI) current() (mailcore.Message, bool) {
	if u.screen == u.reader.root && u.reader.msg.ID != "" {
		return u.reader.msg, true
	}
	return u.selected()
}

// openSelected opens the selected message in the reader.
func (u *UI) openSelected() {
	if m, ok := u.selected(); ok {
		if m.Folder != "" && u.folder.Kind == mailcore.FolderDrafts {
			u.openDraft(m)
			return
		}
		u.reader.open(m)
	}
}

// step selects the message by in the list (the next one with 1) and
// returns it.
func (u *UI) step(by int) (mailcore.Message, bool) {
	i := u.messages.Selected() + by
	if i < 0 || i >= len(u.rows) {
		return mailcore.Message{}, false
	}
	u.messages.SetSelected(i)
	return u.rows[i], true
}

// ------------------------------------------------------------- actions

// remove has comms-maild move (dest) or delete (dest "") the message acted
// on, after the undo window: it leaves every list at once.
func (u *UI) remove(m mailcore.Message, dest mailcore.FolderID, what, done string) {
	reading := u.screen == u.reader.root
	if _, err := u.cli.Remove([]mailcore.MessageID{m.ID}, dest, what, done, 0); err != nil {
		u.fail(what, err)
		return
	}
	if reading {
		// on to the next message, as mutt's pager does
		u.reloadMessages()
		if next, ok := u.selected(); ok {
			u.reader.open(next)
		} else {
			u.showIndex()
		}
		return
	}
	u.reloadMessages()
}

func (u *UI) deleteSelected() {
	m, ok := u.current()
	if !ok {
		return
	}
	u.remove(m, "", "Delete", "Deleted")
}

// moveToKind moves the message acted on to its account's folder of kind.
func (u *UI) moveToKind(kind mailcore.FolderKind, what, done string) {
	m, ok := u.current()
	if !ok {
		return
	}
	dest, ok := mailcore.SpecialFolderClient(u.cli, m.AccountID, kind)
	if !ok {
		u.say(m.AccountID + " has no " + kind.String() + " folder")
		u.app.Bell()
		return
	}
	u.remove(m, dest.ID, what, done)
}

// moveSelected asks which folder, then moves.
func (u *UI) moveSelected() {
	m, ok := u.current()
	if !ok {
		return
	}
	folders, err := u.cli.ListFolders(m.AccountID)
	if err != nil {
		u.fail("Move", err)
		return
	}
	rows := orderFolders(folders)
	var items []widgets.MenuItem
	for _, r := range rows {
		r := r
		if r.folder.ID == m.Folder || r.folder.NoSelect {
			continue
		}
		items = append(items, widgets.MenuItem{Title: strings.Repeat("  ", r.depth) + r.folder.Name, Run: func() {
			u.remove(m, r.folder.ID, "Move", "Moved to "+r.folder.Name)
		}})
	}
	widgets.ShowMenu(u.app, items, ui.Centered())
}

func (u *UI) undo() {
	if len(u.pending) == 0 {
		u.say("Nothing to undo")
		return
	}
	p := u.pending[len(u.pending)-1]
	if _, err := u.cli.Undo(p.ID); err != nil {
		u.fail("Undo", err)
		return
	}
	u.showPending(nil)
	u.reloadMessages()
	if i := slices.IndexFunc(u.rows, func(m mailcore.Message) bool { return slices.Contains(p.IDs, m.ID) }); i >= 0 {
		u.messages.SetSelected(i)
	}
}

// showPending shows the removal comms-maild holds, the newest, with its Undo.
func (u *UI) showPending(waiting []mailcore.Pending) {
	u.pending = waiting
	if len(waiting) == 0 {
		u.undoBar.SetHidden(true)
		return
	}
	p := waiting[len(waiting)-1]
	text := p.Done
	if len(p.IDs) > 1 {
		text = fmt.Sprintf("%s · %d messages", p.Done, len(p.IDs))
	}
	u.undoBar.SetText(" " + text + " · u to undo")
	u.undoBar.SetHidden(false)
}

func (u *UI) toggleRead() {
	m, ok := u.current()
	if !ok {
		return
	}
	read := !m.Read
	if err := u.cli.SetFlags(m.ID, mailcore.FlagPatch{Read: &read}); err != nil {
		u.fail("Read", err)
		return
	}
	u.reloadMessages()
}

func (u *UI) toggleStar() {
	m, ok := u.current()
	if !ok {
		return
	}
	starred := !m.Starred
	if err := u.cli.SetFlags(m.ID, mailcore.FlagPatch{Starred: &starred}); err != nil {
		u.fail("Star", err)
		return
	}
	u.reloadMessages()
	if u.screen == u.reader.root {
		u.reader.msg.Starred = starred
		u.reader.drawHeaders()
	}
}

func (u *UI) askSearch(everywhere bool) {
	title := "Search " + u.folder.Name
	if everywhere {
		title = "Search every folder"
	}
	u.prompt(title, u.query, func(query string) {
		u.query, u.everywhere = query, everywhere
		u.messages.SetSelected(0)
		u.reloadMessages()
		u.messages.Focus()
	})
}

func (u *UI) clearSearch() {
	if u.query == "" {
		return
	}
	u.query, u.everywhere = "", false
	u.reloadMessages()
}

// fetch gets new mail for every account, in the background.
func (u *UI) fetch() {
	u.say("Getting messages…")
	u.async(func() (any, error) { return u.cli.Sync("") }, func(v any, err error) {
		if err != nil {
			u.fail("Get messages", err)
			return
		}
		res := v.(mailcore.SyncResult)
		switch {
		case res.Error != "":
			u.say("Get messages: " + res.Error)
		case res.New == 0:
			u.say("No new messages")
		default:
			u.say(count(res.New, "new message"))
		}
		u.reloadAll()
	})
}

// prepare starts a reply, a reply to all or a forward of the message acted
// on, as comms-maild writes them for every front end.
func (u *UI) prepare(kind string) {
	m, ok := u.current()
	if !ok {
		return
	}
	u.async(func() (any, error) { return u.cli.Prepare(kind, m.ID) }, func(v any, err error) {
		if err != nil {
			u.fail("Write", err)
			return
		}
		p := v.(mailcore.Prepared)
		u.writer.open(p.Message, p.ForwardOf, kind)
	})
}

// openDraft opens a draft in Write, to go on with it.
func (u *UI) openDraft(m mailcore.Message) {
	u.async(func() (any, error) {
		full, _, err := u.cli.GetMessage(m.ID)
		return full, err
	}, func(v any, err error) {
		if err != nil {
			u.fail("Draft", err)
			return
		}
		u.writer.openDraft(v.(mailcore.Message))
	})
}

// prompt asks for a line of text: Enter takes it, Escape cancels.
func (u *UI) prompt(title, value string, done func(string)) {
	field := widgets.NewInput("")
	field.SetWidth(ui.Cells(50))
	field.SetText(value)
	var dialog *widgets.Dialog
	field.OnSubmit(func(string) {
		typed := strings.TrimSpace(field.Text())
		dialog.Close()
		if typed != "" {
			done(typed)
		}
	})
	dialog = widgets.ShowDialog(u.app, title+" — Escape cancels", field)
	field.Focus()
}

// showText shows text in a dialog, scrolled, closed with Escape or Enter.
func (u *UI) showText(title, text string) {
	label := widgets.NewLabel(text)
	label.SetWrap(true)
	scroll := widgets.NewScrollView(label)
	scroll.SetWidth(ui.Cells(78))
	scroll.SetHeight(ui.Cells(min(22, strings.Count(text, "\n")+2)))
	var dialog *widgets.Dialog
	ok := widgets.NewButton("Close", func() { dialog.Close() })
	dialog = widgets.ShowDialog(u.app, title, scroll, ok)
	ok.Focus()
}
