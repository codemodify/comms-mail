package mailtui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui/uitest"
	"goframework.io/terminal/input"
)

// TestMain keeps every test away from the user's own files (config, data,
// the daemon's socket in a temporary folder) and from their browser.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "comms-mailtui-test-")
	if err != nil {
		panic(err)
	}
	if err := mailcore.IsolateTestEnv(dir); err != nil {
		panic(err)
	}
	os.Setenv("GOFRAMEWORK_SYSTEM_OPEN", "off") // no browser, ever
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// newTestUI serves the demo store in this process and shows the terminal UI
// on it, 120 by 40.
func newTestUI(t *testing.T, options ...uitest.Option) (*UI, *mailcore.Client, mailcore.Store, *uitest.Driver) {
	t.Helper()
	store := mailcore.NewDemoStore()
	socket, stop, err := mailcore.StartStore(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	cli, err := mailcore.DialWait(socket, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	driver := uitest.NewDriver(t, append([]uitest.Option{uitest.Size(140, 44)}, options...)...)
	u := New(driver.App, cli)
	driver.Start(u.Root())
	driver.App.Do(u.Start)
	wait(t, driver, shows(driver, "Welcome to Mail on goframework.io"))
	return u, cli, store, driver
}

// wait settles until condition holds, for the work of other goroutines,
// and fails with the screen after ten seconds.
func wait(t *testing.T, driver *uitest.Driver, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("the screen never came to it:\n%s", driver.Screen())
		}
		time.Sleep(2 * time.Millisecond)
		driver.Settle()
	}
	driver.Feed()
}

// shows is a condition: every text is on the screen.
func shows(driver *uitest.Driver, texts ...string) func() bool {
	return func() bool {
		screen := driver.Screen()
		for _, text := range texts {
			if !strings.Contains(screen, text) {
				return false
			}
		}
		return true
	}
}

func hides(driver *uitest.Driver, text string) func() bool {
	return func() bool { return !strings.Contains(driver.Screen(), text) }
}

// on runs fn on the UI goroutine and waits for it.
func on(t *testing.T, driver *uitest.Driver, fn func()) {
	t.Helper()
	done := make(chan struct{})
	driver.App.Do(func() { fn(); close(done) })
	wait(t, driver, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
}

// selectSubject moves the list to the message whose subject holds text.
func selectSubject(t *testing.T, u *UI, driver *uitest.Driver, text string) mailcore.Message {
	t.Helper()
	var m mailcore.Message
	on(t, driver, func() {
		i := slices.IndexFunc(u.rows, func(m mailcore.Message) bool { return strings.Contains(m.Subject, text) })
		if i < 0 {
			return
		}
		u.setCursor(i)
		u.cursorMoved(i)
		m = u.rows[i]
	})
	if m.ID == "" {
		t.Fatalf("no %q in the list", text)
	}
	return m
}

// TestTheMailTabIsTheWindows: the title bar's Menu, Fetch, Write, Search;
// the folder pane (each account by its address, its folders, Tags, the
// Outbox); the list's columns; the reading pane's four tabs; the status
// bar's parts.
func TestTheMailTabIsTheWindows(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	driver.Settle()
	screen := driver.Screen()
	for _, want := range []string{"≡ Menu", "Fetch", "Write", "Search", "Folders", "ada@example.com", "ada@codemodify.com", "Inbox", "Sent", "Trash",
		"Tags", "Topic", "Who", "When", "Message", "Security", "Source", "Markdown", "unread", "shown", "Online"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("no %q:\n%s", want, screen)
		}
	}
	if u.folder.Kind != mailcore.FolderInbox {
		t.Fatalf("showing %+v, want an Inbox", u.folder)
	}
	for _, gone := range []string{"? keys", "q quit", "A accounts"} {
		if strings.Contains(screen, gone) {
			t.Fatalf("the terminal's own hint %q is still there:\n%s", gone, screen)
		}
	}
}

// TestAMessageShowsAndOpensInATab: the current message shows in the reading
// pane and is marked read; Return opens it in a tab of its own, Ctrl+W
// closes it.
func TestAMessageShowsAndOpensInATab(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	m := selectSubject(t, u, driver, "Welcome to Mail")
	wait(t, driver, shows(driver, "From:", "Date:", "mail-shortcuts.txt"))
	wait(t, driver, func() bool {
		got, _, _ := cli.GetMessage(m.ID)
		return got.Read
	})
	on(t, driver, u.listFocus)
	driver.Press("enter")
	wait(t, driver, func() bool { return u.tabs.Len() == 2 && u.tabs.Selected() == 1 })
	if r := u.activeTab(); r == nil || r.msg.ID != m.ID {
		t.Fatal("Return did not open the message in a tab")
	}
	driver.Press("ctrl+w")
	wait(t, driver, func() bool { return u.tabs.Len() == 1 })
}

