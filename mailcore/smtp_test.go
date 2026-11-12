package mailcore

import (
	"bufio"
	"encoding/base64"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"

	smtp "goframework.io/networking-smtp"
)

// scriptSMTP is a submission server on loopback that offers what ehlo
// says, refuses the recipients in refuse, and records every command and
// every message it took. No TLS: loopback only, as networking-smtp allows
// credentials in cleartext only to this machine.
type scriptSMTP struct {
	addr   string
	ehlo   []string
	refuse map[string]bool
	mu     sync.Mutex
	lines  []string
	got    []string
}

func startScriptSMTP(t *testing.T, ehlo []string, refuse ...string) *scriptSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	f := &scriptSMTP{addr: ln.Addr().String(), ehlo: ehlo, refuse: map[string]bool{}}
	for _, r := range refuse {
		f.refuse[r] = true
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *scriptSMTP) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
	say("220 script")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		f.mu.Lock()
		f.lines = append(f.lines, line)
		f.mu.Unlock()
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			if len(f.ehlo) == 0 {
				say("250 script")
				continue
			}
			say("250-script")
			for i, e := range f.ehlo {
				if i == len(f.ehlo)-1 {
					say("250 " + e)
				} else {
					say("250-" + e)
				}
			}
		case strings.HasPrefix(cmd, "AUTH"):
			say("235 2.7.0 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			addr := strings.Trim(strings.Fields(line[len("RCPT TO:"):] + " ")[0], "<>")
			if f.refuse[addr] {
				say("550 5.1.1 no such user")
			} else {
				say("250 ok")
			}
		case cmd == "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			f.mu.Lock()
			f.got = append(f.got, b.String())
			f.mu.Unlock()
			say("250 queued")
		case strings.HasPrefix(cmd, "QUIT"):
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (f *scriptSMTP) seen() ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.lines...), append([]string(nil), f.got...)
}

func plainCfg(addr string) ServerConfig {
	return ServerConfig{Host: addr, TLSMode: string(TLSPlain)}
}

// A recipient refused, the others taken: the message went to those, and
// the error says so; it is not one to retry.
func TestSendSMTPPartlySent(t *testing.T) {
	f := startScriptSMTP(t, []string{"8BITMIME"}, "nobody@example.org")
	raw, err := BuildRFC822Strict(Message{From: "ada@example.com", To: "bob@example.org, nobody@example.org", Subject: "s", Body: "b"}, Identity{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = SendSMTP(plainCfg(f.addr), "ada@example.com", []string{"bob@example.org", "nobody@example.org"}, raw)
	var partly *PartlySentError
	if !errors.As(err, &partly) || len(partly.Accepted) != 1 || partly.Accepted[0] != "bob@example.org" {
		t.Fatalf("partly sent: %v", err)
	}
	if transientSendError(err) {
		t.Fatal("a message partly sent would be sent again")
	}
	if _, got := f.seen(); len(got) != 1 {
		t.Fatalf("delivered %d", len(got))
	}
	// Every recipient refused: nothing went, and it is a plain refusal.
	err = SendSMTP(plainCfg(f.addr), "ada@example.com", []string{"nobody@example.org"}, raw)
	if err == nil || errors.As(err, &partly) || transientSendError(err) {
		t.Fatalf("all refused: %v", err)
	}
}

// A password goes by AUTH PLAIN (the server offers it), here in cleartext
// because the server is on loopback.
func TestSendSMTPPassword(t *testing.T) {
	f := startScriptSMTP(t, []string{"AUTH PLAIN LOGIN", "8BITMIME"})
	cfg := plainCfg(f.addr)
	cfg.User, cfg.Pass = "ada@example.com", "s3cret"
	if err := SendSMTP(cfg, "Ada <ada@example.com>", []string{"Bob <bob@example.org>"}, []byte("Subject: x\r\n\r\nbody\r\n")); err != nil {
		t.Fatal(err)
	}
	lines, got := f.seen()
	want := "AUTH PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00ada@example.com\x00s3cret"))
	found := false
	for _, l := range lines {
		found = found || l == want
	}
	if !found || len(got) != 1 {
		t.Fatalf("no AUTH PLAIN with the password, or nothing delivered: %q", lines)
	}
}

// XOAUTH2 with a token got at sign-in.
func TestSendSMTPXOAuth2(t *testing.T) {
	t.Setenv(EnvXOAuth, "tok-123")
	f := startScriptSMTP(t, []string{"AUTH XOAUTH2", "8BITMIME"})
	cfg := plainCfg(f.addr)
	cfg.User, cfg.Auth = "ada@example.com", "xoauth2"
	if err := SendSMTP(cfg, "ada@example.com", []string{"bob@example.org"}, []byte("Subject: x\r\n\r\nbody\r\n")); err != nil {
		t.Fatal(err)
	}
	lines, _ := f.seen()
	want := base64.StdEncoding.EncodeToString([]byte("user=ada@example.com\x01auth=Bearer tok-123\x01\x01"))
	found := false
	for _, l := range lines {
		found = found || strings.Contains(l, want)
	}
	if !found {
		t.Fatalf("no XOAUTH2 with the token: %q", lines)
	}
}

