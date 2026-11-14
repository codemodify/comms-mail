package mailwui

import (
	"context"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	"github.com/codemodify/comms-mail/mailwui/frontend"
	"goframework.io/app-spec/protocol/transport"
	plugin "goframework.io/app-spec/protocol/transport/websocket"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "comms-mailwui-test-")
	if err != nil {
		panic(err)
	}
	if err := mailcore.IsolateTestEnv(dir); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

var page = fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}, "app.js": {Data: []byte("export {}")}}

// upgrade asks the server at address for its WebSocket at /clients as a
// browser would, with origin and the session cookie (nil none), a token
// subprotocol and an Authorization of its own guessing, and returns the
// status: 101 when it reached comms-maild and comms-maild took it.
func upgrade(t *testing.T, address, origin string, session *http.Cookie) int {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, "http://"+address+"/clients", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Sec-WebSocket-Version", "13")
	request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	request.Header.Set("Sec-WebSocket-Protocol", plugin.Subprotocol+", "+plugin.TokenSubprotocol("the-pages-guess"))
	request.Header.Set("Origin", origin)
	request.Header.Set("Authorization", "Bearer the-browsers-guess")
	if session != nil {
		request.AddCookie(session)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	return response.StatusCode
}

// signIn follows a new launch link of web, reached at address, and returns
// the session cookie.
func signIn(t *testing.T, web *Server, address string) *http.Cookie {
	t.Helper()
	link, err := web.Link("http://" + address + "/")
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	for _, cookie := range response.Cookies() {
		if strings.HasPrefix(cookie.Name, CookiePrefix) {
			return cookie
		}
	}
	t.Fatalf("signing in: %d, no session cookie", response.StatusCode)
	return nil
}

func get(t *testing.T, url string, session *http.Cookie) (*http.Response, string) {
	t.Helper()
	request, _ := http.NewRequest(http.MethodGet, url, nil)
	if session != nil {
		request.AddCookie(session)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	return response, string(body)
}

// TestTheSession: every path needs a session; a launch link is good once,
// for a cookie named after the port, HttpOnly and SameSite=Strict; the
// page comes with its strict policy; another name is refused (DNS
// rebinding); the page's WebSocket goes on to comms-maild with
// comms-maild's token in place of the browser's guesses, and another
// site's page's is refused. POST /logout from another site is refused; from
// the page it ends the session: the page, its WebSocket and /daemon refused
// after it (what the page asks when its WebSocket is lost, to say the
// session ended rather than reconnect).
func TestTheSession(t *testing.T) {
	server := httptest.NewUnstartedServer(nil)
	address := server.Listener.Addr().String()
	_, port, _ := net.SplitHostPort(address)
	var reached atomic.Int32
	seen := make(chan http.Header, 4)
	accept := plugin.Handler([]string{"http://" + address},
		func(_ *http.Request, token, _ string) bool { return token == "the-daemons-token" },
		func(connection net.Conn, _ *http.Request) { connection.Close() })
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		seen <- r.Header.Clone()
		accept.ServeHTTP(w, r)
	}))
	defer daemon.Close()
	web, err := New(Config{
		SignIn: true,
		Daemon: "ws://" + daemon.Listener.Addr().String() + "/clients",
		Page:   page, Listen: address,
		Key:   []byte("0123456789abcdef0123456789abcdef"),
		Token: func() (string, error) { return "the-daemons-token", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = web
	server.Start()
	defer server.Close()

	for _, path := range []string{"/", "/app.js", "/mail/html?id=x", "/mail/part?id=x&part=1", "/daemon"} {
		response, body := get(t, "http://"+address+path, nil)
		if response.StatusCode != http.StatusUnauthorized || strings.Contains(body, "doctype") {
			t.Errorf("%s without a session: %d", path, response.StatusCode)
		}
	}
	if got := upgrade(t, address, "http://"+address, nil); got != http.StatusUnauthorized || reached.Load() != 0 {
		t.Errorf("the WebSocket without a session: %d, comms-maild reached %d times", got, reached.Load())
	}
	session := signIn(t, web, address)
	if session.Name != CookiePrefix+port || !session.HttpOnly || session.SameSite != http.SameSiteStrictMode {
		t.Fatalf("the session cookie %+v", session)
	}
	response, _ := get(t, "http://"+address+"/", session)
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Security-Policy") != Policy ||
		response.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the page: %d %v", response.StatusCode, response.Header)
	}
	request, _ := http.NewRequest(http.MethodGet, "http://"+address+"/", nil)
	request.Host = "evil.example:" + port
	request.AddCookie(session)
	if response, err := http.DefaultClient.Do(request); err != nil || response.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("another name (DNS rebinding): %v %v", response.StatusCode, err)
	}
	if got := upgrade(t, address, "http://evil.example", session); got != http.StatusForbidden || reached.Load() != 0 {
		t.Errorf("another site's page: %d, comms-maild reached %d times", got, reached.Load())
	}
	if got := upgrade(t, address, "http://"+address, session); got != http.StatusSwitchingProtocols {
		t.Fatalf("the WebSocket with the session: %d", got)
	}
	header := <-seen
	if header.Get("Authorization") != "Bearer the-daemons-token" || header.Get("Cookie") != "" || strings.Contains(header.Get("Sec-WebSocket-Protocol"), "bearer.") {
		t.Errorf("comms-maild saw Authorization %q, Cookie %q, Sec-WebSocket-Protocol %q", header.Get("Authorization"), header.Get("Cookie"), header.Get("Sec-WebSocket-Protocol"))
	}

	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	logout := func(origin string) int {
		request, _ := http.NewRequest(http.MethodPost, "http://"+address+"/logout", nil)
		request.Header.Set("Origin", origin)
		request.AddCookie(session)
		response, err := noFollow.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	if got := logout("http://evil.example"); got != http.StatusForbidden {
		t.Errorf("another site's logout: %d", got)
	}
	if response, _ := get(t, "http://"+address+"/", session); response.StatusCode != http.StatusOK {
		t.Errorf("the page after another site's logout: %d", response.StatusCode)
	}
	if got := logout("http://" + address); got != http.StatusSeeOther {
		t.Errorf("logout: %d", got)
	}
	for _, path := range []string{"/", "/daemon"} {
		if response, _ := get(t, "http://"+address+path, session); response.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s after logout: %d, want 401", path, response.StatusCode)
		}
	}
	if got := upgrade(t, address, "http://"+address, session); got != http.StatusUnauthorized {
		t.Errorf("the WebSocket after logout: %d", got)
	}
}