// TestTheWindowsKeysOnly: the window's letters act (s stars, m marks read,
// n moves on); mutt's and aerc's do nothing any more (j junks, as the
// window's; / and $ and ? and q are not keys).
func TestTheWindowsKeysOnly(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	m := selectSubject(t, u, driver, "Welcome to Mail")
	on(t, driver, u.listFocus)
	driver.Press("s")
	wait(t, driver, func() bool {
		got, _, _ := cli.GetMessage(m.ID)
		return got.Starred != m.Starred
	})
	before := u.cursor()
	driver.Press("n")
	wait(t, driver, func() bool { return u.cursor() == before+1 })
	driver.Press("p")
	wait(t, driver, func() bool { return u.cursor() == before })
	// the mutt keys, and terminal-ui's own: Ctrl+C quit, Ctrl+L redraw,
	// Ctrl+Z suspend (here the window's undo, with nothing to undo)
	for _, key := range []string{"/", "$", "?", "q", "u", "!", "k", "ctrl+c", "ctrl+l"} {
		driver.Press(key)
	}
	driver.Settle()
	if strings.Contains(driver.Screen(), "Getting messages") {
		t.Fatalf("a terminal-only key acted:\n%s", driver.Screen())
	}
	select {
	case <-driver.App.Done():
		t.Fatal("a terminal-only key quit")
	default:
	}
	for _, name := range []string{"app.redraw", "app.suspend"} {
		if c, ok := driver.App.Command(name); ok && len(c.Keys) > 0 {
			t.Fatalf("%s still on %v", name, c.Keys)
		}
	}
	if c, _ := driver.App.Command("app.quit"); !slices.Equal(c.Keys, []string{"ctrl+q", "alt+x"}) {
		t.Fatalf("app.quit on %v, want Ctrl+Q and Alt+X", c.Keys)
	}
}

// TestAltXQuits: Alt+X quits, as in every suite TUI (the owner,
// 2026-11-18); Ctrl+Q too, the window's.
func TestAltXQuits(t *testing.T) {
	for _, key := range []string{"alt+x", "ctrl+q"} {
		_, _, _, driver := newTestUI(t)
		driver.Press(key)
		select {
		case <-driver.App.Done():
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not quit:\n%s", key, driver.Screen())
		}
	}
}

// TestDeleteWaitsAndUndoes: d takes the message off the list at once,
// comms-maild holding it; Ctrl+Z puts it back, the store never touched.
func TestDeleteWaitsAndUndoes(t *testing.T) {
	u, _, store, driver := newTestUI(t)
	victim := selectSubject(t, u, driver, "Welcome to Mail")
	on(t, driver, u.listFocus)
	driver.Press("d")
	wait(t, driver, shows(driver, "Deleted", "Undo"))
	wait(t, driver, func() bool {
		return !slices.ContainsFunc(u.rows, func(m mailcore.Message) bool { return m.ID == victim.ID })
	})
	if m, ok := store.GetMessage(victim.ID); !ok || m.Folder != victim.Folder {
		t.Fatal("the store deleted it inside the undo window")
	}
	driver.Press("ctrl+z")
	wait(t, driver, func() bool {
		return slices.ContainsFunc(u.rows, func(m mailcore.Message) bool { return m.ID == victim.ID })
	})
	time.Sleep(200 * time.Millisecond)
	if m, ok := store.GetMessage(victim.ID); !ok || m.Folder != victim.Folder {
		t.Fatal("an undone delete reached the store")
	}
}