// What comms-mail writes is 7-bit, so a server without 8BITMIME takes it:
// the text, and an invitation's answer (codecs-text-email's Alternatives).
func TestBuiltMessagesAreSevenBit(t *testing.T) {
	f := startScriptSMTP(t, nil)
	msg := Message{From: "Zoë <ada@example.com>", To: "bob@example.org", Subject: "Grüße", Body: "Grüße aus Köln — bis bald\n"}
	ics, _ := BuildInviteReply([]byte(demoInviteICS), "ada@codemodify.com", PartStatAccepted, DemoNow)
	for _, files := range [][]AttachedFile{nil, {{Name: "reply.ics", Data: ics, Method: "REPLY"}}} {
		raw, err := BuildRFC822Strict(msg, Identity{}, files)
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range raw {
			if c >= 0x80 {
				t.Fatalf("an 8-bit byte at %d:\n%s", i, raw)
			}
		}
		if err := SendSMTP(plainCfg(f.addr), msg.From, []string{msg.To}, raw); err != nil {
			t.Fatal(err)
		}
		back, err := ParseRFC822(raw, "", "")
		if err != nil || strings.TrimSpace(back.Body) != strings.TrimSpace(msg.Body) || back.Subject != msg.Subject {
			t.Fatalf("read back %q %q %v", back.Subject, back.Body, err)
		}
	}
}

// A draft keeps its recipients as typed; a message to send does not go
// with an address that is not one.
func TestDraftKeepsAddressesAsTyped(t *testing.T) {
	msg := Message{From: "ada@example.com", To: "bob", Subject: "s", Body: "b"}
	if _, err := BuildRFC822Strict(msg, Identity{}, nil); err == nil {
		t.Fatal("a message to send took an address without a domain")
	}
	raw, err := BuildRFC822Draft(msg, Identity{}, nil)
	if err != nil || !strings.Contains(string(raw), "\r\nTo: bob\r\n") {
		t.Fatalf("draft: %v\n%s", err, raw)
	}
	msg.To = "bob\r\nX-Injected: yes"
	if _, err := BuildRFC822Draft(msg, Identity{}, nil); err == nil {
		t.Fatal("a draft let CR/LF into a header")
	}
}

// A recipient at an internationalized domain goes to a server without
// SMTPUTF8 with the domain in A-labels (networking-smtp's ToASCII, given
// codecs-text-unicode/idna's): here a Bcc, which the header does not
// name. A local part in UTF-8, or a header holding UTF-8, still needs
// SMTPUTF8, and nothing goes without it.
func TestSendSMTPInternationalDomainWithoutSMTPUTF8(t *testing.T) {
	f := startScriptSMTP(t, []string{"8BITMIME"})
	raw := []byte("From: ada@example.com\r\nTo: bob@example.org\r\nSubject: s\r\n\r\nb\r\n")
	if err := SendSMTP(plainCfg(f.addr), "ada@example.com", []string{"bob@example.org", "zoë@bücher.example"}, raw); !errors.Is(err, smtp.ErrNoUTF8) {
		t.Fatalf("a local part in UTF-8: %v", err)
	}
	utf8Header := []byte("From: ada@example.com\r\nTo: zoe@bücher.example\r\nSubject: s\r\n\r\nb\r\n")
	if err := SendSMTP(plainCfg(f.addr), "ada@example.com", []string{"zoe@bücher.example"}, utf8Header); !errors.Is(err, smtp.ErrNoUTF8) {
		t.Fatalf("a header in UTF-8: %v", err)
	}
	if _, got := f.seen(); len(got) != 0 {
		t.Fatalf("delivered %d without SMTPUTF8", len(got))
	}
	if err := SendSMTP(plainCfg(f.addr), "ada@example.com", []string{"bob@example.org", "zoe@bücher.example"}, raw); err != nil {
		t.Fatal(err)
	}
	lines, got := f.seen()
	if len(got) != 1 {
		t.Fatalf("delivered %d", len(got))
	}
	var rcpts []string
	for _, l := range lines {
		if strings.HasPrefix(l, "MAIL FROM:") && strings.Contains(l, "SMTPUTF8") {
			t.Errorf("SMTPUTF8 asked of a server without it: %q", l)
		}
		if strings.HasPrefix(l, "RCPT TO:") {
			rcpts = append(rcpts, l)
		}
	}
	if want := "RCPT TO:<bob@example.org>|RCPT TO:<zoe@xn--bcher-kva.example>"; strings.Join(rcpts, "|") != want {
		t.Fatalf("recipients %q, want %q", rcpts, want)
	}

	// A server with SMTPUTF8 takes the header in UTF-8.
	g := startScriptSMTP(t, []string{"8BITMIME", "SMTPUTF8"})
	if err := SendSMTP(plainCfg(g.addr), "ada@example.com", []string{"zoe@bücher.example"}, utf8Header); err != nil {
		t.Fatal(err)
	}
	lines, _ = g.seen()
	if !strings.Contains(strings.Join(lines, "\n"), "SMTPUTF8") {
		t.Fatalf("no SMTPUTF8 for a header in UTF-8: %q", lines)
	}
}
