package e2e

// The smoke test's host part (the owner, 2026-11-15: the pre-try gate,
// which is also the app's regression test): a mail server of the test's
// own on the loopback interface (e2e/mailserver: internal/mailtest's IMAP
// over TLS and SMTP with STARTTLS, its certificate trusted by comms-maild
// through SSL_CERT_FILE), comms-maild in an empty home, and the terminal UI
// in a pseudo-terminal doing a first session through its keys: an account
// added through its form (the place for passwords chosen first), the mail
// fetched and read, a reply, a new message with a file, a search, a delete
// and a move that reach the server, another folder; the web UI's server;
// the desktop UI's headless frame. Each step is small and named. The real
// window, the real terminal and the browser are the VM part:
// e2e/smoke/vm.py, run by goframework's tools/pretry.py.
//
// After every change: go test ./e2e/. Before a hand-off:
// python3 ~/go/src/goframework.io/tools/pretry.py comms-mail.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"goframework.io/app-plugin/apptest"
)

// step runs one named step as a subtest, so a failure names what broke;
// the steps after a failed one are skipped (they build on it).
func step(t *testing.T, name string, do func(t *testing.T)) {
	t.Helper()
	if t.Failed() {
		t.Run(name, func(t *testing.T) { t.Skip("an earlier step failed") })
		return
	}
	if !t.Run(name, do) {
		t.Fail()
	}
}

const smokeWait = 15 * time.Second

