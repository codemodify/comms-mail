// Package e2e runs comms-mail's programs as people run them: comms-maild
// built and started (goframework's apptest: folders of the test's own, no
// bus, no display; ready when it says READY=1), a mail server on 127.0.0.1
// (internal/mailtest) behind it, and the front ends' ways in: the Go client
// over the socket (the window's and the terminal's) and the web UI's
// program in front of comms-maild's WebSocket.
package e2e

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-mail/internal/mailtest"
	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/app-plugin/apptest"
	plugin "goframework.io/app-spec/protocol/transport/websocket"
)

// buildFlags are the programs' build flags: -race when the test is run
// with it (race_test.go).
var buildFlags []string

// freeAddress is an address on 127.0.0.1 nothing listens at now.
func freeAddress(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// rig is comms-maild running on an account of the mail server's.
type rig struct {
	places    *apptest.Places
	imap      *mailtest.IMAP
	smtp      *mailtest.SMTP
	socket    string
	web, wui  string // comms-maild's WebSocket, the web UI's address
	daemon    *apptest.Process
	cli       *mailcore.Client
	accountID string
}

func start(t *testing.T) *rig {
	t.Helper()
	r := &rig{places: apptest.NewPlaces(t), imap: mailtest.NewIMAP(t), smtp: mailtest.NewSMTP(t)}
	now := time.Now()
	r.imap.Deliver("INBOX", "Kai Nakamura <kai@example.org>", "Ada <ada@example.org>", "Lunch on Friday?", "Shall we try the new place?", now.Add(-2*time.Hour))
	r.imap.Deliver("INBOX", "Iris Patel <iris@example.org>", "Ada <ada@example.org>", "Release notes", "The draft is attached.", now.Add(-time.Hour))
	cfg := mailcore.MailConfig{SecretStore: mailcore.StorePlain, Accounts: []mailcore.AccountConfig{{
		ID: "ada", Name: "Ada", Address: "ada@example.org",
		IMAP: mailcore.ServerConfig{Host: r.imap.Addr, User: "ada", Pass: "secret", TLSMode: "plain"},
		SMTP: mailcore.ServerConfig{Host: r.smtp.Addr, User: "ada", Pass: "secret", TLSMode: "plain"},
	}}}
	data, _ := json.Marshal(cfg)
	if err := os.MkdirAll(filepath.Join(r.places.Config, "comms-mail"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.places.Config, "comms-mail", "mail.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	r.places.Set("COMMS_MAIL_NO_NOTIFY", "1")
	r.places.Set("COMMS_MAIL_DNS", "127.0.0.1:1") // the sender checks never reach a real resolver
	r.socket = filepath.Join(r.places.Runtime, "comms-maild.sock")
	r.web = "ws://" + freeAddress(t) + "/clients"
	r.wui = freeAddress(t)
	maild := apptest.Build(t, "github.com/codemodify/comms-mail/cmd/comms-maild", buildFlags...)
	r.daemon = apptest.Start(t, maild, apptest.Options{Env: r.places.Environ(),
		Args:      []string{"--socket", r.socket, "--web", r.web, "--wui", r.wui},
		Addresses: []string{"unix://" + r.socket}})
	cli, err := mailcore.DialWait(r.socket, 5*time.Second)
	if err != nil {
		t.Fatalf("%v\n%s", err, r.daemon.Output())
	}
	t.Cleanup(func() { cli.Close() })
	r.cli, r.accountID = cli, "ada"
	return r
}

func (r *rig) folder(t *testing.T, kind mailcore.FolderKind) mailcore.Folder {
	t.Helper()
	f, ok := mailcore.SpecialFolderClient(r.cli, r.accountID, kind)
	if !ok {
		t.Fatalf("no %v folder", kind)
	}
	return f
}

// TestTheDaemonSyncsReadsSendsAndUndoes: comms-maild, started as a user
// starts it, gets the account's mail from the IMAP server, reads a message
// whole, sends one with a file through SMTP (filed in Sent), holds a
// delete for its undo window (left out of the list, the server untouched)
// and takes it back, then lets one go through to the server.
func TestTheDaemonSyncsReadsSendsAndUndoes(t *testing.T) {
	r := start(t)
	if _, err := r.cli.Sync(r.accountID); err != nil {
		t.Fatalf("sync: %v\n%s", err, r.daemon.Output())
	}
	inbox := r.folder(t, mailcore.FolderInbox)
	var rows []mailcore.Message
	for deadline := time.Now().Add(10 * time.Second); len(rows) < 2; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the Inbox: %+v\n%s", rows, r.daemon.Output())
		}
		rows, _ = r.cli.ListMessages(inbox.ID, mailcore.Filter{})
	}
	i := slices.IndexFunc(rows, func(m mailcore.Message) bool { return m.Subject == "Lunch on Friday?" })
	if i < 0 {
		t.Fatalf("no Lunch on Friday? in %+v", rows)
	}
	lunch, _, err := r.cli.GetMessage(rows[i].ID)
	if err != nil || !strings.Contains(lunch.Body, "Shall we try the new place?") {
		t.Fatalf("reading it: %q %v", lunch.Body, err)
	}

	reply, err := r.cli.Prepare(mailcore.PrepareReply, lunch.ID)
	if err != nil {
		t.Fatal(err)
	}
	reply.Message.Body = "Yes!\n" + reply.Message.Body
	files := []mailcore.AttachedFile{{Name: "map.txt", MIME: "text/plain", Data: []byte("the corner of 5th and Main")}}
	if _, err := r.cli.SendFiles(r.accountID, reply.Message.IdentityID, reply.Message, "", files); err != nil {
		t.Fatalf("send: %v\n%s", err, r.daemon.Output())
	}
	delivered := r.smtp.Delivered()
	if len(delivered) != 1 || !strings.Contains(delivered[0], "Subject: Re: Lunch on Friday?") ||
		!strings.Contains(delivered[0], "map.txt") || !strings.Contains(delivered[0], "In-Reply-To:") {
		t.Fatalf("delivered %q", delivered)
	}

	other := rows[1-i]
	if _, err := r.cli.Remove([]mailcore.MessageID{other.ID}, "", "Delete", "Deleted", time.Minute); err != nil {
		t.Fatal(err)
	}
	if listed, _ := r.cli.ListMessages(inbox.ID, mailcore.Filter{}); slices.ContainsFunc(listed, func(m mailcore.Message) bool { return m.ID == other.ID }) {
		t.Fatal("a held delete still listed")
	}
	if _, err := r.cli.Undo(""); err != nil {
		t.Fatal(err)
	}
	if len(r.imap.Box("INBOX")) != 2 {
		t.Fatalf("the server lost a message to an undone delete: %+v", r.imap.Box("INBOX"))
	}
	archive := r.folder(t, mailcore.FolderArchive)
	if _, err := r.cli.Remove([]mailcore.MessageID{other.ID}, archive.ID, "Archive", "Archived", -1); err != nil {
		t.Fatalf("archive: %v\n%s", err, r.daemon.Output())
	}
	for deadline := time.Now().Add(10 * time.Second); len(r.imap.Box("Archive")) != 1; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the server's Archive: %+v; its commands %q", r.imap.Box("Archive"), r.imap.Commands())
		}
	}
}

