package mailtui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/terminal-ui/uitest"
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
func newTestUI(t *testing.T) (*UI, *mailcore.Client, mailcore.Store, *uitest.Driver) {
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
	driver := uitest.NewDriver(t, uitest.Size(120, 40))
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

// TestTheIndexShowsTheFoldersAndTheInbox: every account's folders, the
// first Inbox's messages, newest first, unread ones marked N.
func TestTheIndexShowsTheFoldersAndTheInbox(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	driver.Settle()
	screen := driver.Screen()
	for _, want := range []string{"Folders", "Inbox", "Sent", "Trash", "Ada Lovelace", "Ada (work)", "Welcome to Mail on goframework.io"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("no %q:\n%s", want, screen)
		}
	}
	if u.folder.Kind != mailcore.FolderInbox {
		t.Fatalf("showing %+v, want an Inbox", u.folder)
	}
	if !slices.IsSortedFunc(u.rows, func(a, b mailcore.Message) int { return b.Date.Compare(a.Date) }) {
		t.Fatal("not newest first")
	}
	if !strings.Contains(screen, "N*+") {
		t.Fatalf("the welcome (unread, starred, attached) is not marked N*+:\n%s", screen)
	}
}

// TestReadingAMessage: Enter reads it (headers, text, attachments), marks
// it read; q goes back to the list.
func TestReadingAMessage(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	driver.Press("home", "enter")
	wait(t, driver, shows(driver, "From:", "Subject: Welcome to Mail on goframework.io", "Attached:"))
	if u.screen != u.reader.root {
		t.Fatal("Enter did not open the reader")
	}
	id := u.reader.msg.ID
	wait(t, driver, func() bool {
		m, _, _ := cli.GetMessage(id)
		return m.Read
	})
	driver.Press("q")
	wait(t, driver, shows(driver, "Folders"))
	if u.screen != u.index {
		t.Fatal("q did not go back")
	}
}

// TestHTMLIsReadAsText: h shows the HTML part as text (codecs-text-html,
// through mailcore.HTMLToText), and again the plain part.
func TestHTMLIsReadAsText(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	i := slices.IndexFunc(u.rows, func(m mailcore.Message) bool { return strings.Contains(m.Subject, "desktop-ui Weekly") })
	if i < 0 {
		t.Fatal("no newsletter in the demo Inbox")
	}
	driver.App.Do(func() { u.messages.SetSelected(i); u.openSelected() })
	wait(t, driver, shows(driver, "Open HTML shows it as it was sent"))
	driver.Press("h")
	wait(t, driver, shows(driver, "HTML as text", "The logo above is part of this"))
	if strings.Contains(driver.Screen(), "<p>") {
		t.Fatalf("tags on the screen:\n%s", driver.Screen())
	}
	driver.Press("h")
	wait(t, driver, shows(driver, "Open HTML shows it as it was sent"))
}

// TestDeleteWaitsAndUndoes: d takes the message off the list at once,
// comms-maild holding it; u puts it back, the store never touched.
func TestDeleteWaitsAndUndoes(t *testing.T) {
	u, _, store, driver := newTestUI(t)
	driver.Press("home")
	driver.Settle()
	victim := u.rows[0]
	driver.Press("d")
	wait(t, driver, shows(driver, "Deleted · u to undo"))
	wait(t, driver, hides(driver, victim.Subject))
	if m, ok := store.GetMessage(victim.ID); !ok || m.Folder != victim.Folder {
		t.Fatal("the store deleted it inside the undo window")
	}
	driver.Press("u")
	wait(t, driver, shows(driver, victim.Subject))
	wait(t, driver, hides(driver, "u to undo"))
	time.Sleep(200 * time.Millisecond)
	if m, ok := store.GetMessage(victim.ID); !ok || m.Folder != victim.Folder {
		t.Fatal("an undone delete reached the store")
	}
}

// TestWritingAndSending: m opens Write; what is typed goes out (the demo
// files it in Sent), and the list comes back.
func TestWritingAndSending(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	driver.Press("m")
	wait(t, driver, shows(driver, "Write", "Ctrl+S send"))
	driver.Type("bob@example.org")
	driver.Press("tab", "tab", "tab")
	driver.Type("Lunch on Friday")
	driver.Press("tab")
	driver.Type("Shall we?")
	driver.Press("ctrl+s")
	wait(t, driver, shows(driver, "Sent"))
	wait(t, driver, func() bool { return u.screen == u.index })
	sent, ok := mailcore.SpecialFolderClient(cli, u.folder.AccountID, mailcore.FolderSent)
	if !ok {
		t.Fatal("no Sent folder")
	}
	rows, _ := cli.ListMessages(sent.ID, mailcore.Filter{Query: "Lunch on Friday"})
	if len(rows) != 1 || rows[0].To != "bob@example.org" {
		t.Fatalf("in Sent: %+v", rows)
	}
	m, _, _ := cli.GetMessage(rows[0].ID)
	if !strings.Contains(m.Body, "Shall we?") {
		t.Fatalf("the text sent: %q", m.Body)
	}
}