// listening waits until something answers at address.
func listening(t *testing.T, address string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if connection, err := net.DialTimeout("tcp", address, time.Second); err == nil {
			connection.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("nothing listens at %s", address)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// within waits until holds is true, or fails the test with what it says.
func within(t *testing.T, what string, timeout time.Duration, holds func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		ok, seen := holds()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %v; seen: %s", what, timeout, seen)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// mailServer is e2e/mailserver running: its addresses, its certificate,
// the folder the mail sent lands in.
type mailServer struct {
	imap, smtp, control string
	cert, spool         string
}

// boxes are the server's mailboxes now: each one's subjects.
func (thisRef *mailServer) boxes(t *testing.T) map[string][]string {
	t.Helper()
	response, err := http.Get("http://" + thisRef.control + "/boxes")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var rows map[string][]struct{ Subject string }
	if err := json.NewDecoder(response.Body).Decode(&rows); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for box, list := range rows {
		for _, row := range list {
			out[box] = append(out[box], row.Subject)
		}
	}
	return out
}

// sent are the messages the SMTP server took, whole.
func (thisRef *mailServer) sent() []string {
	names, _ := filepath.Glob(filepath.Join(thisRef.spool, "*.eml"))
	var out []string
	for _, name := range names {
		data, _ := os.ReadFile(name)
		out = append(out, string(data))
	}
	return out
}

// sentHolding waits for a message sent holding every one of want.
func (thisRef *mailServer) sentHolding(t *testing.T, want ...string) string {
	t.Helper()
	var found string
	within(t, "the SMTP server's message with "+strings.Join(want, ", "), smokeWait, func() (bool, string) {
		for _, message := range thisRef.sent() {
			all := true
			for _, each := range want {
				all = all && strings.Contains(message, each)
			}
			if all {
				found = message
				return true, ""
			}
		}
		return false, strings.Join(thisRef.sent(), "\n-----\n")
	})
	return found
}

// button clicks word on the screen's line that holds row (a form's row of
// buttons: "Find    Test    Cancel    Save"), where a word alone could be
// in a note above it.
func (thisRef *tty) button(t *testing.T, row, word string) {
	t.Helper()
	thisRef.waitFor(t, "the row "+row, smokeWait, row)
	for y, line := range thisRef.screen.Screen() {
		if at := strings.Index(line, row); at >= 0 {
			if in := strings.Index(line[at:], word); in >= 0 {
				x := len([]rune(line[:at+in])) + len([]rune(word))/2 + 1
				thisRef.send(t, fmt.Sprintf("\x1b[<0;%d;%dM", x, y+1))
				time.Sleep(20 * time.Millisecond)
				thisRef.send(t, fmt.Sprintf("\x1b[<0;%d;%dm", x, y+1))
				return
			}
		}
	}
	t.Fatalf("%s: no %q on the screen:\n%s", thisRef.name, row, thisRef.text())
}

// clickRight clicks text where the screen shows it right of column (a
// menu over the list, where the folders on the left hold the same name).
func (thisRef *tty) clickRight(t *testing.T, text string, column int) {
	t.Helper()
	var x, y int
	thisRef.waitUntil(t, text+" right of the folders", smokeWait, func(string) bool {
		for row, line := range thisRef.screen.Screen() {
			runes := []rune(line)
			if len(runes) <= column {
				continue
			}
			if at := strings.Index(string(runes[column:]), text); at >= 0 {
				x, y = column+len([]rune(string(runes[column:])[:at]))+len([]rune(text))/2+1, row+1
				return true
			}
		}
		return false
	})
	thisRef.send(t, fmt.Sprintf("\x1b[<0;%d;%dM", x, y))
	time.Sleep(20 * time.Millisecond)
	thisRef.send(t, fmt.Sprintf("\x1b[<0;%d;%dm", x, y))
}

func contains(list []string, want string) bool {
	for _, each := range list {
		if strings.Contains(each, want) {
			return true
		}
	}
	return false
}

func TestSmoke(t *testing.T) {
	top := t // what is started lives for the whole smoke, not for the step that starts it
	serverBinary := apptest.Build(t, "github.com/codemodify/comms-mail/e2e/mailserver")
	maildBinary := apptest.Build(t, "github.com/codemodify/comms-mail/cmd/comms-maild")
	tuiBinary := apptest.Build(t, "github.com/codemodify/comms-mail/cmd/comms-mail-tui")
	wuiBinary := apptest.Build(t, "github.com/codemodify/comms-mail/cmd/comms-mail-wui")
	guiBinary := apptest.Build(t, "github.com/codemodify/comms-mail/cmd/comms-mail")
	server := &mailServer{imap: apptest.Address(t), smtp: apptest.Address(t), control: apptest.Address(t)}
	serverPlaces := apptest.NewPlaces(t)
	server.cert = filepath.Join(serverPlaces.Home, "mailtest.pem")
	server.spool = filepath.Join(serverPlaces.Home, "sent")
	places := apptest.NewPlaces(t)
	places.Set("SSL_CERT_FILE", server.cert)     // the mail server's certificate, and no other, is trusted
	places.Set("COMMS_MAIL_DNS", "127.0.0.1:1")  // the sender checks never reach a real resolver
	places.Set("COMMS_MAIL_NO_NOTIFY", "1")      // no desktop notifications
	places.Set("GOFRAMEWORK_SYSTEM_OPEN", "off") // no browser, ever
	socket := filepath.Join(places.Runtime, "comms-maild.sock")
	web, wui := "ws://"+apptest.Address(t)+"/clients", apptest.Address(t)
	var tui *tty

	step(t, "mail server starts on the loopback interface (IMAP over TLS, SMTP with STARTTLS)", func(t *testing.T) {
		apptest.Start(top, serverBinary, apptest.Options{Env: serverPlaces.Environ(), Args: []string{
			"--imap", server.imap, "--smtp", server.smtp, "--control", server.control, "--cert", server.cert, "--spool", server.spool}})
		listening(t, server.control)
		if got := server.boxes(t)["INBOX"]; len(got) != 3 {
			t.Fatalf("the seeded Inbox: %q", got)
		}
	})
	step(t, "comms-maild starts in an empty home", func(t *testing.T) {
		apptest.Start(top, maildBinary, apptest.Options{Env: places.Environ(),
			Args:      []string{"--socket", socket, "--web", web, "--wui", wui},
			Addresses: []string{"unix://" + socket}})
	})
	step(t, "terminal UI: its first screen says there is no account", func(t *testing.T) {
		tui = startTTY(top, "tui", tuiBinary, places.Environ(), "--socket", socket)
		tui.waitFor(t, "no account", smokeWait, "No account yet")
		tui.save("first")
	})
	// (Test is left out here: on a port of no convention it tries the
	// server in plain text, where the account saved uses TLS; the VM's
	// smoke has it as a step of its own.)
	// The terminal in memory speaks the kitty keyboard protocol: the
	// window's own Ctrl+, and Ctrl+Enter are sent as it encodes them.
	step(t, "terminal UI: Settings (Ctrl+,) › Accounts › Add opens the account form; name, address, servers, username, password typed", func(t *testing.T) {
		tui.send(t, keyCtrlComma)
		tui.waitFor(t, "Settings", smokeWait, "Accounts", "Signatures", "Filters", "Appearance")
		tui.button(t, "Add  Edit", "Add")
		tui.waitFor(t, "the form", smokeWait, "Add an account", "Server", "Sending", "Find settings", "Test connection")
		tui.send(t, keyBackTab) // from the address up to the name
		tui.typeText(t, "Ada Lovelace")
		tui.send(t, keyTab)
		tui.typeText(t, "ada@example.org")
		tui.send(t, keyTab) // Find settings
		tui.send(t, keyTab) // the protocol, IMAP
		for i, field := range []string{server.imap, server.smtp, "ada"} {
			tui.send(t, keyTab)
			if i == 1 {
				tui.send(t, keyTab) // past Test connection
			}
			tui.send(t, ctrl('e'))
			tui.send(t, ctrl('u')) // what was guessed from the address
			tui.typeText(t, field)
		}
		tui.send(t, keyTab)
		tui.typeText(t, "secret")
		tui.waitFor(t, "the form filled", smokeWait, server.imap, server.smtp, "••••••")
		tui.save("form")
	})
	step(t, "terminal UI: Save account asks where passwords are kept first (an encrypted file), then keeps the account", func(t *testing.T) {
		tui.button(t, "Cancel    Save account", "Save account")
		tui.waitFor(t, "the places for passwords", smokeWait, "Where passwords and sign-ins are kept", "an encrypted file")
		tui.save("places")
		tui.click(t, "an encrypted file")
		tui.waitFor(t, "the passphrase form", smokeWait, "Once more")
		tui.typeText(t, "a long passphrase")
		tui.send(t, keyTab)
		tui.typeText(t, "a long passphrase")
		tui.send(t, keyEnter)
		tui.waitFor(t, "the account saved", smokeWait, "Saved", "ada@example.org")
		tui.save("saved")
		tui.button(t, "mail.json", "Close")
		tui.waitFor(t, "the Mail tab", smokeWait, "≡ Menu", "Folders")
	})
	step(t, "terminal UI: the title bar's Fetch gets the mail: the Inbox lists the three messages", func(t *testing.T) {
		tui.button(t, "≡ Menu  Fetch", "Fetch")
		tui.waitFor(t, "the Inbox", smokeWait, "Inbox", "Lunch on Friday?", "Release notes", "Quarterly report")
		tui.save("inbox")
	})
	step(t, "terminal UI: a message shows in the reading pane; Return opens it in a tab, its file listed; Ctrl+W closes it", func(t *testing.T) {
		tui.click(t, "Release notes")
		tui.waitFor(t, "the reading pane", smokeWait, "Message", "Security", "Source", "notes.txt", "Save All")
		tui.send(t, keyEnter)
		tui.waitFor(t, "the message's tab", smokeWait, "Release notes", "The draft of the release notes is attached.", "notes.txt", "Save All")
		tui.save("reader")
		tui.send(t, ctrl('w'))
		tui.waitFor(t, "the list", smokeWait, "Folders", "Quarterly report")
	})
	step(t, "terminal UI: Save All is the window's: a folder asked for, every attachment written there under its own name, over a file of that name", func(t *testing.T) {
		downloads := filepath.Join(places.Home, "Downloads") // where the picker starts; no folders in it
		if err := os.MkdirAll(downloads, 0o700); err != nil {
			t.Fatal(err)
		}
		old := filepath.Join(downloads, "notes.txt")
		if err := os.WriteFile(old, []byte("an older notes.txt"), 0o600); err != nil {
			t.Fatal(err)
		}
		tui.click(t, "Release notes")
		tui.button(t, "Save All", "Save All")
		tui.waitFor(t, "the folder picker", smokeWait, "Save all attachments in")
		tui.save("save-all")
		tui.send(t, ctrl('d')) // the folder shown
		tui.waitFor(t, "saved", smokeWait, "Saved 1 attachment(s) to "+downloads)
		data, err := os.ReadFile(old)
		if err != nil || string(data) == "an older notes.txt" {
			t.Fatalf("notes.txt: %q %v\n%s", data, err, tui.text())
		}
		if _, err := os.Stat(filepath.Join(downloads, "notes-01.txt")); err == nil {
			t.Fatal("Save All numbered notes.txt, where the window writes over it")
		}
	})
	step(t, "terminal UI: r replies; Ctrl+Enter sends it through the SMTP server", func(t *testing.T) {
		tui.click(t, "Lunch on Friday?")
		tui.send(t, "r")
		tui.waitFor(t, "the reply", smokeWait, "Send  Save  Attach  Close", "Re: Lunch on Friday?")
		tui.typeText(t, "Yes, Friday works. ")
		tui.save("reply")
		tui.send(t, keyCtrlEnter)
		server.sentHolding(t, "Subject: Re: Lunch on Friday?", "Yes, Friday works.", "In-Reply-To:")
		tui.waitFor(t, "the list again", smokeWait, "Folders", "Quarterly report")
	})
	step(t, "terminal UI: c writes a new message with a file (Attach); it is sent with it", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(places.Home, "agenda.txt"), []byte("1. the release\n2. lunch\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		tui.send(t, "c")
		tui.waitFor(t, "Write", smokeWait, "Send  Save  Attach  Close")
		tui.typeText(t, "kai@example.org")
		time.Sleep(300 * time.Millisecond)
		tui.send(t, keyEscape) // the address book's suggestions, when there are
		for range 3 {          // Cc, Bcc, Subject
			tui.send(t, keyTab)
		}
		tui.typeText(t, "Agenda for Friday")
		tui.send(t, keyTab)
		tui.typeText(t, "The agenda is attached.")
		tui.button(t, "Send  Save  Attach", "Attach")
		tui.waitFor(t, "the file picker", smokeWait, "agenda.txt")
		tui.save("picker")
		tui.click(t, "agenda.txt")
		tui.send(t, keyEnter)
		tui.waitFor(t, "the file attached", smokeWait, "Attached  agenda.txt (")
		tui.save("write")
		tui.send(t, keyCtrlEnter)
		server.sentHolding(t, "Subject: Agenda for Friday", "The agenda is attached.", "agenda.txt")
		tui.waitFor(t, "the list again", smokeWait, "Folders", "Quarterly report")
	})
	step(t, "terminal UI: Ctrl+F is the window's Search (a word of a subject, in another case); Clear shows it whole again", func(t *testing.T) {
		tui.send(t, ctrl('f'))
		tui.waitFor(t, "the Search dialog", smokeWait, "All folders", "On the server too")
		tui.typeText(t, "quarterly")
		tui.send(t, keyEnter)
		tui.waitUntil(t, "only the report", smokeWait, func(screen string) bool {
			return strings.Contains(screen, "Quarterly report") && !strings.Contains(screen, "Release notes")
		})
		tui.save("search")
		tui.send(t, ctrl('f'))
		tui.button(t, "Clear", "Clear")
		tui.waitFor(t, "the whole folder", smokeWait, "Quarterly report", "Release notes", "Lunch on Friday?")
	})
	step(t, "terminal UI: d deletes a message, Ctrl+Z undoes it", func(t *testing.T) {
		tui.click(t, "Release notes")
		tui.send(t, "d")
		tui.waitUntil(t, "the message gone", smokeWait, func(screen string) bool { return !strings.Contains(screen, "Release notes") })
		tui.send(t, ctrl('z'))
		tui.waitFor(t, "the message back", smokeWait, "Release notes")
	})
	step(t, "terminal UI: d deletes a message; it leaves the server's Inbox", func(t *testing.T) {
		tui.click(t, "Quarterly report")
		tui.send(t, "d")
		tui.waitUntil(t, "the message gone", smokeWait, func(screen string) bool { return !strings.Contains(screen, "Quarterly report") })
		within(t, "the server's Inbox without it", 3*smokeWait, func() (bool, string) {
			inbox := server.boxes(t)["INBOX"]
			return !contains(inbox, "Quarterly report"), strings.Join(inbox, ", ")
		})
	})
	step(t, "terminal UI: the message menu (Shift+F10) › Move to › Archive, on the server too", func(t *testing.T) {
		tui.click(t, "Lunch on Friday?")
		tui.send(t, keyShiftF10)
		tui.waitFor(t, "the message menu", smokeWait, "Open in New Tab", "Move to", "Print…", "Save As…")
		tui.click(t, "Move to")
		tui.clickRight(t, "Archive", 31) // in the submenu of folders, over the list
		tui.save("move")
		within(t, "the server's Archive with it", 3*smokeWait, func() (bool, string) {
			boxes := server.boxes(t)
			return contains(boxes["Archive"], "Lunch on Friday?"), fmt.Sprint(boxes)
		})
	})
	step(t, "terminal UI: the Archive folder shows the message moved", func(t *testing.T) {
		tui.click(t, "Archive")
		tui.waitFor(t, "Archive's list", smokeWait, "Archive  ·", "Lunch on Friday?")
		tui.save("archive")
	})
	step(t, "web UI: its server gives the page, sign-in off", func(t *testing.T) {
		apptest.Start(top, wuiBinary, apptest.Options{Env: places.Environ(),
			Args:      []string{"--listen", wui, "--daemon", web, "--socket", socket},
			Addresses: []string{"tcp://" + wui}})
		response, err := http.Get("http://" + wui + "/")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `id="list"`) {
			t.Fatalf("GET /: %d\n%.300s", response.StatusCode, body)
		}
		response, err = http.Get("http://" + wui + "/sign-in")
		if err != nil {
			t.Fatal(err)
		}
		var signIn struct{ On bool }
		json.NewDecoder(response.Body).Decode(&signIn)
		response.Body.Close()
		if response.StatusCode != http.StatusOK || signIn.On {
			t.Fatalf("GET /sign-in: %d, on %v", response.StatusCode, signIn.On)
		}
	})
	step(t, "desktop UI: paints a frame offscreen on the same comms-maild", func(t *testing.T) {
		folder := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		command := exec.CommandContext(ctx, guiBinary, "-headless", "-socket", socket)
		command.Env, command.Dir = places.Environ(), folder
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
		data, err := os.ReadFile(filepath.Join(folder, "mail.png"))
		if err != nil || len(data) < 1000 {
			t.Fatalf("the frame: %d bytes, %v", len(data), err)
		}
		if out := os.Getenv("SMOKE_OUT"); out != "" {
			os.MkdirAll(out, 0o755)
			os.WriteFile(filepath.Join(out, "gui-headless.png"), data, 0o644)
		}
	})
	step(t, "terminal UI: Ctrl+L and Ctrl+C are not the terminal's redraw and quit; Alt+X quits", func(t *testing.T) {
		tui.send(t, ctrl('l')+ctrl('c'))
		time.Sleep(time.Second)
		select {
		case <-tui.ended:
			t.Fatal("Ctrl+L or Ctrl+C ended the terminal UI")
		default:
		}
		tui.quit(t, keyAltX)
	})
}
