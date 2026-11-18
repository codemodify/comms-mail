package mailtui

import (
	"fmt"
	"strings"

	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// The window's keys, and only those (the owner, 2026-11-18): its message
// list's letters (handleKey in mailui/ui.go: n p e r Shift+R f c m s t a j
// d # Delete), Ctrl+Z, Ctrl+Shift+R, Ctrl+F, Ctrl+U, Ctrl+P, Ctrl+,, F10,
// Shift+F10 and the Menu key, Ctrl+Q, Ctrl+Tab and Ctrl+W for the tabs,
// Ctrl+A and Shift+Up/Down for the selection; Write's Ctrl+Enter and Ctrl+S.
// Under the kitty keyboard protocol a terminal sends every one of them. An
// older terminal cannot send Ctrl+Shift+letter, Ctrl+punctuation, Ctrl+Tab
// or Ctrl+Enter: there the same action is on Alt and that key, and the
// keys list says so (rule 3); with the protocol those Alt keys do nothing.

// legacy says the terminal cannot send the keys above (no kitty keyboard
// protocol, as terminal-ui's start-up probe found).
func (u *UI) legacy() bool {
	return !u.app.Terminal().Capabilities.KittyKeyboard
}

// onlyLegacy is run where the terminal needs the Alt fallback: it declines
// the key otherwise.
func (u *UI) onlyLegacy(run func()) func() bool {
	return func() bool {
		if !u.legacy() {
			return false
		}
		run()
		return true
	}
}

func (u *UI) bindKeys() {
	// lists move with the arrows, Home and End, as the window's
	for _, prefix := range []string{"table", "list"} {
		u.app.Bind(prefix+".down", "down")
		u.app.Bind(prefix+".up", "up")
		u.app.Bind(prefix+".first", "home")
		u.app.Bind(prefix+".last", "end")
	}
	// a message's text scrolls as the window's text views: the arrows,
	// Page Up and Down, Home and End; the viewer's letters are the
	// window's keys here (j junks, n is the next message, # deletes)
	for name, keys := range map[string][]string{
		"viewer.up": {"up"}, "viewer.down": {"down"}, "viewer.pageUp": {"pageup"}, "viewer.pageDown": {"pagedown"},
		"viewer.home": {"home"}, "viewer.end": {"end"}, "viewer.left": {"left"}, "viewer.right": {"right"},
	} {
		u.app.Bind(name, keys...)
	}
	for _, name := range []string{"viewer.search", "viewer.next", "viewer.line", "viewer.wrap", "viewer.hex", "viewer.searchBackward",
		"viewer.previous", "viewer.percent", "viewer.offset", "viewer.numbers", "viewer.regexp", "viewer.ignoreCase"} {
		u.app.Bind(name)
	}
	// Write's text sends on Write's Ctrl+Enter (and an older terminal's
	// Alt+Enter), not the text area's own
	u.app.Bind("textarea.submit")
	// the tabs as the window's title bar: Ctrl+Tab, Ctrl+Shift+Tab
	u.app.Bind("tabs.next", "ctrl+tab")
	u.app.Bind("tabs.previous", "ctrl+shift+tab")
	list := func(run func()) func() bool {
		// a letter is the list's (or the open tab's), not a text field's
		return func() bool {
			if u.typing() || u.screen != u.main || !u.main.HasFocus() {
				return false
			}
			run()
			return true
		}
	}
	anywhere := map[string]bool{"mail.search": true, "mail.source": true, "mail.print": true, "mail.settings": true, "mail.menu": true,
		"mail.context": true, "mail.quit": true, "mail.closeTab": true, "mail.settingsLegacy": true, "mail.nextTabLegacy": true, "mail.previousTabLegacy": true}
	// the window's Menu keys work anywhere on the Mail screen, whatever has
	// the focus (or none)
	main := func(run func()) func() bool {
		return func() bool {
			if u.screen != u.main {
				return false
			}
			run()
			return true
		}
	}
	for _, c := range []ui.Command{
		{Name: "mail.next", Title: "Next message", Keys: []string{"n", "N"}, Hidden: true, Handle: list(func() { u.moveSel(1) })},
		{Name: "mail.previous", Title: "Previous message", Keys: []string{"p", "P"}, Hidden: true, Handle: list(func() { u.moveSel(-1) })},
		{Name: "mail.open", Title: "Open in New Tab", Keys: []string{"e", "E"}, Handle: list(u.openInTab)},
		{Name: "mail.reply", Title: "Reply", Keys: []string{"r"}, Handle: list(func() { u.prepare(mailcore.PrepareReply) })},
		{Name: "mail.replyAll", Title: "Reply All", Keys: []string{"R", "ctrl+shift+r"}, Handle: list(func() { u.prepare(mailcore.PrepareReplyAll) })},
		{Name: "mail.forward", Title: "Forward", Keys: []string{"f", "F"}, Handle: list(func() { u.prepare(mailcore.PrepareForward) })},
		{Name: "mail.write", Title: "Write", Keys: []string{"c", "C"}, Handle: list(u.write)},
		{Name: "mail.read", Title: "Mark as Read", Keys: []string{"m", "M"}, Handle: list(func() { u.setRead(true) })},
		{Name: "mail.star", Title: "Star", Keys: []string{"s", "S"}, Handle: list(u.toggleStar)},
		{Name: "mail.tag", Title: "Tag", Keys: []string{"t", "T"}, Handle: list(u.showTagMenu)},
		{Name: "mail.archive", Title: "Archive", Keys: []string{"a", "A"}, Handle: list(u.archive)},
		{Name: "mail.junk", Title: "Junk", Keys: []string{"j", "J"}, Handle: list(u.junk)},
		{Name: "mail.delete", Title: "Delete", Keys: []string{"d", "D", "#", "delete"}, Handle: list(u.deleteSel)},
		{Name: "mail.undo", Title: "Undo", Keys: []string{"ctrl+z"}, Handle: list(u.undo)},
		{Name: "mail.selectAll", Title: "Select all", Keys: []string{"ctrl+a"}, Hidden: true, Handle: list(u.selectAll)},
		{Name: "mail.extendDown", Title: "Select the next too", Keys: []string{"shift+down"}, Hidden: true, Handle: list(func() { u.extend(1) })},
		{Name: "mail.extendUp", Title: "Select the previous too", Keys: []string{"shift+up"}, Hidden: true, Handle: list(func() { u.extend(-1) })},
		{Name: "mail.search", Title: "Search", Keys: []string{"ctrl+f"}, Handle: main(u.openSearch)},
		{Name: "mail.source", Title: "Message Source", Keys: []string{"ctrl+u"}, Handle: main(u.showSource)},
		{Name: "mail.print", Title: "Print…", Keys: []string{"ctrl+p"}, Handle: main(u.printMessage)},
		{Name: "mail.settings", Title: "Settings", Keys: []string{"ctrl+,"}, Handle: main(u.openSettings)},
		{Name: "mail.menu", Title: "Menu", Keys: []string{"f10"}, Handle: main(u.openAppMenu)},
		{Name: "mail.context", Title: "The menu of what has the focus", Keys: []string{"shift+f10", "menu"}, Hidden: true, Handle: main(u.openContextMenu)},
		{Name: "mail.quit", Title: "Quit", Keys: []string{"ctrl+q"}, Handle: main(u.quit)},
		{Name: "mail.closeTab", Title: "Close Tab", Keys: []string{"ctrl+w"}, Handle: main(u.closeActiveTab)},
		// an older terminal's Alt fallbacks (rule 3)
		{Name: "mail.replyAllLegacy", Title: "Reply All", Keys: []string{"alt+R"}, Hidden: true, Handle: u.onlyLegacy(func() {
			if u.screen == u.main && !u.typing() {
				u.prepare(mailcore.PrepareReplyAll)
			}
		})},
		{Name: "mail.settingsLegacy", Title: "Settings", Keys: []string{"alt+,"}, Hidden: true, Handle: u.onlyLegacy(u.openSettings)},
		{Name: "mail.nextTabLegacy", Title: "Next tab", Keys: []string{"alt+tab"}, Hidden: true, Handle: u.onlyLegacy(func() { u.tabs.Select((u.tabs.Selected() + 1) % u.tabs.Len()) })},
		{Name: "mail.previousTabLegacy", Title: "Previous tab", Keys: []string{"alt+shift+tab"}, Hidden: true, Handle: u.onlyLegacy(func() { u.tabs.Select((u.tabs.Selected() + u.tabs.Len() - 1) % u.tabs.Len()) })},
	} {
		// the list's keys are the Mail screen's (they need its focus);
		// the Menu's keys the app's, whatever has the focus
		if !anywhere[c.Name] {
			u.main.AddCommand(c)
			continue
		}
		u.app.AddCommand(c)
	}
	// Ctrl+Z is the window's undo, Ctrl+C its copy: not the terminal's
	// suspend and quit (Ctrl+Q quits, as the window's)
	u.app.Bind("app.suspend")
	u.app.Bind("app.quit")
}

// typing says a text field has the focus: a letter is typed, not a key.
func (u *UI) typing() bool {
	switch u.app.Focused().(type) {
	case *widgets.Input, *widgets.TextField, *widgets.PasswordField:
		return true
	}
	return false
}

// ------------------------------------------------------------- the menus

// item is a menu row with its key, as the window's iconItem.
func item(title, keys string, run func()) widgets.MenuItem {
	return widgets.MenuItem{Title: title, Keys: keys, Run: run}
}

// check is a menu row ticked or not, as the window's CheckItem and
// RadioItem.
func check(title string, on bool, run func()) widgets.MenuItem {
	icon := ui.Glyph(" ")
	if on {
		icon = ui.Glyph("✓")
	}
	return widgets.MenuItem{Title: title, Icon: icon, Run: run}
}

func sep() widgets.MenuItem { return widgets.MenuItem{Separator: true} }

// openAppMenu is F10 and the title bar's Menu: View, Notify, Settings,
// the keys, Quit.
func (u *UI) openAppMenu() {
	p := u.prefs
	view := []widgets.MenuItem{
		check("Vertical (3-pane)", !p.Classic, func() { u.setView(func(p *tuiPrefs) { p.Classic = false }) }),
		check("Classic (preview below)", p.Classic, func() { u.setView(func(p *tuiPrefs) { p.Classic = true }) }),
		sep(),
		check("Table view", !p.Cards, func() { u.setView(func(p *tuiPrefs) { p.Cards = false }) }),
		check("Card view", p.Cards, func() { u.setView(func(p *tuiPrefs) { p.Cards = true }) }),
		sep(),
		check("Compact", p.Density == densityCompact, func() { u.setView(func(p *tuiPrefs) { p.Density = densityCompact }) }),
		check("Default density", p.Density == densityDefault, func() { u.setView(func(p *tuiPrefs) { p.Density = densityDefault }) }),
		check("Relaxed", p.Density == densityRelaxed, func() { u.setView(func(p *tuiPrefs) { p.Density = densityRelaxed }) }),
		sep(),
		check("Threaded", p.Threaded, func() { u.setView(func(p *tuiPrefs) { p.Threaded = !p.Threaded }) }),
		check("Hide muted threads", p.HideMuted, func() { u.setView(func(p *tuiPrefs) { p.HideMuted = !p.HideMuted }) }),
	}
	n := u.notifyPrefs()
	notify := []widgets.MenuItem{
		check("Notify on new mail", n.Enabled, func() { u.toggleNotify(func(n *mailcore.NotifyPrefs) { n.Enabled = !n.Enabled }) }),
		check("VIP senders only", n.VIPOnly, func() { u.toggleNotify(func(n *mailcore.NotifyPrefs) { n.VIPOnly = !n.VIPOnly }) }),
		check("Desktop notifications", n.Desktop, func() { u.toggleNotify(func(n *mailcore.NotifyPrefs) { n.Desktop = !n.Desktop }) }),
	}
	items := []widgets.MenuItem{
		{Title: "View", Submenu: view},
		sep(),
		{Title: "Notify", Submenu: notify},
		sep(),
		item("Settings", u.keyName("Ctrl+,", "Alt+,"), u.openSettings),
		item("Keys", "", u.showHelp),
		sep(),
		item("Quit", "Ctrl+Q", u.quit),
	}
	widgets.ShowMenu(u.app, items, ui.Below(u.menuBtn))
}

// keyName is the key a menu shows: the window's, or in an older terminal
// its Alt fallback.
func (u *UI) keyName(key, legacy string) string {
	if u.legacy() {
		return legacy
	}
	return key
}

// setView changes a View choice, keeps it, and lays the Mail tab out again.
func (u *UI) setView(change func(*tuiPrefs)) {
	change(&u.prefs)
	u.savePrefs()
	u.layoutPanes()
	u.reloadMessages()
	if u.screen == u.main && u.tabs.Selected() == 0 {
		u.listFocus()
	}
}

func (u *UI) notifyPrefs() mailcore.NotifyPrefs {
	p, err := u.cli.NotifyPrefs()
	if err != nil {
		return mailcore.NotifyPrefs{Enabled: true, Desktop: true}
	}
	return p
}

func (u *UI) toggleNotify(change func(*mailcore.NotifyPrefs)) {
	p := u.notifyPrefs()
	change(&p)
	if _, err := u.cli.PutNotifyPrefs(p); err != nil {
		u.fail("Notify", err)
	}
}

// openContextMenu is Shift+F10 or the Menu key: the folder menu in the
// folder pane, the message menu anywhere else.
func (u *UI) openContextMenu() {
	if u.screen != u.main {
		return
	}
	if u.folders.HasFocus() {
		u.folderMenu()
		return
	}
	u.messageMenu()
}

// messageMenu is the window's message menu (right click on a message).
func (u *UI) messageMenu() {
	if len(u.ids()) == 0 {
		u.say("No message")
		return
	}
	star := "Star"
	if m, ok := u.current(); ok && m.Starred {
		star = "Unstar"
	}
	items := []widgets.MenuItem{
		item("Open in New Tab", "E", u.openInTab),
		sep(),
		item("Reply", "R", func() { u.prepare(mailcore.PrepareReply) }),
		item("Reply All", "Shift+R", func() { u.prepare(mailcore.PrepareReplyAll) }),
		item("Forward", "F", func() { u.prepare(mailcore.PrepareForward) }),
		sep(),
		item("Mark as Read", "M", func() { u.setRead(true) }),
		item("Mark as Unread", "", func() { u.setRead(false) }),
		item(star, "S", u.toggleStar),
		sep(),
		{Title: "Tag", Keys: "T", Submenu: u.tagMenuItems()},
		item("Mute Thread", "", u.muteThread),
		item("Add sender to VIP", "", u.addVIP),
		item("Archive", "A", u.archive),
		{Title: "Move to", Submenu: u.moveMenu()},
		item("Junk", "J", u.junk),
		item("Delete", "D", u.deleteSel),
		sep(),
		item("Print…", "Ctrl+P", u.printMessage),
		item("Save As…", "", u.saveMessageAs),
	}
	widgets.ShowMenu(u.app, items, ui.Centered())
}

// tagMenuItems are the tags, ticked as the message acted on has them.
func (u *UI) tagMenuItems() []widgets.MenuItem {
	m, _ := u.current()
	var items []widgets.MenuItem
	for _, t := range u.tagNames() {
		t := t
		items = append(items, check(t, mailcore.HasTag(m.Tags, t), func() { u.toggleTag(t) }))
	}
	if len(items) == 0 {
		items = append(items, widgets.MenuItem{Title: "(no tags — add them in Settings)", Disabled: true})
	}
	return items
}

// showTagMenu is T: the tag menu.
func (u *UI) showTagMenu() {
	if len(u.ids()) == 0 {
		u.say("No selection")
		return
	}
	widgets.ShowMenu(u.app, u.tagMenuItems(), ui.Centered())
}

// moveMenu is the Move to submenu: every folder of the message's account,
// nested as in the sidebar, the folder it is in greyed out.
func (u *UI) moveMenu() []widgets.MenuItem {
	acct := u.accountID()
	folders, _ := u.cli.ListFolders(acct)
	var items []widgets.MenuItem
	for _, r := range orderFolders(folders) {
		f := r.folder
		it := item(strings.Repeat("  ", r.depth-1)+f.Name, "", func() { u.moveTo(f) })
		it.Disabled = f.ID == u.folder.ID || f.NoSelect
		items = append(items, it)
	}
	if len(items) == 0 {
		items = append(items, widgets.MenuItem{Title: "(no folders)", Disabled: true})
	}
	return items
}

// folderMenu is the window's folder menu (right click on a folder).
func (u *UI) folderMenu() {
	var f mailcore.Folder
	have := false
	if i := u.folders.Selected(); i >= 0 && i < len(u.folderRows) && u.folderRows[i].kind == rowFolder {
		f, have = u.folderRows[i].folder, true
		if f.ID != u.folder.ID {
			u.openFolder(f)
		}
	}
	items := []widgets.MenuItem{
		item("Fetch", "", u.fetch),
		item("New Folder…", "", func() { u.newFolder(nil) }),
	}
	if have && !f.Virtual {
		if !f.NoSelect {
			items = append(items, item("Mark Folder Read", "", func() { u.markFolderRead(f) }))
		}
		items = append(items, item("New Subfolder…", "", func() { u.newFolder(&f) }))
		if f.Kind == mailcore.FolderCustom {
			items = append(items,
				item("Rename Folder…", "", func() { u.renameFolder(f) }),
				widgets.MenuItem{Title: "Move Folder To", Submenu: u.folderMoveMenu(f)},
				item("Delete Folder…", "", func() { u.deleteFolder(f) }))
		}
		if !f.NoSelect {
			items = append(items, item("Compact Folder", "", func() { u.compactFolder(f) }))
		}
	}
	items = append(items, sep(),
		item("Remove Account…", "", u.removeCurrentAccount),
		item("Empty Trash", "", u.emptyTrash))
	widgets.ShowMenu(u.app, items, ui.Centered())
}

// folderMoveMenu lists where folder f can go: the top level, or under any
// other folder of its account but itself and those inside it.
func (u *UI) folderMoveMenu(f mailcore.Folder) []widgets.MenuItem {
	folders, _ := u.cli.ListFolders(f.AccountID)
	top := item("Top Level", "", func() { u.moveFolder(f, "") })
	top.Disabled = f.Parent == ""
	items := []widgets.MenuItem{top, sep()}
	inside := map[mailcore.FolderID]bool{f.ID: true}
	for _, r := range orderFolders(folders) {
		x := r.folder
		if inside[x.Parent] || x.ID == f.ID {
			inside[x.ID] = true
			continue // not into itself, nor anything inside it
		}
		it := item(strings.Repeat("  ", r.depth-1)+x.Name, "", func() { u.moveFolder(f, x.ID) })
		it.Disabled = x.ID == f.Parent
		items = append(items, it)
	}
	return items
}

// ------------------------------------------------------------- the keys list

// showHelp is the app menu's Keys: the window's keys, and an older
// terminal's Alt ones when this terminal needs them.
func (u *UI) showHelp() {
	u.showText("Keys · comms-mail "+mailcore.Version, keysText(u.legacy()))
}

// keysText is the keys list: the window's, and the Alt ones only for an
// older terminal.
func keysText(legacy bool) string {
	if legacy {
		return helpText + "\n\n" + legacyHelp
	}
	return helpText
}

// helpText is the window's keys, as its ShortcutHelp and menus have them.
const helpText = `The message list
  n / p              next / previous message
  e  Return          open the message in a tab of its own
  r                  reply
  Shift+R            reply all (also Ctrl+Shift+R)
  f                  forward
  c                  write
  m                  mark as read
  s                  star / unstar
  t                  the tag menu
  a                  archive
  j                  junk
  d  #  Delete       delete
  Ctrl+Z             undo the last move, delete or tag
  Shift+Up/Down      select the next or previous too; Ctrl+A every message

Anywhere
  Ctrl+F             Search
  Ctrl+U             Message Source
  Ctrl+P             Print…
  Ctrl+,             Settings
  F10                the Menu: View, Notify, Settings, Quit
  Shift+F10  Menu    the message's menu; in the folders, the folder's
  Ctrl+Tab           the next tab (Ctrl+Shift+Tab the previous); Ctrl+W closes it
  Ctrl+Q             Quit

Write
  Ctrl+Enter         Send Now
  Ctrl+S             Save as Draft`

// legacyHelp is said only in a terminal without the kitty keyboard
// protocol, which cannot send those keys.
const legacyHelp = `This terminal cannot send some of these keys; the same on Alt:
  Alt+Shift+R        reply all (for Ctrl+Shift+R)
  Alt+,              Settings (for Ctrl+,)
  Alt+Tab            the next tab, Alt+Shift+Tab the previous (for Ctrl+Tab)
  Alt+Enter          Send Now, in Write (for Ctrl+Enter)`

var _ = fmt.Sprint