// TestTheWebUIReachesTheDaemon: comms-mail-wui, started with sign-in on
// (--sign-in; off by default, TestTheWebUIWithSignInOff), gives a link
// good once; with it a browser has a session, the page,
// and its WebSocket through to comms-maild (which takes the web UI's
// token, from the file beside the socket, and the page's origin). The
// page has no Sign out (the owner, 2026-11-14), and POST /logout (kept,
// unlinked) ends the session.
func TestTheWebUIReachesTheDaemon(t *testing.T) {
	r := start(t)
	wui := apptest.Build(t, "github.com/codemodify/comms-mail/cmd/comms-mail-wui", buildFlags...)
	apptest.Start(t, wui, apptest.Options{Env: r.places.Environ(),
		Args:      []string{"--sign-in", "--listen", r.wui, "--daemon", r.web, "--socket", r.socket},
		Addresses: []string{"tcp://" + r.wui}})
	command := exec.Command(wui, "link", "--sign-in", "--listen", r.wui, "--socket", r.socket)
	command.Env = r.places.Environ()
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("link: %v %s", err, out)
	}
	link := strings.TrimSpace(string(out))
	if !strings.HasPrefix(link, "http://"+r.wui+"/") {
		t.Fatalf("link %q", link)
	}
	response, err := http.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	var session *http.Cookie
	for _, cookie := range response.Cookies() {
		session = cookie
	}
	if response.StatusCode != http.StatusOK || session == nil {
		t.Fatalf("the link: %d %v", response.StatusCode, session)
	}
	request, _ := http.NewRequest(http.MethodGet, "http://"+r.wui+"/clients", nil)
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Sec-WebSocket-Version", "13")
	request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	request.Header.Set("Sec-WebSocket-Protocol", plugin.Subprotocol)
	request.Header.Set("Origin", "http://"+r.wui)
	request.AddCookie(session)
	upgraded, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	upgraded.Body.Close()
	if upgraded.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("the page's WebSocket through to comms-maild: %s", upgraded.Status)
	}
	// and a page of another site, with the session even, is refused
	request.Header.Set("Origin", "http://evil.example")
	refused, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	refused.Body.Close()
	if refused.StatusCode != http.StatusForbidden {
		t.Fatalf("another site's page: %s", refused.Status)
	}

	// the page served has no Sign out, and the notice naming this
	// program's open; POST /logout ends the session: the page is refused
	pageRequest, _ := http.NewRequest(http.MethodGet, "http://"+r.wui+"/", nil)
	pageRequest.AddCookie(session)
	page, err := http.DefaultClient.Do(pageRequest)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	for _, want := range []string{`id="session-ended"`, "Session ended", "<code>comms-mail-wui open</code>"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the page has no %s", want)
		}
	}
	if strings.Contains(string(body), `id="sign-out"`) {
		t.Error("the page still has Sign out")
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	logoutRequest, _ := http.NewRequest(http.MethodPost, "http://"+r.wui+"/logout", nil)
	logoutRequest.Header.Set("Origin", "http://"+r.wui)
	logoutRequest.AddCookie(session)
	logout, err := noFollow.Do(logoutRequest)
	if err != nil {
		t.Fatal(err)
	}
	logout.Body.Close()
	if logout.StatusCode != http.StatusSeeOther {
		t.Errorf("logout: %s", logout.Status)
	}
	after, err := http.DefaultClient.Do(pageRequest)
	if err != nil {
		t.Fatal(err)
	}
	after.Body.Close()
	if after.StatusCode != http.StatusUnauthorized {
		t.Errorf("the page after logout: %s, want 401", after.Status)
	}
}