// TestReplyIsPreparedByTheDaemon: r writes to the sender, Re: and the
// quote, as every front end does.
func TestReplyIsPreparedByTheDaemon(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	driver.Press("home")
	driver.Settle()
	first := u.rows[0]
	driver.Press("r")
	wait(t, driver, shows(driver, "Write · Reply"))
	if got := u.writer.subject.Text(); got != "Re: "+first.Subject {
		t.Fatalf("subject %q", got)
	}
	if !strings.Contains(u.writer.to.Text(), "hello@thunderbird.example") {
		t.Fatalf("to %q", u.writer.to.Text())
	}
	if !strings.Contains(u.writer.body.Text(), "> ") {
		t.Fatalf("no quote: %q", u.writer.body.Text())
	}
	driver.Type("Thanks!") // the text has the focus
	driver.Press("escape")
	wait(t, driver, shows(driver, "Keep what is written as a draft?"))
	driver.Press("right", "enter") // Discard
	wait(t, driver, func() bool { return u.screen == u.index })
}

// TestSearch: / filters the folder by the daemon's search; Escape clears.
func TestSearch(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	all := len(u.rows)
	driver.Press("/")
	driver.Type("Welcome")
	driver.Press("enter")
	wait(t, driver, shows(driver, `"Welcome"`))
	if len(u.rows) == 0 || len(u.rows) >= all {
		t.Fatalf("%d of %d rows", len(u.rows), all)
	}
	for _, m := range u.rows {
		if !strings.Contains(strings.ToLower(m.Subject+m.Body+m.From), "welcome") {
			t.Fatalf("a row that does not match: %q", m.Subject)
		}
	}
	driver.Press("escape")
	wait(t, driver, hides(driver, `"Welcome"`))
	if len(u.rows) != all {
		t.Fatalf("cleared: %d rows, want %d", len(u.rows), all)
	}
}

// TestHelpListsTheKeys: ? shows the keys.
func TestHelpListsTheKeys(t *testing.T) {
	_, _, _, driver := newTestUI(t)
	driver.Press("?")
	wait(t, driver, shows(driver, "Keys · comms-mail", "reply, reply to all, forward"))
}

