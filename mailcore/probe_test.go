package mailcore

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// Test connection tries the form's server exactly as the account saved
// from the same settings reaches it (the pre-try gate, 2026-11-15: on a
// port of no convention Test tried plain text while the account used TLS).
func TestProbeTriesTheServerAsTheAccountWill(t *testing.T) {
	for _, tc := range []struct {
		name string
		acct AccountConfig
	}{
		{"IMAP, a port of no convention", AccountConfig{Protocol: ProtoIMAP, IMAP: ServerConfig{Host: "127.0.0.1:47993"}}},
		{"IMAP, 993", AccountConfig{Protocol: ProtoIMAP, IMAP: ServerConfig{Host: "imap.example.org:993"}}},
		{"IMAP, 143", AccountConfig{Protocol: ProtoIMAP, IMAP: ServerConfig{Host: "imap.example.org:143"}}},
		{"IMAP, no port", AccountConfig{Protocol: ProtoIMAP, IMAP: ServerConfig{Host: "imap.example.org"}}},
		{"IMAP, starttls on a port of no convention", AccountConfig{Protocol: ProtoIMAP, IMAP: ServerConfig{Host: "127.0.0.1:1143", TLSMode: "starttls"}}},
		{"IMAP, no port, starttls", AccountConfig{Protocol: ProtoIMAP, IMAP: ServerConfig{Host: "imap.example.org", TLSMode: "starttls"}}},
		{"POP3, a port of no convention", AccountConfig{Protocol: ProtoPOP3, POP: ServerConfig{Host: "127.0.0.1:47995"}}},
		{"POP3, no port", AccountConfig{Protocol: ProtoPOP3, POP: ServerConfig{Host: "pop.example.org"}}},
		{"POP3, 110", AccountConfig{Protocol: ProtoPOP3, POP: ServerConfig{Host: "pop.example.org:110"}}},
	} {
		in := tc.acct.Incoming()
		for _, auto := range []bool{false, true} {
			cands := probeCandidates(ProbeRequest{
				Address: "ada@example.org", Protocol: tc.acct.Protocol, Host: in.Host,
				TLSMode: string(tc.acct.IncomingTLS()), Auto: auto,
			})
			if len(cands) == 0 {
				t.Fatalf("%s: no candidates", tc.name)
			}
			got := cands[0]
			if got.Protocol != NormalizeProtocol(tc.acct.Protocol) || got.Host != tc.acct.IncomingHostPort() || got.Mode != tc.acct.IncomingTLS() {
				t.Errorf("%s (auto %v): Test tries %s %s (%s), the account reaches %s (%s)", tc.name, auto,
					got.Protocol, got.Host, got.Mode, tc.acct.IncomingHostPort(), tc.acct.IncomingTLS())
			}
			if !auto && len(cands) != 1 {
				t.Errorf("%s: Test tries %d servers, not the form's alone: %+v", tc.name, len(cands), cands)
			}
		}
		// with no mode said, the probe resolves it as the account does
		cands := probeCandidates(ProbeRequest{Protocol: tc.acct.Protocol, Host: in.Host})
		if in.TLSMode == "" && cands[0].Mode != tc.acct.IncomingTLS() {
			t.Errorf("%s: no mode given, Test uses %s, the account %s", tc.name, cands[0].Mode, tc.acct.IncomingTLS())
		}
	}
	// A port of no convention is never tried in plain text unless asked.
	if c := probeCandidates(ProbeRequest{Protocol: ProtoIMAP, Host: "127.0.0.1:47993"}); c[0].Mode != TLSImplicit {
		t.Fatalf("a port of no convention: %s", c[0].Mode)
	}
}

// On the wire: the probe's first bytes to a port of no convention are a
// TLS ClientHello, as the account's are.
func TestProbeSpeaksTLSOnAPortOfNoConvention(t *testing.T) {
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
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		b := make([]byte, 1)
		if _, err := c.Read(b); err == nil {
			first <- b[0]
		}
	}()
	res := ProbeAccount(ProbeRequest{Protocol: ProtoIMAP, Host: ln.Addr().String(), Password: "x", TimeoutMS: 2000})
	if res.OK {
		t.Fatalf("a server that says nothing answered: %+v", res)
	}
	select {
	case b := <-first:
		if b != 0x16 { // a TLS handshake record
			t.Fatalf("first byte %#x, not a TLS handshake", b)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the probe sent nothing")
	}
	if len(res.Tried) != 1 || res.Tried[0].TLSMode != string(TLSImplicit) || res.Host != ln.Addr().String() {
		t.Fatalf("result %+v", res)
	}
}

// closedPort is a loopback address where nothing listens.
func closedPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