// TestThePageCanSignOut: the built page has a Sign out item (id sign-out,
// named "Sign out", no form: the page POSTs /logout itself, then shows the
// notice whatever the answer) and a notice for a session that ended, naming
// the command that opens a new one (comms-mail-wui open), which the page
// shows in place of reconnecting when its WebSocket is lost and the page
// itself is refused.
func TestThePageCanSignOut(t *testing.T) {
	index, err := fs.ReadFile(frontend.Files, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	script, err := fs.ReadFile(frontend.Files, "app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<button type="button" class="quiet" id="sign-out" title="End this browser's session" hidden>Sign out</button>`,
		`<section id="session-ended" class="ended" role="alert" aria-labelledby="ended-title" hidden>`,
		`<h2 id="ended-title">Session ended</h2>`,
		`<p>This page's session has ended. To open a new one, run <code>comms-mail-wui open</code> in a terminal.</p>`,
	} {
		if !strings.Contains(string(index), want) {
			t.Errorf("index.html has no %s", want)
		}
	}
	if strings.Contains(string(index), `action="/logout"`) {
		t.Error("index.html still signs out by a form, which leaves the page for the 303")
	}
	for _, want := range []string{`"/logout"`, `method:"POST"`, `"session-ended"`, `"sign-out"`, `redirect:"manual"`, `"/sign-in"`, `.on===!0`} {
		if !strings.Contains(string(script), want) {
			t.Errorf("app.js has no %s", want)
		}
	}
	// The notice comes on the click, not after the answer: the handler fires
	// the logout (keepalive, not awaited, its failure dropped) and ends the
	// page's session in its next statement.
	if !signOutAtOnce.MatchString(string(script)) {
		t.Errorf("app.js's Sign out does not fire the logout and end the page at once")
	}
	if strings.Contains(string(script), `await fetch("/logout"`) {
		t.Errorf("app.js's Sign out waits for the logout's answer")
	}
	// Sign out is hidden until GET /sign-in says sign-in is on (off by
	// default, the owner 2026-11-14), and with it off nothing ends the
	// page: sessionEnded does nothing unless sign-in is on
	if !endsOnlySignedIn.MatchString(string(script)) {
		t.Errorf("app.js's sessionEnded is not held back with sign-in off")
	}
}

// endsOnlySignedIn is sessionEnded's start in the minified app.js: nothing
// done when the page has ended already or sign-in is off.
var endsOnlySignedIn = regexp.MustCompile(`function \w+\(\)\{if\(!\(\w+\|\|!\w+\)\)\{\w+=!0,\w+\.abort\(\)`)

// signOutAtOnce is Sign out's click handler in the minified app.js: the
// logout fetched with keepalive, its promise's failure dropped, then a call
// (the page's end) right after, nothing chained to the answer.
var signOutAtOnce = regexp.MustCompile(`"sign-out"\)\.addEventListener\("click",\(\)=>\{fetch\("/logout",\{[^}]*keepalive:!0[^}]*\}\)\.catch\(\(\)=>\{\}\),\w+\(\)\}\)`)

// TestThePolicyIsStrict: the page's policy runs only its own scripts and
// styles, nothing inline, frames of its own origin only; a message's frame
// loads nothing from the network, runs nothing, sends no form.
func TestThePolicyIsStrict(t *testing.T) {
	for _, want := range []string{"default-src 'none'", "script-src 'self'", "style-src 'self'", "frame-src 'self'", "frame-ancestors 'none'", "base-uri 'none'"} {
		if !strings.Contains(Policy, want) {
			t.Errorf("the page's policy has no %q", want)
		}
	}
	if strings.Contains(Policy, "unsafe") {
		t.Errorf("the page's policy allows something unsafe: %s", Policy)
	}
	for _, want := range []string{"default-src 'none'", "img-src data:", "form-action 'none'", "frame-ancestors 'self'", "sandbox"} {
		if !strings.Contains(HTMLPolicy, want) {
			t.Errorf("the message frame's policy has no %q", want)
		}
	}
	if strings.Contains(HTMLPolicy, "allow-scripts") || strings.Contains(HTMLPolicy, "allow-same-origin") || strings.Contains(HTMLPolicy, "http") {
		t.Errorf("the message frame may run or reach something: %s", HTMLPolicy)
	}
}

// TestThePageHasNothingInline: the built page (frontend.Files) carries no
// inline script, style or handler, which the policy would refuse, and a
// sandboxed frame for the message.
func TestThePageHasNothingInline(t *testing.T) {
	index, err := fs.ReadFile(frontend.Files, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	text := string(index)
	for _, bad := range []*regexp.Regexp{regexp.MustCompile(`<script(?:\s[^>]*)?>[^<]`), regexp.MustCompile(`<style`), regexp.MustCompile(`\sstyle=`), regexp.MustCompile(`\son[a-z]+=`)} {
		if bad.MatchString(text) {
			t.Errorf("index.html has %s", bad)
		}
	}
	frame := regexp.MustCompile(`<iframe[^>]*>`).FindString(text)
	if !strings.Contains(frame, `sandbox="allow-popups allow-popups-to-escape-sandbox"`) || !strings.Contains(frame, `referrerpolicy="no-referrer"`) {
		t.Errorf("the message frame: %s", frame)
	}
	for _, name := range []string{"app.js", "app.css"} {
		if _, err := fs.Stat(frontend.Files, name); err != nil {
			t.Error(err)
		}
	}
}

// TestAMessageShowsSandboxed: /mail/html is the message's HTML in a
// document of its own, under HTMLPolicy: its scripts and handlers gone, its
// own images (cid:) in it as data:, its remote images not fetched (and,
// asked for, fetched by comms-maild from public addresses only: a server on
// this machine is never reached). /mail/part is an attachment to save,
// never shown.
func TestAMessageShowsSandboxed(t *testing.T) {
	var hits atomic.Int32
	tracker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("\x89PNG"))
	}))
	defer tracker.Close()
	socket, stop, err := mailcore.StartDemo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	cli, err := mailcore.DialWait(socket, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	accounts, _ := cli.Accounts()
	inbox, _ := mailcore.SpecialFolderClient(cli, accounts[0].ID, mailcore.FolderInbox)
	id, err := cli.Append(inbox.ID, mailcore.Message{From: "Tracker <t@example.org>", Subject: "Offer", Date: time.Now(),
		Body: "the offer",
		HTML: `<style>p{color:red}</style><p onclick="steal()">the offer</p><script>steal()</script>` +
			`<img src="` + tracker.URL + `/pixel.png"><a href="https://example.org/">a link</a>`})
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewUnstartedServer(nil)
	address := server.Listener.Addr().String()
	web, err := New(Config{SignIn: true, Daemon: "ws://127.0.0.1:1/clients", Page: page, Listen: address,
		Mail: func() (*mailcore.Client, error) { return cli, nil }})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = web
	server.Start()
	defer server.Close()
	session := signIn(t, web, address)

	for _, remote := range []string{"", "&remote=1"} {
		response, body := get(t, "http://"+address+"/mail/html?id="+string(id)+remote, session)
		if response.StatusCode != http.StatusOK || response.Header.Get("Content-Security-Policy") != HTMLPolicy {
			t.Fatalf("the message's HTML%s: %d %v", remote, response.StatusCode, response.Header)
		}
		if strings.Contains(body, "<script") || strings.Contains(body, "onclick") || strings.Contains(body, "steal") {
			t.Errorf("a script came through%s:\n%s", remote, body)
		}
		if !strings.Contains(body, "p{color:red}") || !strings.Contains(body, "the offer") || !strings.Contains(body, "<base target=_blank>") {
			t.Errorf("the message as sent%s:\n%s", remote, body)
		}
	}
	if hits.Load() != 0 {
		t.Errorf("a server on this machine was reached %d times for a message's image", hits.Load())
	}

	// the newsletter's own picture is in the document, its banner not fetched
	rows, _ := cli.ListMessages(inbox.ID, mailcore.Filter{Query: "desktop-ui Weekly"})
	if len(rows) == 0 {
		t.Fatal("no newsletter")
	}
	_, body := get(t, "http://"+address+"/mail/html?id="+string(rows[0].ID), session)
	if !strings.Contains(body, "data:image/png;base64,") || strings.Contains(body, "cid:") || !strings.Contains(body, mailcore.DemoNewsletterBanner) {
		t.Errorf("the newsletter:\n%s", body)
	}

	m, _, _ := cli.GetMessage(rows[0].ID)
	var part string
	for _, p := range m.Parts {
		if p.Filename != "" {
			part = p.ID
		}
	}
	response, data := get(t, "http://"+address+"/mail/part?id="+string(m.ID)+"&part="+part, session)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Disposition"), "attachment") ||
		response.Header.Get("Content-Type") != "application/octet-stream" || !strings.Contains(response.Header.Get("Content-Security-Policy"), "sandbox") || data == "" {
		t.Errorf("the attachment: %d %v %d bytes", response.StatusCode, response.Header, len(data))
	}
}