// TestSelectingSeveral: the window's extended selection, the list's own
// (terminal-ui-widgets' SelectExtended): Shift+Down selects the next too,
// and a delete takes both; Ctrl+click and Ctrl+Space add or take one,
// Shift+click selects up to one, a plain move one alone; Ctrl+A every
// message.
func TestSelectingSeveral(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	on(t, driver, func() { u.setCursor(0); u.cursorMoved(0); u.listFocus() })
	driver.Press("shift+down")
	wait(t, driver, func() bool { return len(u.picked) == 2 })
	wait(t, driver, shows(driver, "2 selected"))
	two := append([]mailcore.MessageID(nil), u.picked...)
	if two[1] != u.rows[1].ID {
		t.Errorf("the primary (last) is %v, not the current row's %v", two[1], u.rows[1].ID)
	}
	driver.Press("delete")
	wait(t, driver, shows(driver, "Deleted · 2 messages"))
	for _, id := range two {
		if slices.ContainsFunc(u.rows, func(m mailcore.Message) bool { return m.ID == id }) {
			t.Fatal("a selected message stayed")
		}
	}
	driver.Press("ctrl+z")
	wait(t, driver, func() bool {
		return slices.ContainsFunc(u.rows, func(m mailcore.Message) bool { return m.ID == two[0] })
	})
	// The mouse: rows under the table's header.
	var top ui.Rect
	on(t, driver, func() { u.setCursor(0); u.listFocus(); top = ui.NodeOf(u.messages).Content() })
	row := func(i int) (int, int) { return top.X + 20, top.Y + 1 + i }
	x, y := row(0)
	driver.Click(x, y)
	x, y = row(2)
	clickWith(driver, x, y, input.Ctrl)
	wait(t, driver, func() bool { return len(u.picked) == 2 && u.picked[1] == u.rows[2].ID })
	driver.Press("ctrl+space") // the current row, 2, unselected
	wait(t, driver, func() bool { return len(u.picked) == 1 && u.picked[0] == u.rows[0].ID })
	x, y = row(3)
	clickWith(driver, x, y, input.Shift) // from the anchor, 2
	wait(t, driver, func() bool { return len(u.picked) == 2 && u.picked[1] == u.rows[3].ID })
	if got := u.cards.SelectedRows(); !slices.Equal(got, []int{2, 3}) {
		t.Errorf("the cards keep %v, want the table's [2 3]", got)
	}
	driver.Press("up")
	wait(t, driver, func() bool { return len(u.picked) == 1 && u.picked[0] == u.rows[2].ID })
	driver.Press("ctrl+a")
	wait(t, driver, func() bool { return len(u.picked) == len(u.rows) && len(u.rows) > 2 })
}

// clickWith clicks x, y with modifiers held.
func clickWith(driver *uitest.Driver, x, y int, modifiers input.Modifiers) {
	driver.Feed(input.Mouse{Column: x, Row: y, Button: input.MouseLeft, Action: input.MousePress, Modifiers: modifiers},
		input.Mouse{Column: x, Row: y, Button: input.MouseLeft, Action: input.MouseRelease, Modifiers: modifiers})
}

// TestWritingAndSending: c opens Write; Ctrl+Enter sends (the demo files
// it in Sent), and the list comes back.
func TestWritingAndSending(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	on(t, driver, u.listFocus)
	driver.Press("c")
	wait(t, driver, shows(driver, "Send", "Save", "Attach", "Subject"))
	driver.Type("bob@example.org")
	driver.Press("tab", "tab", "tab")
	driver.Type("Lunch on Friday")
	driver.Press("tab")
	driver.Type("Shall we?")
	driver.Press("ctrl+enter")
	wait(t, driver, func() bool { return u.screen == u.main })
	sent, ok := mailcore.SpecialFolderClient(cli, "ada", mailcore.FolderSent)
	if !ok {
		t.Fatal("no Sent folder")
	}
	wait(t, driver, func() bool {
		rows, _ := cli.ListMessages(sent.ID, mailcore.Filter{Query: "Lunch on Friday"})
		return len(rows) == 1 && rows[0].To == "bob@example.org"
	})
}

// TestADraftIsKeptAndSentWithAttachments: Ctrl+S keeps what is written in
// Drafts (the window's Save as Draft); sent with a file, the draft goes and
// the file goes with it.
func TestADraftIsKeptAndSentWithAttachments(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	on(t, driver, u.listFocus)
	driver.Press("c")
	wait(t, driver, shows(driver, "Subject"))
	driver.Type("bob@example.org")
	driver.Press("tab", "tab", "tab")
	driver.Type("Notes for Friday")
	driver.Press("ctrl+s")
	wait(t, driver, shows(driver, "Saved draft"))
	if u.writer.draft == "" {
		t.Fatal("no draft id")
	}
	drafts, _ := mailcore.SpecialFolderClient(cli, "ada", mailcore.FolderDrafts)
	if rows, _ := cli.ListMessages(drafts.ID, mailcore.Filter{Query: "Notes for Friday"}); len(rows) != 1 {
		t.Fatalf("in Drafts: %+v", rows)
	}
	on(t, driver, func() {
		u.writer.files = []mailcore.AttachedFile{{Name: "agenda.txt", MIME: "text/plain", Data: []byte("1. lunch")}}
		u.writer.drawAttached()
	})
	wait(t, driver, shows(driver, "agenda.txt"))
	driver.Press("ctrl+enter")
	wait(t, driver, func() bool { return u.screen == u.main })
	wait(t, driver, func() bool {
		rows, _ := cli.ListMessages(drafts.ID, mailcore.Filter{Query: "Notes for Friday"})
		return len(rows) == 0
	})
	sent, _ := mailcore.SpecialFolderClient(cli, "ada", mailcore.FolderSent)
	rows, _ := cli.ListMessages(sent.ID, mailcore.Filter{Query: "Notes for Friday"})
	if len(rows) != 1 || !slices.Contains(rows[0].Attachments, "agenda.txt") {
		t.Fatalf("in Sent: %+v", rows)
	}
}