// refusingIMAP greets and refuses every LOGIN, in plain text.
func refusingIMAP(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = c.Write([]byte("* OK refusing\r\n"))
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if f := strings.Fields(line); len(f) > 1 {
						_, _ = c.Write([]byte(f[0] + " NO [AUTHENTICATIONFAILED] wrong password\r\n"))
					}
				}
			}()
		}
	}()
	return ln.Addr().String()
}

// A failed test says which server it tried and why, each one when it
// tried several: the form's server's error first, not the last guess's.
func TestProbeReportsEachServerTried(t *testing.T) {
	typed, guessIMAP, guessPOP := closedPort(t), closedPort(t), closedPort(t)
	res := ProbeAccount(ProbeRequest{
		Protocol: ProtoIMAP, Host: typed, IMAP: guessIMAP, POP: guessPOP, Auto: true,
		Password: "x", TimeoutMS: 6000,
	})
	if res.OK || len(res.Tried) != 3 {
		t.Fatalf("result %+v", res)
	}
	if res.Tried[0].Host != typed || res.Host != typed || !strings.Contains(res.Error, typed) {
		t.Fatalf("the error is not the form's server's: %+v", res)
	}
	for _, at := range res.Tried {
		if at.Error == "" || !strings.Contains(res.Detail, at.Host) {
			t.Fatalf("attempt %+v not reported (detail %q)", at, res.Detail)
		}
	}
	if !strings.HasPrefix(res.Tried[2].Line(), "POP3 "+guessPOP+" (ssl): ") {
		t.Fatalf("line %q", res.Tried[2].Line())
	}

	// With no server in the form, the one that got furthest: a server
	// that answered (not as TLS) beats a port where nothing listens.
	closed, answering := closedPort(t), refusingIMAP(t)
	res = ProbeAccount(ProbeRequest{
		Protocol: ProtoIMAP, IMAP: closed, POP: answering, Auto: true,
		Password: "x", TimeoutMS: 6000,
	})
	if res.OK || len(res.Tried) != 2 || res.Tried[0].Host != closed {
		t.Fatalf("result %+v", res)
	}
	if res.Host != answering || !strings.Contains(res.Error, answering) {
		t.Fatalf("the error is not the furthest server's: %+v", res)
	}
}

func TestProbeNamesTheServerThatGotFurthest(t *testing.T) {
	refusing := refusingIMAP(t)
	if r := probeReach(errProbeNoTLS{host: "x"}); r != 3 {
		t.Fatalf("no TLS: %d", r)
	}
	if r := probeReach(&net.DNSError{Err: "no such host", Name: "mail.example.org", IsNotFound: true}); r != 0 {
		t.Fatalf("dns: %d", r)
	}
	closed := closedPort(t)
	// Both tried in plain text (asked for, on loopback), the closed one first.
	errClosed := probeOne(probeCand{Protocol: ProtoIMAP, Host: closed, Mode: TLSPlain}, "ada", "x", time.Second)
	errRefused := probeOne(probeCand{Protocol: ProtoIMAP, Host: refusing, Mode: TLSPlain}, "ada", "x", time.Second)
	if errClosed == nil || errRefused == nil {
		t.Fatalf("errors %v, %v", errClosed, errRefused)
	}
	if probeReach(errClosed) != 1 || probeReach(errRefused) != 3 {
		t.Fatalf("reach: closed %d (%v), refused %d (%v)", probeReach(errClosed), errClosed, probeReach(errRefused), errRefused)
	}
}

// The daemon's TestAccount, given the form's AccountEdit (the TUI's and
// the web UI's), tries the server and mode EditAccount would save.
func TestTestAccountTriesTheEditAsSaved(t *testing.T) {
	sock, stop, err := StartEmpty(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	cli, err := DialWait(sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	host := closedPort(t)
	for _, tc := range []struct{ tls, want string }{{"", "ssl"}, {"starttls", "starttls"}, {"ssl", "ssl"}, {"plain", "ssl"}} {
		e := AccountEdit{Address: "ada@example.org", Protocol: ProtoIMAP, Incoming: host, SMTP: "127.0.0.1:1", IncomingTLS: tc.tls}
		res, err := cli.TestAccount(ProbeRequest{Address: e.Address, Password: "x", Account: &e, TimeoutMS: 2000})
		if err != nil {
			t.Fatal(err)
		}
		want := NewAccountConfig(e)
		if string(want.IncomingTLS()) != tc.want {
			t.Fatalf("the account saved: %s", want.IncomingTLS())
		}
		if res.OK || len(res.Tried) != 1 || res.Tried[0].Host != host || res.Tried[0].TLSMode != tc.want {
			t.Fatalf("mode %q: %+v", tc.tls, res)
		}
	}
}
