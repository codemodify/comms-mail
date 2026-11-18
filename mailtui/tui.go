// Package mailtui is comms-mail's terminal front end, on goframework.io's
// terminal-ui. It is a client of comms-maild over the same socket and the
// same API (mailcore.Mail) as the desktop window: everything it shows came
// from a call, everything it changes is a call, and a change made in the
// window shows here as it is made (the daemon's events), and the other way
// round.
//
// It is the signed-off window in a terminal (the owner, 2026-11-18): the
// window's keys and only those (keys.go), its title bar's Menu, Fetch,
// Write and Search, its folder pane (the accounts, their folders, Tags,
// the Outbox), its message list, its reading pane and message tabs (four
// tabs each: Message, Security, Source, Markdown), its menus, its Search,
// Settings and Write, its status bar. Light (the default) or Dark.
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

	root   *ui.Flex // the screen showing, then the status bar
	screen ui.Widget

	// the main screen: the title bar, then the tabs (Mail, then each
	// message opened in a tab of its own)
	main                                   *ui.Flex
	menuBtn, fetchBtn, writeBtn, searchBtn *widgets.Button
	tabs                                   *widgets.Tabs
	opened                                 []*reader // the message tabs, in order after Mail

	// the Mail tab
	index    *ui.Flex
	folders  *widgets.List
	listCol  *ui.Flex
	messages *widgets.Table
	cards    *widgets.List
	undoBar  *ui.Flex
	undoText *widgets.Label
	preview  *reader
	panes    *ui.Flex
	status   *widgets.StatusBar

	writer *writer
	prefs  tuiPrefs

	// what the Mail tab shows; the UI goroutine's alone
	accounts      []mailcore.Account
	folderRows    []folderRow
	folder        mailcore.Folder
	tags          []mailcore.Tag
	filter        mailcore.Filter // the pins and the search's words
	searchAll     bool
	srv           serverSearch
	srvAdded      int
	rows          []mailcore.Message
	picked        []mailcore.MessageID // the selection, the primary last
	unread        map[mailcore.FolderID]int
	unreadAll     int
	muted         map[string]bool
	sortCol       int
	sortAsc       bool
	pending       []mailcore.Pending
	tagUndo       *tagUndo
	note          string // the status bar's first part, until the next
	online        bool
	backend       string
	queued        int
	version       string
	names         map[mailcore.FolderID]string
	afterAccounts func() // Settings › Accounts' table, while it shows

	mu sync.Mutex
	up bool // comms-maild answers
}

// The kinds of a folder pane row.
const (
	rowAccount = iota // an account, by its address
	rowFolder         // a folder of an account, a tag's folder, the Outbox
	rowTags           // the Tags heading
	rowPin            // Unread, Starred, Attachment: a filter on the list
)

// folderRow is a row of the folder pane.
type folderRow struct {
	kind    int
	account mailcore.Account
	folder  mailcore.Folder
	pin     string // rowPin: "unread", "starred", "attachment"
	label   string
	depth   int
	color   string
}

// The message list's columns, as the window's.
const (
	colStar, colAttach, colStatus, colTopic, colWho, colWhen = 0, 1, 2, 3, 4, 5
)

// colSort is each column's sort, mailcore's.
var colSort = [...]int{
	colStar:   mailcore.SortStarred,
	colAttach: mailcore.SortAttach,
	colStatus: mailcore.SortStatus,
	colTopic:  mailcore.SortSubject,
	colWho:    mailcore.SortWho,
	colWhen:   mailcore.SortDate,
}

const folderWidth = 30

// New builds the terminal UI over a connected client, in app.
func New(app *ui.App, cli *mailcore.Client) *UI {
	u := &UI{app: app, cli: cli, up: true, online: true, unread: map[mailcore.FolderID]int{},
		muted: map[string]bool{}, sortCol: colWhen, version: mailcore.Version, names: map[mailcore.FolderID]string{}}
	u.prefs = loadPrefs()
	u.applyTheme()
	u.build()
	return u
}

// Root is the UI's widget, to run in the app.
func (u *UI) Root() ui.Widget { return u.root }