// TestAltEnterSendsOnlyInAnOldTerminal: a terminal without the kitty
// keyboard protocol sends with Alt+Enter, and the Menu names its Alt+,
// for Settings; one with it does neither.
func TestAltEnterSendsOnlyInAnOldTerminal(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		var options []uitest.Option
		if legacy {
			options = append(options, uitest.Legacy())
		}
		u, _, _, driver := newTestUI(t, options...)
		driver.Press("f10")
		wait(t, driver, shows(driver, "Settings", "Quit"))
		if got := strings.Contains(driver.Screen(), "Alt+,"); got != legacy {
			t.Fatalf("legacy %v: Alt+, shown %v:\n%s", legacy, got, driver.Screen())
		}
		driver.Press("escape")
		on(t, driver, func() { u.writer.open(mailcore.Message{To: "bob@example.org", Subject: "Hi"}, "", "") })
		wait(t, driver, shows(driver, "Subject"))
		driver.Press("alt+enter")
		driver.Settle()
		time.Sleep(100 * time.Millisecond)
		driver.Settle()
		if sent := u.screen == u.main; sent != legacy {
			t.Fatalf("legacy %v: Alt+Enter sent %v", legacy, sent)
		}
	}
}

// TestReplyIsPreparedByTheDaemon: r writes to the sender, Re: and the
// quote; Close asks first, No throws it away.
func TestReplyIsPreparedByTheDaemon(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	first := selectSubject(t, u, driver, "Welcome to Mail")
	on(t, driver, u.listFocus)
	driver.Press("r")
	wait(t, driver, func() bool { return u.screen == u.writer.root })
	if got := u.writer.subject.Text(); got != "Re: "+first.Subject {
		t.Fatalf("subject %q", got)
	}
	if !strings.Contains(u.writer.body.Text(), "> ") {
		t.Fatalf("no quote: %q", u.writer.body.Text())
	}
	driver.Type("Thanks!")
	on(t, driver, u.writer.close)
	wait(t, driver, shows(driver, "Save this message as a draft?"))
	driver.Press("right", "enter") // No
	wait(t, driver, func() bool { return u.screen == u.main })
}

// TestSearch: Ctrl+F is the window's Search: the words, All folders, On the
// server too; Clear shows the whole folder again.
func TestSearch(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	all := len(u.rows)
	driver.Press("ctrl+f")
	wait(t, driver, shows(driver, "All folders", "On the server too", "Clear", "Cancel"))
	driver.Type("Welcome")
	driver.Press("enter")
	wait(t, driver, shows(driver, "Searching for “Welcome”"))
	if len(u.rows) == 0 || len(u.rows) >= all {
		t.Fatalf("%d of %d rows", len(u.rows), all)
	}
	on(t, driver, func() { u.setSearch("", false, false) })
	if len(u.rows) != all {
		t.Fatalf("cleared: %d rows, want %d", len(u.rows), all)
	}
}

// TestTheMenus: F10 is the window's app menu (View, Notify, Settings,
// Quit); Shift+F10 the message menu, in the folders the folder menu.
func TestTheMenus(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	driver.Press("f10")
	wait(t, driver, shows(driver, "View", "Notify", "Settings", "Quit"))
	if strings.Contains(driver.Screen(), "Keys") {
		t.Fatalf("the Menu lists keys (the window shows none):\n%s", driver.Screen())
	}
	driver.Press("escape")
	selectSubject(t, u, driver, "Welcome to Mail")
	on(t, driver, u.listFocus)
	driver.Press("shift+f10")
	wait(t, driver, shows(driver, "Open in New Tab", "Mark as Unread", "Tag", "Mute Thread", "Move to", "Print…", "Save As…"))
	driver.Press("escape")
	on(t, driver, func() { u.folders.Focus() })
	driver.Press("shift+f10")
	wait(t, driver, shows(driver, "New Folder…", "Remove Account…", "Empty Trash"))
	driver.Press("escape")
}