// TestThePageReachesComsMaild: the page's WebSocket, through this server,
// reaches a real comms-maild's, which takes this server's token (the token
// file beside its socket) and the page's origin.
func TestThePageReachesCommsMaild(t *testing.T) {
	server := httptest.NewUnstartedServer(nil)
	address := server.Listener.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	socket := filepath.Join(t.TempDir(), "comms-maild.sock")
	listener, err := mailcore.Listen(ctx, socket, mailcore.NewDemoStore(), mailcore.ListenOptions{
		WebSocket: "ws://127.0.0.1:0/clients", Origins: []string{"http://" + address}})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ws := "ws://" + strings.TrimPrefix(listener.Addresses()[1], "tcp://") + "/clients"
	tokenFile := mailcore.RuntimeFile(socket, mailcore.TokenName)
	web, err := New(Config{SignIn: true, Daemon: ws, Page: page, Listen: address,
		Token: func() (string, error) { return transport.TokenFile(tokenFile) }})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = web
	server.Start()
	defer server.Close()
	session := signIn(t, web, address)
	if got := upgrade(t, address, "http://"+address, session); got != http.StatusSwitchingProtocols {
		t.Fatalf("the page's WebSocket through to comms-maild: %d", got)
	}
}

// TestTheDaemonState: GET /daemon says whether the server could start
// comms-maild, and why not.
func TestTheDaemonState(t *testing.T) {
	server := httptest.NewUnstartedServer(nil)
	address := server.Listener.Addr().String()
	failing := make(chan struct{})
	web, err := New(Config{SignIn: true, Daemon: "ws://127.0.0.1:1/clients", Page: page, Listen: address,
		Ensure: func(ctx context.Context, starting func()) error {
			starting()
			close(failing)
			return io.ErrUnexpectedEOF
		}})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = web
	server.Start()
	defer server.Close()
	<-failing
	session := signIn(t, web, address)
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, body := get(t, "http://"+address+"/daemon", session)
		if strings.Contains(body, `"failed"`) && strings.Contains(body, io.ErrUnexpectedEOF.Error()) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("/daemon: %s", body)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestThePagesStubAgainstCommsMaild: the page's generated stub, through
// goframework's TypeScript client, in Node (testdata/stub.ts), against a
// real comms-maild's WebSocket with the token file's token: every call the
// page makes answers, the lists streamed and the buffers carried both
// ways. Skipped where Node (22 or later: it runs TypeScript) is not
// installed.
func TestThePagesStubAgainstCommsMaild(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on PATH")
	}
	client, err := filepath.Abs("../../../../goframework.io/app-client-typescript/src/index.ts")
	if err == nil {
		_, err = os.Stat(client)
	}
	if err != nil {
		t.Skipf("no app-client-typescript beside the app: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	socket := filepath.Join(t.TempDir(), "comms-maild.sock")
	listener, err := mailcore.Listen(ctx, socket, mailcore.NewDemoStore(), mailcore.ListenOptions{WebSocket: "ws://127.0.0.1:0/clients"})
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- listener.Serve(ctx) }()
	defer func() { cancel(); <-served }()
	token, err := transport.TokenFile(mailcore.RuntimeFile(socket, mailcore.TokenName))
	if err != nil {
		t.Fatal(err)
	}
	run := exec.CommandContext(ctx, node, "--no-warnings", "testdata/stub.ts")
	run.Env = append(os.Environ(), "MAIL_URL=ws://"+strings.TrimPrefix(listener.Addresses()[1], "tcp://")+"/clients", "MAIL_TOKEN="+token, "MAIL_CLIENT="+client)
	out, err := run.CombinedOutput()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "ok") {
		if strings.Contains(string(out), "ERR_UNKNOWN_FILE_EXTENSION") {
			t.Skipf("this node runs no TypeScript: %s", out)
		}
		t.Fatalf("%v\n%s", err, out)
	}
}