// TestTheWebUIWithSignInOff: comms-mail-wui as it starts by default, sign-in
// off: link prints the plain address, the page and its WebSocket through to
// comms-maild need no session (and set no cookie), it has no Sign out,
// a logout ends nothing; another site's page is still refused.
func TestTheWebUIWithSignInOff(t *testing.T) {
	r := start(t)
	wui := apptest.Build(t, "github.com/codemodify/comms-mail/cmd/comms-mail-wui", buildFlags...)
	apptest.Start(t, wui, apptest.Options{Env: r.places.Environ(),
		Args:      []string{"--listen", r.wui, "--daemon", r.web, "--socket", r.socket},
		Addresses: []string{"tcp://" + r.wui}})
	command := exec.Command(wui, "link", "--listen", r.wui, "--socket", r.socket)
	command.Env = r.places.Environ()
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("link: %v %s", err, out)
	}
	if link := strings.TrimSpace(string(out)); link != "http://"+r.wui+"/" {
		t.Fatalf("link with sign-in off: %q, want the plain address", link)
	}
	page, err := http.Get("http://" + r.wui + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	if page.StatusCode != http.StatusOK || len(page.Cookies()) != 0 || strings.Contains(string(body), `id="sign-out"`) {
		t.Fatalf("the page with sign-in off: %d, cookies %v", page.StatusCode, page.Cookies())
	}
	request, _ := http.NewRequest(http.MethodGet, "http://"+r.wui+"/clients", nil)
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Sec-WebSocket-Version", "13")
	request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	request.Header.Set("Sec-WebSocket-Protocol", plugin.Subprotocol)
	request.Header.Set("Origin", "http://"+r.wui)
	upgraded, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	upgraded.Body.Close()
	if upgraded.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("the page's WebSocket through to comms-maild with sign-in off: %s", upgraded.Status)
	}
	request.Header.Set("Origin", "http://evil.example")
	refused, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	refused.Body.Close()
	if refused.StatusCode != http.StatusForbidden {
		t.Fatalf("another site's page with sign-in off: %s", refused.Status)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	logoutRequest, _ := http.NewRequest(http.MethodPost, "http://"+r.wui+"/logout", nil)
	logoutRequest.Header.Set("Origin", "http://"+r.wui)
	logout, err := noFollow.Do(logoutRequest)
	if err != nil {
		t.Fatal(err)
	}
	logout.Body.Close()
	if after, err := http.Get("http://" + r.wui + "/"); err != nil || after.StatusCode != http.StatusOK {
		t.Errorf("the page after a logout with sign-in off: %v %v", after, err)
	} else {
		after.Body.Close()
	}
}

// TestASecondDaemonExitsWithThree: a second comms-maild on the same socket
// says so and ends with 3, which the systemd unit takes as "do not restart".
func TestASecondDaemonExitsWithThree(t *testing.T) {
	r := start(t)
	maild := apptest.Build(t, "github.com/codemodify/comms-mail/cmd/comms-maild", buildFlags...)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	second := exec.CommandContext(ctx, maild, "--socket", r.socket, "--web", "off")
	second.Env = r.places.Environ()
	out, err := second.CombinedOutput()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 3 || !strings.Contains(string(out), "already running") {
		t.Fatalf("a second daemon: %v %s", err, out)
	}
}