// TestAnAccountIsAddedWithItsPasswordMasked: A › Add: the hosts guessed
// from the address, the password never on the screen, the account kept.
func TestAnAccountIsAddedWithItsPasswordMasked(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	before := len(u.accounts)
	driver.App.Do(func() { u.accountForm(nil) })
	wait(t, driver, shows(driver, "Add an account"))
	driver.Type("grace@fastmail.com") // the address has the focus
	driver.Press("shift+tab")         // leaving it guesses the hosts
	wait(t, driver, shows(driver, "Guessed from the address"))
	driver.Type("Grace")
	driver.Press("tab", "tab", "tab", "tab", "tab", "tab")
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
	accounts, _ := cli.Accounts()
	i := slices.IndexFunc(accounts, func(a mailcore.Account) bool { return a.Address == "grace@fastmail.com" })
	if i < 0 {
		t.Fatalf("accounts %+v", accounts)
	}
	cfg, err := cli.AccountConfig(accounts[i].ID)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IMAP.Host == "" || cfg.SMTP.Host == "" || cfg.Name != "Grace" {
		t.Fatalf("kept %+v", cfg)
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

// TestAttachmentsAreListedAndSaved: the newsletter's picture is listed,
// and saved under its own name, never over a file there.
func TestAttachmentsAreListedAndSaved(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	i := slices.IndexFunc(u.rows, func(m mailcore.Message) bool { return strings.Contains(m.Subject, "desktop-ui Weekly") })
	driver.App.Do(func() { u.messages.SetSelected(i); u.openSelected() })
	wait(t, driver, shows(driver, "Attached: logo.png"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "logo.png"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	driver.App.Do(func() { u.reader.saveIn(dir, u.reader.attachments()) })
	wait(t, driver, shows(driver, "Saved "))
	if mine, _ := os.ReadFile(filepath.Join(dir, "logo.png")); string(mine) != "mine" {
		t.Fatal("a save wrote over a file")
	}
	saved, err := os.ReadFile(filepath.Join(dir, "logo-01.png"))
	// the demo store's attachments are words standing in for the file
	if err != nil || string(saved) != "logo.png (demo attachment)\n" {
		t.Fatalf("saved %d bytes %q, %v; parts %+v", len(saved), saved, err, u.reader.msg.Parts)
	}
}

// TestADraftIsKeptAndSentWithAttachments: Ctrl+P keeps what is written in
// Drafts; sent with a file, the draft goes and the file goes with it.
func TestADraftIsKeptAndSentWithAttachments(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	driver.Press("m")
	wait(t, driver, shows(driver, "Ctrl+S send"))
	driver.Type("bob@example.org")
	driver.Press("tab", "tab", "tab")
	driver.Type("Notes for Friday")
	driver.Press("ctrl+p")
	wait(t, driver, shows(driver, "Kept in Drafts"))
	draft := u.writer.draft
	if draft == "" {
		t.Fatal("no draft id")
	}
	drafts, _ := mailcore.SpecialFolderClient(cli, u.folder.AccountID, mailcore.FolderDrafts)
	if rows, _ := cli.ListMessages(drafts.ID, mailcore.Filter{Query: "Notes for Friday"}); len(rows) != 1 {
		t.Fatalf("in Drafts: %+v", rows)
	}
	driver.App.Do(func() {
		u.writer.files = []mailcore.AttachedFile{{Name: "agenda.txt", MIME: "text/plain", Data: []byte("1. lunch")}}
		u.writer.drawAttached()
	})
	wait(t, driver, shows(driver, "Attached: agenda.txt"))
	driver.Press("ctrl+s")
	wait(t, driver, func() bool { return u.screen == u.index })
	if rows, _ := cli.ListMessages(drafts.ID, mailcore.Filter{Query: "Notes for Friday"}); len(rows) != 0 {
		t.Fatalf("the draft stayed: %+v", rows)
	}
	sent, _ := mailcore.SpecialFolderClient(cli, u.folder.AccountID, mailcore.FolderSent)
	rows, _ := cli.ListMessages(sent.ID, mailcore.Filter{Query: "Notes for Friday"})
	if len(rows) != 1 || !slices.Contains(rows[0].Attachments, "agenda.txt") {
		t.Fatalf("in Sent: %+v", rows)
	}
}

// A refresh (mail fetched, a move landing) leaves the folder list's
// cursor where it is, not back on the open folder: Enter then opens the
// folder chosen (e2e TestSmoke's flake, 2026-11-15).
func TestARefreshKeepsTheFolderCursor(t *testing.T) {
	u, _, _, driver := newTestUI(t)
	on := func(fn func()) { // fn on the UI goroutine, which runs it as the driver settles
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
	var chosen, open int
	var openID mailcore.FolderID
	on(func() {
		openID = u.folder.ID
		chosen, open = -1, -1
		for i, r := range u.folderRows {
			switch {
			case r.folder.ID == openID:
				open = i
			case r.folder.ID != "" && chosen < 0:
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
	on(func() {
		u.reloadFolders()
		at, still = u.folders.Selected(), u.folder.ID
	})
	if at != chosen || still != openID {
		t.Fatalf("after a refresh the cursor is on row %d (chosen %d, open %d), the open folder %s (was %s)", at, chosen, open, still, openID)
	}
}

// TestTheWindowsMenusAndKeys: what the window does from its folder and
// message menus is in the palette here, through the same comms-maild
// calls (Mark Folder Read, New Folder…, Mute Thread, Add sender to VIP),
// and the window's keys a terminal has too (Ctrl+F, Ctrl+U, #, e).
func TestTheWindowsMenusAndKeys(t *testing.T) {
	u, cli, _, driver := newTestUI(t)
	var inbox mailcore.Folder
	wait(t, driver, shows(driver, "Inbox ·"))
	driver.App.Do(func() { inbox = u.folder })
	wait(t, driver, func() bool { return inbox.ID != "" })
	driver.App.Do(u.markFolderRead)
	wait(t, driver, shows(driver, "Folder marked read"))
	if unread, _, err := cli.UnreadAll(); err != nil || unread[inbox.ID] != 0 {
		t.Fatalf("unread after Mark Folder Read: %v %v", unread[inbox.ID], err)
	}
	driver.App.Do(func() { u.newFolder(false) })
	wait(t, driver, shows(driver, "New Folder: folder name"))
	driver.Type("Receipts")
	driver.Press("enter")
	wait(t, driver, shows(driver, "Created Receipts"))
	folders, err := cli.ListFolders(inbox.AccountID)
	if err != nil || !slices.ContainsFunc(folders, func(f mailcore.Folder) bool { return f.Name == "Receipts" }) {
		t.Fatalf("folders %+v %v", folders, err)
	}
	driver.App.Do(func() { u.messages.SetSelected(0) })
	driver.App.Do(u.addVIP)
	wait(t, driver, shows(driver, "VIP: "))
	driver.App.Do(u.muteThread)
	wait(t, driver, shows(driver, "Muted thread"))
	// The window's keys.
	driver.App.Do(func() { u.messages.Focus() })
	driver.Press("ctrl+u")
	wait(t, driver, shows(driver, "Source · q closes"))
	driver.Press("q")
	driver.Press("ctrl+f")
	wait(t, driver, shows(driver, "Search "+inbox.Name+" — Escape cancels"))
	driver.Press("escape")
	driver.App.Do(func() { u.messages.Focus() })
	driver.Press("#")
	wait(t, driver, shows(driver, "u to undo"))
	driver.Press("u")
	wait(t, driver, shows(driver, "Undone"))
	driver.Press("e")
	wait(t, driver, shows(driver, "Subject:", "Date:"))
	driver.Press("q")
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