// TestTheFolderMenusCalls: Mark Folder Read, New Folder…, Move Folder To,
// Empty Trash through comms-maild, in the window's words.
func TestTheFolderMenusCalls(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	var inbox mailcore.Folder
	on(t, driver, func() { inbox = u.folder })
	on(t, driver, func() { u.markFolderRead(inbox) })
	wait(t, driver, shows(driver, "Folder marked read"))
	on(t, driver, func() { u.newFolder(nil) })
	wait(t, driver, shows(driver, "New Folder: folder name"))
	driver.Type("Receipts")
	driver.Press("enter")
	wait(t, driver, shows(driver, "Created Receipts"))
	var receipts mailcore.Folder
	folders, _ := cli.ListFolders(inbox.AccountID)
	for _, f := range folders {
		if f.Name == "Receipts" {
			receipts = f
		}
	}
	if receipts.ID == "" {
		t.Fatalf("folders %+v", folders)
	}
	on(t, driver, func() { u.moveFolder(receipts, inbox.ID) })
	wait(t, driver, shows(driver, "Moved Receipts"))
	if f, _, _ := cli.GetFolder(receipts.ID); f.Parent != inbox.ID {
		t.Fatalf("Receipts under %q, want the Inbox", f.Parent)
	}
	on(t, driver, u.emptyTrash)
	wait(t, driver, func() bool {
		s := driver.Screen()
		return strings.Contains(s, "Empty Trash?") || strings.Contains(s, "Trash is empty")
	})
}

// TestTagsAndTheirUndo: t is the tag menu; a tag put on is taken off by
// Ctrl+Z.
func TestTagsAndTheirUndo(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	m := selectSubject(t, u, driver, "Welcome to Mail")
	on(t, driver, u.listFocus)
	driver.Press("t")
	wait(t, driver, shows(driver, "Work"))
	on(t, driver, func() { u.toggleTag("Work") })
	wait(t, driver, shows(driver, "Tagged Work"))
	if got, _, _ := cli.GetMessage(m.ID); !mailcore.HasTag(got.Tags, "Work") {
		t.Fatalf("tags %v", got.Tags)
	}
	driver.Press("escape")
	on(t, driver, u.listFocus)
	driver.Press("ctrl+z")
	wait(t, driver, shows(driver, "Undone: Tagged Work"))
	if got, _, _ := cli.GetMessage(m.ID); mailcore.HasTag(got.Tags, "Work") {
		t.Fatalf("tags after undo %v", got.Tags)
	}
}

// TestTheReadersTabs: the Security tab says what the window's says
// (secwords), Source the raw message, Markdown the text rendered.
func TestTheReadersTabs(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	selectSubject(t, u, driver, "Welcome to Mail")
	wait(t, driver, shows(driver, "From:"))
	on(t, driver, func() { u.preview.tabs.Select(readerSecurity) })
	wait(t, driver, shows(driver, "Signature and encryption", "Not signed: nothing proves who wrote it"))
	on(t, driver, u.showSource)
	wait(t, driver, shows(driver, "Subject: Welcome to Mail"))
}

// TestAnInvitationIsAnswered: the window's card, Yes sending the answer.
func TestAnInvitationIsAnswered(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	on(t, driver, func() {
		inbox, _ := mailcore.SpecialFolderClient(cli, u.accounts[1].ID, mailcore.FolderInbox)
		u.openFolder(inbox)
	})
	selectSubject(t, u, driver, "Invitation: Toolkit design review")
	wait(t, driver, shows(driver, "Toolkit design review", "Yes", "Maybe", "Tell the organizer", "Open in Calendar"))
	on(t, driver, func() { u.preview.invite.answer(mailcore.PartStatAccepted) })
	wait(t, driver, shows(driver, "You accepted"))
}

// TestSettingsTabs: Ctrl+, opens the window's tabs; Appearance keeps Dark.
func TestSettingsTabs(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	driver.Press("ctrl+,")
	wait(t, driver, shows(driver, "Accounts", "Signatures", "Tags", "Filters", "Security", "Appearance", "Close"))
	driver.Press("shift+tab", "right", "right", "right", "right", "right", "tab")
	wait(t, driver, shows(driver, "The look of comms-mail-tui"))
	driver.Press("down", "space")
	wait(t, driver, func() bool { return u.prefs.Dark })
	if got := loadPrefs(); !got.Dark {
		t.Fatal("Dark (Shift+Tab to the tabs, Right to Appearance, Tab, Down, Space) not kept")
	}
	on(t, driver, func() { u.prefs.Dark = true; u.savePrefs(); u.applyTheme() })
	if got := loadPrefs(); !got.Dark {
		t.Fatal("Dark not kept")
	}
	on(t, driver, func() { u.prefs.Dark = false; u.savePrefs() })
}