func (u *UI) build() {
	u.menuBtn = widgets.NewButton("≡ Menu", u.openAppMenu)
	u.menuBtn.SetFlat(true)
	u.fetchBtn = widgets.NewButton("Fetch", u.fetch)
	u.fetchBtn.SetFlat(true)
	u.writeBtn = widgets.NewButton("Write", u.write)
	u.writeBtn.SetFlat(true)
	u.searchBtn = widgets.NewButton("Search", u.openSearch)
	u.searchBtn.SetFlat(true)
	top := ui.Row(u.menuBtn, u.fetchBtn, u.writeBtn, u.searchBtn)
	top.SetName("titlebar")

	u.folders = widgets.NewList(0, u.paintFolder)
	u.folders.SetBorder(true, "Folders")
	u.folders.SetWidth(ui.Cells(folderWidth))
	u.folders.SetName("folders")
	u.folders.OnSelect(func(i int) { u.selectFolderRow(i) })
	u.folders.OnActivate(func(i int) {
		u.selectFolderRow(i)
		u.listFocus()
	})

	u.messages = widgets.NewTable([]widgets.Column{
		colStar:   {Title: "★", Width: ui.Cells(1)},
		colAttach: {Title: "+", Width: ui.Cells(1)},
		colStatus: {Title: "●", Width: ui.Cells(1)},
		colTopic:  {Title: "Topic", Width: ui.Fill(1)},
		colWho:    {Title: "Who", Width: ui.Cells(16)},
		colWhen:   {Title: "When", Width: ui.Cells(10)},
	}, 0, u.cell)
	u.messages.SetName("messages")
	u.messages.SetHeight(ui.Fill(1))
	u.messages.SetRowStyle(u.rowStyle)
	u.messages.OnActivate(func(int) { u.openInTab() })
	u.messages.SetSelectionMode(widgets.SelectExtended)
	u.messages.OnSelect(func(i int) { u.cursorMoved(i) })
	u.messages.OnSelectionChange(func(rows []int) { u.selectionChanged(rows, u.cards) })
	u.messages.OnSort(func(column int) {
		if column == u.sortCol {
			u.sortAsc = !u.sortAsc
		} else {
			u.sortCol, u.sortAsc = column, column != colWhen
		}
		u.reloadMessages()
	})
	u.cards = widgets.NewList(0, u.paintCard)
	u.cards.SetName("cards")
	u.cards.SetHeight(ui.Fill(1))
	u.cards.OnActivate(func(int) { u.openInTab() })
	u.cards.SetSelectionMode(widgets.SelectExtended)
	u.cards.OnSelect(func(i int) { u.cursorMoved(i) })
	u.cards.OnSelectionChange(func(rows []int) { u.selectionChanged(rows, u.messages) })

	u.undoText = widgets.NewLabel("")
	u.undoText.SetTone(widgets.ToneAccent)
	undo := widgets.NewButton("Undo", u.undo)
	undo.SetName("undo")
	u.undoBar = ui.Row(u.undoText, undo)
	u.undoBar.SetHidden(true)

	u.listCol = ui.Column(u.messages, u.cards, u.undoBar)
	u.preview = newReader(u, false)
	u.index = ui.Row(u.folders)
	u.index.SetName("index")
	u.layoutPanes()

	u.tabs = widgets.NewTabs()
	u.tabs.AddTab("Mail", u.index)
	u.tabs.SetPinned(0, true)
	u.tabs.SetClosable(true)
	u.tabs.OnClose(func(i int) { u.closeTab(i) })
	u.tabs.SetHeight(ui.Fill(1))
	u.tabs.SetName("tabs")

	u.status = widgets.NewStatusBar()
	u.main = ui.Column(top, u.tabs)
	u.main.SetHeight(ui.Fill(1))
	u.main.SetName("main")
	u.screen = u.main
	u.root = ui.Column(u.main, u.status)
	u.root.SetWidth(ui.Fill(1))
	u.root.SetHeight(ui.Fill(1))

	u.writer = newWriter(u)
	u.bindKeys()
}

