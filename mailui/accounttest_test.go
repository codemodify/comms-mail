package mailui

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// The form's Test connection tries the server typed, in the TLS mode the
// account saved from the form will use (the pre-try gate, 2026-11-15: on
// a port of no convention it spoke plain text where the account speaks
// TLS), and a failure names the server and the mode tried.
func TestAccountFormTestsTheServerAsTheAccountWill(t *testing.T) {
	cli := demoClient(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	first := make(chan byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		b := make([]byte, 1)
		if _, err := c.Read(b); err == nil {
			first <- b[0]
		}
	}()

	a := ui.New(ui.Options{Look: style.LightLook(), Headless: true, Scale: 1})
	w, err := a.NewWindow(platform.WindowOptions{Title: "Add account", Width: 600, Height: 720, Headless: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	w.SetContent(AddAccountAppOn(a, w, cli, nil))
	a.PumpOnce()
	fields := map[string]*widgets.TextField{}
	var test *widgets.Button
	widget.Walk(w.Content(), func(c widget.Component) {
		switch v := c.(type) {
		case *widgets.TextField:
			fields[v.Placeholder] = v
		case *widgets.Button:
			if v.Text == "Test connection" {
				test = v
			}
		}
	})
	host := fields["imap.host:993 or pop.host:995"]
	if host == nil || test == nil {
		t.Fatalf("the form: %v", fields)
	}
	host.SetText(ln.Addr().String())
	test.OnClick()

	select {
	case b := <-first:
		if b != 0x16 {
			t.Fatalf("Test's first byte %#x: not TLS, as the account saved would speak", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Test reached no server")
	}
	want := mailcore.AccountConfig{IMAP: mailcore.ServerConfig{Host: ln.Addr().String()}}.IncomingTLS()
	var said string
	for deadline := time.Now().Add(10 * time.Second); said == "" && time.Now().Before(deadline); {
		a.PumpOnce()
		widget.Walk(w.Content(), func(c widget.Component) {
			if v, ok := c.(*widgets.Label); ok && strings.HasPrefix(v.Text, "Test failed") {
				said = v.Text
			}
		})
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(said, "IMAP "+ln.Addr().String()+" ("+string(want)+")") || strings.Contains(said, "Tried") {
		t.Fatalf("the failure says %q", said)
	}
}

// Account saved says where the password went, per store.
func TestPasswordKeptNoteSaysTheStore(t *testing.T) {
	for _, tc := range []struct {
		st        mailcore.SecretsStatus
		want, not string
	}{
		{mailcore.SecretsStatus{Supported: true, Store: mailcore.StorePlain}, "plain file", "passphrase"},
		{mailcore.SecretsStatus{Supported: true, Store: mailcore.StoreEncrypted}, "passphrase", "plain"},
		{mailcore.SecretsStatus{Supported: true, Store: mailcore.StoreKeyring, KeyringName: "the GNOME keyring"}, "the GNOME keyring", "passphrase"},
		{mailcore.SecretsStatus{Supported: true, Store: mailcore.StoreSecretVault}, "secretvault", "passphrase"},
		{mailcore.SecretsStatus{Supported: true}, "plain file", "passphrase"},
	} {
		got := passwordKeptNote(tc.st)
		if !strings.Contains(got, tc.want) || strings.Contains(got, tc.not) {
			t.Errorf("%q: %q", tc.st.Store, got)
		}
	}
}

// A failure after several servers lists each, the form's first.
func TestProbeFailureListsEachServer(t *testing.T) {
	res := mailcore.ProbeResult{Error: "IMAP 127.0.0.1:1 (ssl): refused", Tried: []mailcore.ProbeAttempt{
		{Protocol: "imap", Host: "127.0.0.1:1", TLSMode: "ssl", Error: "refused"},
		{Protocol: "pop3", Host: "pop.example.org:995", TLSMode: "ssl", Error: "no such host"},
	}}
	got := probeFailure(res)
	if !strings.HasPrefix(got, "Test failed: IMAP 127.0.0.1:1 (ssl): refused\nTried 2 servers") ||
		!strings.Contains(got, "· POP3 pop.example.org:995 (ssl): no such host") {
		t.Fatalf("%q", got)
	}
}