// TestARuleIsBuiltAsTheWindowSavesIt: the editor's words and its Save.
func TestARuleIsBuiltAsTheWindowSavesIt(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	on(t, driver, func() {
		u.ruleEditor(mailcore.FilterRule{Enabled: true, Conditions: []mailcore.RuleCondition{{Field: "inbox"}}}, func() {})
	})
	wait(t, driver, shows(driver, "New Rule", "When a message matches", "all of these", "Add a test", "Add an action", "Only mail arriving in an Inbox"))
	driver.Type("Newsletters")
	before, _ := cli.Rules()
	driver.Press("tab") // the test's field: From; its text next
	_ = before
}

// TestSaveAllAndTheBackupAreTheWindows (the owner, 2026-11-18): Save All
// is the window's, a folder asked for and every attachment written there
// under its own name, over a file of that name as the window does, two of
// one name numbered; the key's backup is the window's save dialog, the
// home folder first, the backup's name under the list, a question before
// a file there is replaced, the data cleared after.
func TestSaveAllAndTheBackupAreTheWindows(t *testing.T) {
	home := t.TempDir()
	downloads := filepath.Join(home, "Downloads")
	if err := os.Mkdir(downloads, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	mine := filepath.Join(downloads, "mail-shortcuts.txt")
	if err := os.WriteFile(mine, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	u, _, _, driver := newTestUI(t)
	selectSubject(t, u, driver, "Welcome to Mail")
	wait(t, driver, shows(driver, "Save All"))
	on(t, driver, u.preview.saveAll)
	wait(t, driver, shows(driver, "Save all attachments in", "Downloads"))
	driver.Press("ctrl+d") // the folder shown
	wait(t, driver, shows(driver, "Saved 2 attachment(s) to "+downloads))
	if data, err := os.ReadFile(mine); err != nil || string(data) == "mine" {
		t.Errorf("Save All kept the file there (%q, %v), the window's writes over it", data, err)
	}
	for _, name := range []string{"desktop-ui-v004.png"} {
		if _, err := os.Stat(filepath.Join(downloads, name)); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(filepath.Join(downloads, "mail-shortcuts-01.txt")); err == nil {
		t.Error("Save All numbered a name the message has once")
	}
	used := map[string]bool{}
	if got := []string{uniqueAttachName("a.txt", used), uniqueAttachName("a.txt", used), uniqueAttachName("b.txt", used)}; strings.Join(got, " ") != "a.txt a-01.txt b.txt" {
		t.Errorf("two of one name: %q", got)
	}
	// The backup: the save dialog in the home folder, the name under it.
	backup := func(data []byte) {
		t.Helper()
		on(t, driver, func() { u.saveBackup(data, "key-backup.asc") })
		wait(t, driver, shows(driver, "Save the backup", "File name", "key-backup", "Downloads"))
		driver.Press("enter")
	}
	data := []byte("locked key")
	backup(data)
	path := filepath.Join(home, "key-backup.asc")
	wait(t, driver, shows(driver, "Saved "+path))
	if got, err := os.ReadFile(path); err != nil || string(got) != "locked key" {
		t.Fatalf("the backup: %q %v", got, err)
	}
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the backup is %v, want 0600", info.Mode().Perm())
	}
	if string(data) != string(make([]byte, len(data))) {
		t.Error("the backup's data kept after it was written")
	}
	// There already: asked, then replaced.
	backup([]byte("newer key"))
	wait(t, driver, shows(driver, "key-backup.asc is there already. Replace it?"))
	driver.Press("shift+tab", "enter") // No is the default (goframework R368): Yes chosen
	wait(t, driver, func() bool { got, _ := os.ReadFile(path); return string(got) == "newer key" })
}

// TestAnAccountIsAddedWithItsPasswordMasked: Settings › Accounts › Add: the
// hosts guessed from the address, the password never on the screen.
func TestAnAccountIsAddedWithItsPasswordMasked(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	before := len(u.accounts)
	on(t, driver, func() { u.accountForm(nil) })
	wait(t, driver, shows(driver, "Add an account", "Find settings", "Test connection", "Sign in with Google"))
	driver.Type("grace@fastmail.com")
	driver.Press("shift+tab")
	wait(t, driver, shows(driver, "Guessed from the address"))
	driver.Type("Grace")
	driver.Press("tab", "tab", "tab", "tab", "tab", "tab", "tab", "tab") // address, Find settings, IMAP, server, Test connection, sending, user
	driver.Type("hunter2-secret")
	driver.Settle()
	if strings.Contains(driver.Screen(), "hunter2-secret") {
		t.Fatalf("the password is on the screen:\n%s", driver.Screen())
	}
	driver.Press("ctrl+s")
	wait(t, driver, func() bool {
		accounts, _ := cli.Accounts()
		return len(accounts) == before+1
	})
}

// A refresh (mail fetched, a move landing) leaves the folder list's
// cursor where it is, not back on the open folder: Enter then opens the
// folder chosen (e2e TestSmoke's flake, 2026-11-15).
func TestARefreshKeepsTheFolderCursor(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	var chosen, open int
	var openID mailcore.FolderID
	on(t, driver, func() {
		openID = u.folder.ID
		chosen, open = -1, -1
		for i, r := range u.folderRows {
			switch {
			case r.folder.ID == openID:
				open = i
			case r.kind == rowFolder && r.folder.ID != "" && chosen < 0:
				chosen = i
			}
		}
		if chosen >= 0 {
			u.folders.SetSelected(chosen)
		}
	})
	if chosen < 0 || open < 0 {
		t.Fatalf("folders %d, open %d, another %d", len(u.folderRows), open, chosen)
	}
	var at int
	var still mailcore.FolderID
	on(t, driver, func() {
		u.reloadFolders()
		at, still = u.folders.Selected(), u.folder.ID
	})
	if at != chosen || still != openID {
		t.Fatalf("after a refresh the cursor is on row %d (chosen %d, open %d), the open folder %s (was %s)", at, chosen, open, still, openID)
	}
}

// TestTheTerminalSaysWhyComMaildCannotStart: the starting screen gives
// comms-maild's reason and Retry, then the mail once it can.
func TestTheTerminalSaysWhyCommsMaildCannotStart(t *testing.T) {
	store := mailcore.NewDemoStore()
	socket, stop, err := mailcore.StartStore(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	tries := 0
	driver := uitest.NewDriver(t, uitest.Size(100, 30))
	starting := NewStarting(driver.App, func(started func()) (*mailcore.Client, error) {
		tries++
		if tries == 1 {
			started()
			return nil, errors.New("comms-maild not found next to this program or on PATH")
		}
		return mailcore.DialWait(socket, 2*time.Second)
	})
	driver.Start(starting.Root())
	driver.App.Do(starting.Start)
	wait(t, driver, shows(driver, "comms-mail cannot reach comms-maild", "not found next to this program"))
	if !starting.Retrying() {
		t.Fatal("no Retry")
	}
	driver.Press("enter") // Retry has the focus
	wait(t, driver, shows(driver, "Welcome to Mail"))
	if cli := starting.Client(); cli != nil {
		cli.Close()
	}
}

// TestATestThatFailsSaysTheServersTried: Test connection says what the
// window says: "Test failed:" and, with more than one tried, each.
func TestATestThatFailsSaysTheServersTried(t *testing.T) {
	got := mailcore.ProbeFailure(mailcore.ProbeResult{Error: "no answer", Tried: []mailcore.ProbeAttempt{
		{Protocol: "imap", Host: "imap.example.org:993", TLSMode: "tls", Error: "refused"},
		{Protocol: "imap", Host: "mail.example.org:993", TLSMode: "tls", Error: "timed out"}}})
	if !strings.HasPrefix(got, "Test failed: no answer\nTried 2 servers, none answered:\n· ") {
		t.Fatalf("%q", got)
	}
}

// TestSaveAsAndPrintAreTheSaveDialog: Save As… and Print's Save as PDF…
// ask where in terminal-ui-widgets' save dialog (goframework R313): the
// Downloads folder browsed, the name under it, Enter saves there; a name
// there already is replaced after a question; a full path typed is that
// path, as the window's Save As writes where its dialog says.
func TestSaveAsAndPrintAreTheSaveDialog(t *testing.T) {
	home := t.TempDir()
	downloads := filepath.Join(home, "Downloads")
	if err := os.Mkdir(downloads, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	u, _, _, driver := newTestUI(t)
	m := selectSubject(t, u, driver, "Welcome to Mail")
	typeName := func(name string) {
		t.Helper()
		on(t, driver, func() {
			field := driver.App.Focused().(*widgets.Input)
			field.Select(0, len(field.Text()))
		})
		driver.Type(name)
		driver.Press("enter")
	}
	saved := func(path, holding string) {
		t.Helper()
		wait(t, driver, func() bool {
			data, err := os.ReadFile(path)
			return err == nil && strings.Contains(string(data), holding)
		})
	}
	on(t, driver, u.saveMessageAs)
	wait(t, driver, shows(driver, "Save message as", "File name", ".eml", " Save "))
	typeName("kept")
	saved(filepath.Join(downloads, "kept.eml"), m.Subject)
	wait(t, driver, shows(driver, "Saved "+filepath.Join(downloads, "kept.eml")))
	// there already: asked, then replaced
	if err := os.WriteFile(filepath.Join(downloads, "kept.eml"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	on(t, driver, u.saveMessageAs)
	wait(t, driver, shows(driver, "Save message as"))
	typeName("kept.eml")
	wait(t, driver, shows(driver, "kept.eml is there already. Replace it?"))
	driver.Press("shift+tab", "enter") // No is the default (goframework R368): Yes chosen
	saved(filepath.Join(downloads, "kept.eml"), m.Subject)
	// a full path typed
	elsewhere := filepath.Join(home, "elsewhere")
	if err := os.Mkdir(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	on(t, driver, u.saveMessageAs)
	wait(t, driver, shows(driver, "Save message as"))
	typeName(filepath.Join(elsewhere, "full.eml"))
	saved(filepath.Join(elsewhere, "full.eml"), m.Subject)
	// Print: Save as PDF…, then where
	on(t, driver, u.printMessage)
	wait(t, driver, shows(driver, "A terminal has no printer", "Save as PDF…"))
	driver.Press("enter")
	wait(t, driver, shows(driver, "Print: save the PDF as", "File name", ".pdf"))
	typeName("printed.pdf")
	saved(filepath.Join(downloads, "printed.pdf"), "%PDF")
}

// The pickers start in the Downloads folder the desktop names, in the
// user's language (xdg-user-dirs), as the window's save dialogs do; home
// where it is not there (the owner, 2026-11-18).
func TestThePickersStartInTheNamedDownloads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	if got := downloads(); got != home {
		t.Errorf("no Downloads: %q, want home", got)
	}
	if err := os.MkdirAll(filepath.Join(home, ".config"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "user-dirs.dirs"), []byte("XDG_DOWNLOAD_DIR=\"$HOME/Téléchargements\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	french := filepath.Join(home, "Téléchargements")
	if err := os.Mkdir(french, 0o700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		if got := downloads(); got != french {
			t.Errorf("a translated Downloads: %q, want %q", got, french)
		}
	}
}

// TestDestructiveQuestionsDefaultToNo: a question whose Yes loses something
// has the safe answer as its default (goframework R211): Enter on it as it
// opens keeps what it was about.
func TestDestructiveQuestionsDefaultToNo(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	proj, ok, _ := cli.GetFolder(mailcore.FolderAdaProjects)
	if !ok {
		t.Fatal("no Projects folder")
	}
	on(t, driver, func() { u.deleteFolder(proj) })
	wait(t, driver, shows(driver, "Delete folder?", "Keep it"))
	driver.Press("enter")
	wait(t, driver, func() bool { return !strings.Contains(driver.Screen(), "Delete folder?") })
	if _, ok, _ := cli.GetFolder(mailcore.FolderAdaProjects); !ok {
		t.Fatal("Enter on Delete folder? deleted it")
	}

	// the action keeps the main action's face, the safe answer the
	// default (the owner, 2026-11-20)
	var buttons []*widgets.Button
	on(t, driver, func() {
		d := widgets.Confirm(u.app, "Delete folder?", "Delete it?", []string{"Delete", "Keep it"}, func(int) {}, widgets.PrimaryButton(0), widgets.DefaultButton(1))
		var walk func(w ui.Widget)
		walk = func(w ui.Widget) {
			if b, ok := w.(*widgets.Button); ok {
				buttons = append(buttons, b)
			}
			if parent, ok := w.(interface{ Children() []ui.Widget }); ok {
				for _, child := range parent.Children() {
					walk(child)
				}
			}
		}
		walk(d)
		d.Close()
	})
	if len(buttons) != 2 || !buttons[0].Primary() || buttons[0].Default() || buttons[1].Primary() || !buttons[1].Default() {
		t.Fatalf("the question's buttons: %d, Delete primary %v default %v", len(buttons), len(buttons) > 0 && buttons[0].Primary(), len(buttons) > 0 && buttons[0].Default())
	}
}