// layoutPanes lays the Mail tab out as View says: the list beside the
// reading pane (Vertical) or above it (Classic), the table or the cards,
// the density's borders.
func (u *UI) layoutPanes() {
	if u.panes != nil {
		u.index.Remove(u.panes)
	}
	u.listCol.Remove(u.messages)
	u.listCol.Remove(u.cards)
	u.listCol.Remove(u.undoBar)
	if u.prefs.Cards {
		u.listCol.Add(u.cards)
	} else {
		u.listCol.Add(u.messages)
	}
	u.listCol.Add(u.undoBar)
	if u.prefs.Classic {
		u.listCol.SetWidth(ui.Fill(1))
		u.listCol.SetHeight(ui.Fill(1))
		u.preview.root.SetWidth(ui.Fill(1))
		u.preview.root.SetHeight(ui.Fill(1))
		u.panes = ui.Column(u.listCol, u.preview.root)
	} else {
		// the list wider than the reading pane, as the window's
		u.listCol.SetWidth(ui.Fill(3))
		u.listCol.SetHeight(ui.Fill(1))
		u.preview.root.SetWidth(ui.Fill(2))
		u.preview.root.SetHeight(ui.Fill(1))
		u.panes = ui.Row(u.listCol, u.preview.root)
	}
	u.panes.SetWidth(ui.Fill(1))
	u.panes.SetHeight(ui.Fill(1))
	u.index.Add(u.panes)
	u.index.SetHeight(ui.Fill(1))
	// Density: Compact draws no frames, Default frames the panes, Relaxed
	// frames them with room inside.
	border := u.prefs.Density != densityCompact
	pad := ui.Edges{}
	if u.prefs.Density == densityRelaxed {
		pad = ui.Edges{Left: 1, Right: 1}
	}
	u.folders.SetBorder(border, "Folders")
	u.messages.SetBorder(border, "")
	u.cards.SetBorder(border, "")
	u.folders.SetPadding(pad)
	u.messages.SetPadding(pad)
	u.cards.SetPadding(pad)
	u.preview.setBorder(border, pad)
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
	if st, err := u.cli.Status(); err == nil {
		u.backend = st.Backend // Online, as the window starts
	}
	u.reloadAll()
	if waiting, err := u.cli.PendingRemovals(); err == nil {
		u.showPending(waiting)
	}
	u.listFocus()
	if len(u.accounts) == 0 {
		u.say("No account yet: Settings › Accounts › Add.")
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

// showIndex goes back to the main screen, the Mail tab's list focused.
func (u *UI) showIndex() {
	u.show(u.main)
	u.tabs.Select(0)
	u.listFocus()
	u.drawStatus()
}

// listFocus puts the focus in the message list (the table or the cards).
func (u *UI) listFocus() {
	if u.prefs.Cards {
		u.cards.Focus()
	} else {
		u.messages.Focus()
	}
}

func (u *UI) quit() {
	u.app.Quit()
}

// async runs work off the app's goroutine, then done on it.
func (u *UI) async(work func() (any, error), done func(any, error)) {
	go func() {
		v, err := work()
		u.app.Do(func() {
			if done != nil {
				done(v, err)
			}
		})
	}()
}

// say puts a word in the status bar's first part until the next, as the
// window's mark.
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

// warn says what went wrong in a dialog, as the window's widgets.Warn.
func (u *UI) warn(title, text string) {
	widgets.Confirm(u.app, title, text, []string{"OK"}, func(int) {})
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

// reloadFolders reads the accounts, their folders, the tags, the Outbox
// and the unread counts: the window's folder pane.
func (u *UI) reloadFolders() {
	accounts, err := u.cli.Accounts()
	if err != nil {
		u.fail("Accounts", err)
		return
	}
	u.accounts = accounts
	if tags, err := u.cli.Tags(); err == nil {
		u.tags = tags
	}
	if counts, total, err := u.cli.UnreadAll(); err == nil {
		u.unread, u.unreadAll = counts, total
	}
	var rows []folderRow
	for _, a := range accounts {
		folders, err := u.cli.ListFolders(a.ID)
		if err != nil {
			continue
		}
		for _, f := range folders {
			u.names[f.ID] = f.Name
		}
		rows = append(rows, folderRow{kind: rowAccount, account: a, label: a.Address})
		rows = append(rows, orderFolders(folders)...)
	}
	rows = append(rows, folderRow{kind: rowTags, label: "Tags"})
	for _, t := range u.tags {
		if pin, ok := systemPin(t.Name); ok {
			rows = append(rows, folderRow{kind: rowPin, pin: pin, label: t.Name, depth: 1, color: t.Color})
			continue
		}
		id := mailcore.TagFolderID(t.Name)
		rows = append(rows, folderRow{kind: rowFolder, depth: 1, label: t.Name, color: t.Color,
			folder: mailcore.Folder{ID: id, AccountID: mailcore.AccountTags, Name: t.Name, Kind: mailcore.FolderCustom, Virtual: true, Tag: t.Name}})
	}
	if vfs, err := u.cli.VirtualFolders(); err == nil {
		for _, f := range vfs {
			if f.ID == mailcore.FolderOutbox {
				rows = append(rows, folderRow{kind: rowFolder, folder: f, label: f.Name})
			}
		}
	}
	keep := u.folder.ID
	// The cursor stays on the row it was on (a refresh, as mail is
	// fetched or a move lands, must not take it back to the open folder
	// while one is choosing another: e2e TestSmoke's flake, 2026-11-15).
	cursor := -1
	if i := u.folders.Selected(); i >= 0 && i < len(u.folderRows) {
		was := u.folderRows[i]
		for j, r := range rows {
			if r.kind == was.kind && r.folder.ID == was.folder.ID && r.account.ID == was.account.ID && r.pin == was.pin {
				cursor = j
				break
			}
		}
	}
	u.folderRows = rows
	u.folders.SetCount(len(rows))
	at := -1
	for i, r := range rows {
		if r.kind == rowFolder && r.folder.ID != "" && r.folder.ID == keep {
			at = i
		}
	}
	if at < 0 {
		// the first Inbox, else the first folder
		for i, r := range rows {
			if r.kind == rowFolder && !r.folder.Virtual && (at < 0 || r.folder.Kind == mailcore.FolderInbox && rows[at].folder.Kind != mailcore.FolderInbox) {
				at = i
			}
		}
		if at >= 0 {
			u.folder = rows[at].folder
		} else {
			u.folder = mailcore.Folder{}
		}
	} else {
		u.folder = rows[at].folder
	}
	if cursor >= 0 {
		u.folders.SetSelected(cursor)
	} else if at >= 0 {
		u.folders.SetSelected(at)
	}
}

// systemPin is a system tag's pin on the list: Unread, Starred,
// Attachment.
func systemPin(name string) (string, bool) {
	switch p := strings.ToLower(strings.TrimSpace(name)); p {
	case "unread", "starred", "attachment":
		return p, true
	}
	return "", false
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
			out = append(out, folderRow{kind: rowFolder, folder: f, label: f.Name, depth: depth + 1})
			walk(f.ID, depth+1)
		}
	}
	walk("", 0)
	return out
}

// reloadMessages reads the list of the folder showing, or the search's,
// as the window's loadVisible: the server's hits merged in, muted threads
// hidden when View says so, threaded or sorted.
func (u *UI) reloadMessages() {
	var (
		rows []mailcore.Message
		err  error
	)
	kind := u.folder.Kind
	searching := u.searchAll && strings.TrimSpace(u.filter.Query) != ""
	switch {
	case searching:
		rows, err = u.cli.Search(mailcore.SearchQuery{Filter: u.filter})
		kind = mailcore.FolderInbox
	case u.folder.ID == "":
		rows = nil
	default:
		rows, err = u.cli.ListMessages(u.folder.ID, u.filter)
	}
	if err != nil {
		u.fail("Messages", err)
		return
	}
	rows, u.srvAdded = u.mergeServerHits(rows)
	u.maybeSearchServer()
	if ids, err := u.cli.MutedThreads(); err == nil {
		u.muted = map[string]bool{}
		for _, id := range ids {
			u.muted[id] = true
		}
	}
	if u.prefs.HideMuted && len(u.muted) > 0 {
		keep := rows[:0]
		for _, m := range rows {
			if m.ThreadID == "" || !u.muted[m.ThreadID] {
				keep = append(keep, m)
			}
		}
		rows = keep
	}
	if u.prefs.Threaded && !searching {
		rows = mailcore.GroupThreaded(rows, kind, colSort[u.sortCol], u.sortAsc)
	} else {
		mailcore.SortMessages(rows, colSort[u.sortCol], u.sortAsc, kind)
	}
	primary := u.primaryID()
	u.rows = rows
	u.messages.SetCount(len(rows))
	u.cards.SetCount(len(rows))
	u.messages.SetSortMark(u.sortCol, u.sortAsc)
	u.prunePicked()
	if i := slices.IndexFunc(rows, func(m mailcore.Message) bool { return m.ID == primary }); i >= 0 {
		u.setCursor(i)
	} else if len(rows) > 0 && u.cursor() >= len(rows) {
		u.setCursor(len(rows) - 1)
	}
	u.showPicked()
	u.showPreview()
	u.drawStatus()
}

// selectFolderRow is a row of the folder pane chosen: a folder shows, an
// account its Inbox, a pin toggles its filter.
func (u *UI) selectFolderRow(i int) {
	if i < 0 || i >= len(u.folderRows) {
		return
	}
	r := u.folderRows[i]
	switch r.kind {
	case rowPin:
		switch r.pin {
		case "unread":
			u.filter.Unread = !u.filter.Unread
		case "starred":
			u.filter.Starred = !u.filter.Starred
		case "attachment":
			u.filter.Attachment = !u.filter.Attachment
		}
		u.reloadMessages()
		return
	case rowAccount:
		if inbox, ok := mailcore.SpecialFolderClient(u.cli, r.account.ID, mailcore.FolderInbox); ok {
			u.openFolder(inbox)
		}
		return
	case rowFolder:
		if r.folder.NoSelect || r.folder.ID == u.folder.ID {
			return
		}
		u.openFolder(r.folder)
	}
}

// openFolder shows f's messages.
func (u *UI) openFolder(f mailcore.Folder) {
	u.folder = f
	u.searchAll = false
	u.picked = nil
	u.setCursor(0)
	u.reloadMessages()
	go u.cli.FocusFolder(f.ID) // IDLE on it
}

// ------------------------------------------------------------- drawing

func (u *UI) paintFolder(painter *ui.Painter, i int, style ui.Style) {
	if i < 0 || i >= len(u.folderRows) {
		return
	}
	r := u.folderRows[i]
	theme := painter.Theme()
	switch r.kind {
	case rowAccount, rowTags:
		heading := withGround(theme.Muted, style)
		heading.Attributes |= colors.Bold
		painter.Text(1, 0, r.label, heading)
		return
	case rowPin:
		on := r.pin == "unread" && u.filter.Unread || r.pin == "starred" && u.filter.Starred || r.pin == "attachment" && u.filter.Attachment
		mark := "  "
		if on {
			mark = "✓ "
		}
		painter.Text(1+2*r.depth, 0, mark+r.label, style)
		return
	}
	x := 1 + 2*r.depth
	name := r.label
	if r.folder.ID == u.folder.ID {
		name = "▸ " + name
	}
	text := name
	n := u.unread[r.folder.ID]
	if n > 0 {
		text = fmt.Sprintf("%s (%d)", name, n)
		bold := style
		bold.Attributes |= colors.Bold
		painter.Text(x, 0, text, bold)
		return
	}
	painter.Text(x, 0, text, style)
}

// cell is a message list cell's text: the window's marks and words.
func (u *UI) cell(row, column int) string {
	if row < 0 || row >= len(u.rows) {
		return ""
	}
	m := u.rows[row]
	switch column {
	case colStar:
		if m.Starred {
			return "★"
		}
	case colAttach:
		if m.HasAttach {
			return "+"
		}
	case colStatus:
		switch {
		case !m.Read:
			return "●"
		case m.Forwarded:
			return "→"
		case m.Answered:
			return "←"
		}
	case colTopic:
		sub := m.Subject
		if strings.TrimSpace(sub) == "" {
			sub = "(no subject)"
		}
		if m.ThreadID != "" && u.muted[m.ThreadID] {
			sub = "(muted) " + sub
		}
		return sub
	case colWho:
		who := m.Correspondent(u.listKind())
		if u.mixedFolders() {
			if name := u.names[m.Folder]; name != "" {
				who += "  ·  " + name
			}
		}
		return who
	case colWhen:
		return mailcore.FormatDate(m.Date, u.app.Now())
	}
	return ""
}

// paintCard is a message as Card view shows it: its marks, who and when,
// then its topic.
func (u *UI) paintCard(painter *ui.Painter, i int, style ui.Style) {
	if i < 0 || i >= len(u.rows) {
		return
	}
	style = u.rowStyle(i, style)
	marks := u.cell(i, colStar) + u.cell(i, colAttach) + u.cell(i, colStatus)
	line := fmt.Sprintf("%-3s %s · %s — %s", marks, u.cell(i, colWho), u.cell(i, colWhen), u.cell(i, colTopic))
	painter.Text(0, 0, line, style)
}

func (u *UI) listKind() mailcore.FolderKind {
	if u.searchAll && strings.TrimSpace(u.filter.Query) != "" {
		return mailcore.FolderInbox
	}
	return u.folder.Kind
}

// mixedFolders says the list holds more than one folder's messages.
func (u *UI) mixedFolders() bool {
	if len(u.rows) == 0 {
		return false
	}
	first := u.rows[0].Folder
	for _, m := range u.rows[1:] {
		if m.Folder != first {
			return true
		}
	}
	return false
}

// rowStyle draws unread messages bold (the list draws the rows selected).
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

// drawStatus is the window's status bar: "N unread · k selected" (or the
// last word said), "Folder · n shown", "Online · backend · n queued", and
// the version.
func (u *UI) drawStatus() {
	u.mu.Lock()
	up := u.up
	u.mu.Unlock()
	if !up {
		u.status.SetLeft("comms-maild is not answering — reconnecting…")
		u.status.SetRight("")
		return
	}
	first := u.note
	if first == "" {
		first = fmt.Sprintf("%d unread", u.unreadAll)
		if n := len(u.picked); n > 1 {
			first += fmt.Sprintf("  ·  %d selected", n)
		}
	}
	name := u.folder.Name
	if u.folder.Virtual {
		name = "Virtual · " + name
	}
	shown := fmt.Sprintf("%s  ·  %d shown", name, len(u.rows))
	if u.srvAdded > 0 {
		shown += fmt.Sprintf(" (%d from the server)", u.srvAdded)
	}
	u.status.SetLeft(first + "   " + shown)
	line := u.backend
	if line == "" {
		line = "comms-maild"
	}
	if ops, err := u.cli.Outbox(); err == nil && len(ops) > 0 {
		line += fmt.Sprintf(" · %d queued", len(ops))
	}
	state := "Online · "
	if !u.online {
		state = "Offline · "
	}
	u.status.SetRight(state + line + "   " + u.version)
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// ------------------------------------------------------------- selection

// cursor is the list's current row.
func (u *UI) cursor() int {
	if u.prefs.Cards {
		return u.cards.Selected()
	}
	return u.messages.Selected()
}

// setCursor moves the list's current row, in the table and the cards.
func (u *UI) setCursor(i int) {
	u.messages.SetSelected(i)
	u.cards.SetSelected(i)
}

// cursorMoved is the current row moved (a click, the arrows; with Shift
// or Ctrl too; the program's setCursor): the preview follows it, and a
// message selected alone, as the window's click, is marked read.
func (u *UI) cursorMoved(i int) {
	if i < 0 || i >= len(u.rows) {
		return
	}
	// the other view of the list (the table, or the cards) keeps the
	// same current row and selection
	if u.prefs.Cards && u.messages.Selected() != i {
		u.messages.SetSelected(i)
		u.messages.SetSelectedRows(u.cards.SelectedRows())
	} else if !u.prefs.Cards && u.cards.Selected() != i {
		u.cards.SetSelected(i)
		u.cards.SetSelectedRows(u.messages.SelectedRows())
	}
	u.markReadAlone(i)
	u.showPreview()
	u.drawStatus()
}

// selectionChanged is the rows selected changed in the list shown (the
// window's extended selection, terminal-ui-widgets' SelectExtended: a
// move or a click selects one row, Shift extends, Ctrl+Space and
// Ctrl+click toggle one, Ctrl+A every row); the other view of the list
// keeps the same. One message selected alone, as by a click, is marked
// read, as the window's click.
func (u *UI) selectionChanged(rows []int, other interface {
	SetSelected(int)
	SetSelectedRows([]int)
}) {
	cur := u.cursor()
	u.picked = u.picked[:0]
	primary := false
	for _, row := range rows {
		if row >= 0 && row < len(u.rows) {
			if row == cur {
				primary = true
				continue
			}
			u.picked = append(u.picked, u.rows[row].ID)
		}
	}
	if primary {
		u.picked = append(u.picked, u.rows[cur].ID)
	}
	other.SetSelected(cur)
	other.SetSelectedRows(rows)
	u.markReadAlone(cur)
	u.showPreview()
	u.drawStatus()
}

// markReadAlone marks message i read where it is selected alone (a click
// on it, a plain move to it), as the window does; not as a selection grows
// over it.
func (u *UI) markReadAlone(i int) {
	if i < 0 || i >= len(u.rows) || u.rows[i].Read {
		return
	}
	shown := u.messages.SelectedRows()
	if u.prefs.Cards {
		shown = u.cards.SelectedRows()
	}
	if len(shown) == 1 && shown[0] == i {
		read := true
		go u.cli.SetFlags(u.rows[i].ID, mailcore.FlagPatch{Read: &read})
	}
}

// showPicked draws the messages selected (picked) as such in both views
// of the list, after it was listed again.
func (u *UI) showPicked() {
	var rows []int
	for _, id := range u.picked {
		if i := slices.IndexFunc(u.rows, func(m mailcore.Message) bool { return m.ID == id }); i >= 0 {
			rows = append(rows, i)
		}
	}
	if len(rows) == 0 {
		return
	}
	slices.Sort(rows)
	u.messages.SetSelectedRows(rows)
	u.cards.SetSelectedRows(rows)
}

// prunePicked keeps only the selected messages still listed.
func (u *UI) prunePicked() {
	keep := u.picked[:0]
	for _, id := range u.picked {
		if slices.ContainsFunc(u.rows, func(m mailcore.Message) bool { return m.ID == id }) {
			keep = append(keep, id)
		}
	}
	u.picked = keep
}

func (u *UI) primaryID() mailcore.MessageID {
	if m, ok := u.selected(); ok {
		return m.ID
	}
	return ""
}

// selected is the list's current message.
func (u *UI) selected() (mailcore.Message, bool) {
	i := u.cursor()
	if i < 0 || i >= len(u.rows) {
		return mailcore.Message{}, false
	}
	return u.rows[i], true
}

// activeTab is the message tab showing, nil on Mail.
func (u *UI) activeTab() *reader {
	i := u.tabs.Selected()
	if u.screen != u.main || i <= 0 || i-1 >= len(u.opened) {
		return nil
	}
	return u.opened[i-1]
}

// current is the message acted on: the open tab's, else the list's
// current one.
func (u *UI) current() (mailcore.Message, bool) {
	if r := u.activeTab(); r != nil {
		return r.msg, true
	}
	return u.selected()
}

// ids are what an action applies to, as the window's: the open tab's
// message, else every selected message.
func (u *UI) ids() []mailcore.MessageID {
	if r := u.activeTab(); r != nil {
		return []mailcore.MessageID{r.msg.ID}
	}
	if len(u.picked) > 0 {
		return append([]mailcore.MessageID(nil), u.picked...)
	}
	if m, ok := u.selected(); ok {
		return []mailcore.MessageID{m.ID}
	}
	return nil
}

func (u *UI) messageByID(id mailcore.MessageID) (mailcore.Message, bool) {
	for _, m := range u.rows {
		if m.ID == id {
			return m, true
		}
	}
	for _, r := range u.opened {
		if r.msg.ID == id {
			return r.msg, true
		}
	}
	return mailcore.Message{}, false
}

// showPreview shows the current message in the reading pane.
func (u *UI) showPreview() {
	m, ok := u.selected()
	if !ok {
		u.preview.clear()
		return
	}
	if u.preview.msg.ID != m.ID {
		u.preview.open(m)
	} else {
		u.preview.msg.Read, u.preview.msg.Starred, u.preview.msg.Tags = m.Read, m.Starred, m.Tags
		u.preview.drawHeaders()
	}
}

// moveSel is n or p: the next or the previous message.
func (u *UI) moveSel(by int) {
	if u.activeTab() != nil {
		return
	}
	i := u.cursor() + by
	if i < 0 || i >= len(u.rows) {
		return
	}
	u.setCursor(i)
	u.cursorMoved(i)
}

// ------------------------------------------------------------- tabs

// openInTab is E, Return or Open in New Tab: the message in a tab of its
// own; a draft goes on in Write.
func (u *UI) openInTab() {
	if u.activeTab() != nil {
		return
	}
	m, ok := u.selected()
	if !ok {
		u.say("No message")
		return
	}
	if u.folder.Kind == mailcore.FolderDrafts && !u.searchAll {
		u.openDraft(m)
		return
	}
	for i, r := range u.opened {
		if r.msg.ID == m.ID {
			u.tabs.Select(i + 1)
			r.focus()
			return
		}
	}
	r := newReader(u, true)
	title := strings.TrimSpace(m.Subject)
	if title == "" {
		title = "(no subject)"
	}
	if len([]rune(title)) > 24 {
		title = string([]rune(title)[:23]) + "…"
	}
	u.opened = append(u.opened, r)
	u.tabs.AddTab(title, r.root)
	u.tabs.Select(len(u.opened))
	r.open(m)
	r.focus()
}

// closeTab closes tab i (Ctrl+W, its ×); Mail stays.
func (u *UI) closeTab(i int) {
	if i <= 0 || i-1 >= len(u.opened) {
		return
	}
	u.opened = append(u.opened[:i-1], u.opened[i:]...)
	u.tabs.RemoveTab(i)
	if u.tabs.Selected() == 0 {
		u.listFocus()
	}
}

// closeActiveTab is Ctrl+W.
func (u *UI) closeActiveTab() {
	if i := u.tabs.Selected(); i > 0 {
		u.closeTab(i)
	}
}

// ------------------------------------------------------------- actions

// removeLater has comms-maild move (dest) or delete (dest "") the
// messages acted on, after the undo window: they leave every list at once.
func (u *UI) removeLater(ids []mailcore.MessageID, dest mailcore.FolderID, what, done string) {
	if len(ids) == 0 {
		return
	}
	u.tagUndo = nil
	tab := u.activeTab()
	if _, err := u.cli.Remove(ids, dest, what, done, 0); err != nil {
		u.fail(what, err)
		return
	}
	if tab != nil {
		u.closeActiveTab()
	}
	u.picked = nil
	u.reloadMessages()
	if m, ok := u.selected(); ok {
		u.picked = []mailcore.MessageID{m.ID}
	}
}

func (u *UI) deleteSel() {
	u.removeLater(u.ids(), "", "Delete", "Deleted")
}

// accountID is the account acted on: the current message's, else the
// open folder's, else the first.
func (u *UI) accountID() string {
	if m, ok := u.current(); ok && m.AccountID != "" {
		return m.AccountID
	}
	if u.folder.AccountID != "" && u.folder.AccountID != mailcore.AccountTags && !u.folder.Virtual {
		return u.folder.AccountID
	}
	if len(u.accounts) > 0 {
		return u.accounts[0].ID
	}
	return ""
}

func (u *UI) junk() {
	ids := u.ids()
	if len(ids) == 0 {
		return
	}
	junk, ok := mailcore.SpecialFolderClient(u.cli, u.accountID(), mailcore.FolderJunk)
	if !ok {
		u.say("No Junk folder")
		return
	}
	u.removeLater(ids, junk.ID, "Junk", "Moved to Junk")
}

func (u *UI) archive() {
	ids := u.ids()
	if len(ids) == 0 {
		return
	}
	arch, ok := mailcore.SpecialFolderClient(u.cli, u.accountID(), mailcore.FolderArchive)
	if !ok {
		u.say("No Archives folder")
		return
	}
	u.removeLater(ids, arch.ID, "Archive", "Archived")
}

// moveTo moves the messages acted on to dest.
func (u *UI) moveTo(dest mailcore.Folder) {
	u.removeLater(u.ids(), dest.ID, "Move", "Moved to "+dest.Name)
}

func (u *UI) undo() {
	if t := u.tagUndo; t != nil && len(u.pending) == 0 {
		u.tagUndo = nil
		for id, tags := range t.before {
			tags := tags
			_ = u.cli.SetFlags(id, mailcore.FlagPatch{Tags: &tags})
		}
		u.showPending(nil)
		u.say("Undone: " + t.label)
		u.reloadMessages()
		return
	}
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
		u.setCursor(i)
		u.cursorMoved(i)
	}
}

// showPending shows the removal comms-maild holds, the newest, with its
// Undo; or the last tag change.
func (u *UI) showPending(waiting []mailcore.Pending) {
	u.pending = waiting
	if len(waiting) == 0 {
		if u.tagUndo != nil {
			u.undoText.SetText(" " + u.tagUndo.label + " ")
			u.undoBar.SetHidden(false)
			return
		}
		u.undoBar.SetHidden(true)
		return
	}
	p := waiting[len(waiting)-1]
	text := p.Done
	if len(p.IDs) > 1 {
		text = fmt.Sprintf("%s · %d messages", p.Done, len(p.IDs))
	}
	u.undoText.SetText(" " + text + " ")
	u.undoBar.SetHidden(false)
}

// setRead marks the messages acted on read (or unread).
func (u *UI) setRead(read bool) {
	for _, id := range u.ids() {
		r := read
		if err := u.cli.SetFlags(id, mailcore.FlagPatch{Read: &r}); err != nil {
			u.fail("Read", err)
			return
		}
	}
	u.reloadMessages()
}

// toggleStar stars or unstars the messages acted on, as the primary is.
func (u *UI) toggleStar() {
	m, ok := u.current()
	if !ok {
		return
	}
	starred := !m.Starred
	for _, id := range u.ids() {
		if err := u.cli.SetFlags(id, mailcore.FlagPatch{Starred: &starred}); err != nil {
			u.fail("Star", err)
			return
		}
	}
	for _, r := range append([]*reader{u.preview}, u.opened...) {
		if slices.Contains(u.ids(), r.msg.ID) {
			r.msg.Starred = starred
			r.drawHeaders()
		}
	}
	u.reloadMessages()
}

// tagUndo is the last tag change, to take back: every message's tags as
// they were.
type tagUndo struct {
	before map[mailcore.MessageID][]string
	label  string
}

// tagNames are the tags a message can carry (the system ones aside).
func (u *UI) tagNames() []string {
	var out []string
	for _, t := range u.tags {
		if t.System || mailcore.IsSystemTag(t.Name) {
			continue
		}
		out = append(out, t.Name)
	}
	return out
}

// toggleTag puts tag on the messages acted on, or takes it off, with the
// window's words and its undo.
func (u *UI) toggleTag(tag string) {
	ids := u.ids()
	if len(ids) == 0 {
		u.say("No selection")
		return
	}
	before := map[mailcore.MessageID][]string{}
	added := false
	for _, id := range ids {
		m, ok := u.messageByID(id)
		if !ok {
			continue
		}
		before[id] = append([]string(nil), m.Tags...)
		next := mailcore.ToggleTag(m.Tags, tag)
		added = added || mailcore.HasTag(next, tag)
		if err := u.cli.SetFlags(id, mailcore.FlagPatch{Tags: &next}); err != nil {
			u.fail("Tag", err)
			return
		}
		for _, r := range append([]*reader{u.preview}, u.opened...) {
			if r.msg.ID == id {
				r.msg.Tags = next
				r.drawHeaders()
			}
		}
	}
	label := "Tagged " + tag
	if !added {
		label = "Took off " + tag
	}
	if len(before) > 1 {
		label = fmt.Sprintf("%s · %d messages", label, len(before))
	}
	u.tagUndo = &tagUndo{before: before, label: label}
	u.showPending(u.pending)
	u.say(label)
	u.reloadMessages()
}

// fetch is Fetch: the account's new mail, as the window's.
func (u *UI) fetch() {
	acct := u.accountID()
	u.say("Fetching " + acct + "…")
	u.async(func() (any, error) { return u.cli.Sync(acct) }, func(v any, err error) {
		if err != nil {
			u.fail("Fetch", err)
			u.reloadAll()
			return
		}
		res := v.(mailcore.SyncResult)
		u.reloadAll()
		switch {
		case strings.Contains(res.Error, mailcore.ErrLocked.Error()):
			u.unlockSecrets(nil)
		case res.Error != "":
			u.say("Sync: " + res.Error)
		case res.New == 0:
			u.say("No new messages on " + acct)
		default:
			u.say(fmt.Sprintf("Downloaded %d message(s)", res.New))
		}
	})
}

// write is Write (C, the title bar's Write).
func (u *UI) write() {
	u.writer.open(mailcore.Message{}, "", "")
	u.say("Write")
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
	submit := func() {
		typed := strings.TrimSpace(field.Text())
		dialog.Close()
		if typed != "" {
			done(typed)
		}
	}
	ok := widgets.NewButton("OK", submit)
	field.OnSubmit(func(string) { submit() })
	cancel := widgets.NewButton("Cancel", func() { dialog.Close() })
	dialog = widgets.ShowDialog(u.app, title, field, ok, cancel)
	field.Focus()
}

// showText shows text in a dialog, scrolled, closed with Close.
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
