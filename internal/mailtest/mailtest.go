// Package mailtest is a mail server for tests, on 127.0.0.1 alone: an IMAP
// server holding mailboxes in memory (enough of IMAP4rev1 for comms-maild
// to sync, read, flag, move, delete and append) and an SMTP server that
// takes every message and keeps it. Neither checks a password. A test's
// servers (NewIMAP, NewSMTP) speak no TLS: comms-maild sends a password in
// clear only to the loopback interface. A program's (ListenIMAP,
// ListenSMTP; the pre-try gate's e2e/mailserver) may: IMAP over TLS from
// the first byte, SMTP with STARTTLS, on a certificate of Certificate's
// that the daemon is told to trust (SSL_CERT_FILE), so that an account is
// added through the forms as a real one is. Standard library only; for
// tests, never shipped.
package mailtest

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/mail"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Message is a message an IMAP mailbox holds.
type Message struct {
	UID   uint32
	Raw   string // the message, CRLF line ends
	Flags []string
	Date  time.Time
}

// IMAP is the IMAP server.
type IMAP struct {
	Addr string

	mu       sync.Mutex
	boxes    map[string][]*Message
	special  map[string]string // mailbox → its special use ("\Sent")
	next     uint32
	commands []string
	ln       net.Listener
}

// NewIMAP starts an IMAP server with an INBOX, Sent, Drafts, Archive, Junk
// and Trash, stopped when the test ends.
func NewIMAP(t testing.TB) *IMAP {
	t.Helper()
	srv, err := ListenIMAP("127.0.0.1:0", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	return srv
}

// ListenIMAP starts NewIMAP's server at addr, for a program: Close stops
// it. With config it speaks TLS from the first byte (as on port 993).
func ListenIMAP(addr string, config *tls.Config) (*IMAP, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	if config != nil {
		ln = tls.NewListener(ln, config)
	}
	srv := &IMAP{Addr: ln.Addr().String(), ln: ln, next: 1, boxes: map[string][]*Message{},
		special: map[string]string{"Sent": `\Sent`, "Drafts": `\Drafts`, "Archive": `\Archive`, "Junk": `\Junk`, "Trash": `\Trash`}}
	for _, box := range []string{"INBOX", "Sent", "Drafts", "Archive", "Junk", "Trash"} {
		srv.boxes[box] = nil
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.session(c)
		}
	}()
	return srv, nil
}

// Close stops the server listening.
func (srv *IMAP) Close() error { return srv.ln.Close() }

// DeliverRaw puts raw, a whole message with CRLF line ends, in box; it
// returns its UID.
func (srv *IMAP) DeliverRaw(box, raw string, date time.Time) uint32 {
	return srv.put(box, raw, nil, date)
}

// Deliver puts a message in box, from, to and subject its headers, body
// its text; it returns its UID.
func (srv *IMAP) Deliver(box, from, to, subject, body string, date time.Time) uint32 {
	raw := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <m%d@mailtest>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n",
		from, to, subject, date.Format(time.RFC1123Z), srv.next, strings.ReplaceAll(body, "\n", "\r\n"))
	return srv.put(box, raw, nil, date)
}

func (srv *IMAP) put(box, raw string, flags []string, date time.Time) uint32 {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	uid := srv.next
	srv.next++
	srv.boxes[box] = append(srv.boxes[box], &Message{UID: uid, Raw: raw, Flags: flags, Date: date})
	return uid
}

// Box is what box holds now.
func (srv *IMAP) Box(box string) []Message {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	var out []Message
	for _, m := range srv.boxes[box] {
		out = append(out, *m)
	}
	return out
}

// Commands are the commands the server was sent, without their tags.
func (srv *IMAP) Commands() []string {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	return append([]string(nil), srv.commands...)
}

type session struct {
	srv *IMAP
	w   *bufio.Writer
	r   *bufio.Reader
	box string
}

func (s *session) send(format string, a ...any) {
	fmt.Fprintf(s.w, format+"\r\n", a...)
	s.w.Flush()
}

func (srv *IMAP) session(c net.Conn) {
	defer c.Close()
	s := &session{srv: srv, w: bufio.NewWriter(c), r: bufio.NewReader(c)}
	s.send("* OK mailtest IMAP4rev1")
	for {
		line, err := s.r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		tag, cmd := fields[0], strings.ToUpper(fields[1])
		args := fields[2:]
		srv.mu.Lock()
		srv.commands = append(srv.commands, strings.TrimPrefix(line, tag+" "))
		srv.mu.Unlock()
		if cmd == "UID" && len(args) > 0 {
			cmd, args = "UID "+strings.ToUpper(args[0]), args[1:]
		}
		switch cmd {
		case "CAPABILITY":
			s.send("* CAPABILITY IMAP4rev1 UIDPLUS MOVE SPECIAL-USE")
			s.send("%s OK capability", tag)
		case "LOGIN", "NOOP", "CHECK", "SUBSCRIBE", "ENABLE", "ID":
			s.send("%s OK %s", tag, strings.ToLower(cmd))
		case "LOGOUT":
			s.send("* BYE")
			s.send("%s OK logout", tag)
			return
		case "LIST":
			srv.mu.Lock()
			var names []string
			for name := range srv.boxes {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				attrs := `\HasNoChildren`
				if use := srv.special[name]; use != "" {
					attrs += " " + use
				}
				s.send(`* LIST (%s) "/" "%s"`, attrs, name)
			}
			srv.mu.Unlock()
			s.send("%s OK list", tag)
		case "LSUB":
			s.send("%s OK lsub", tag)
		case "SELECT", "EXAMINE":
			s.box = strings.Trim(strings.Join(args, " "), `"`)
			srv.mu.Lock()
			n := len(srv.boxes[s.box])
			next := srv.next
			srv.mu.Unlock()
			s.send("* %d EXISTS", n)
			s.send("* 0 RECENT")
			s.send("* OK [UIDVALIDITY 1]")
			s.send("* OK [UIDNEXT %d]", next)
			s.send("* FLAGS (\\Seen \\Answered \\Flagged \\Deleted \\Draft)")
			s.send("%s OK [READ-WRITE] selected", tag)
		case "STATUS":
			box := strings.Trim(args[0], `"`)
			srv.mu.Lock()
			n := len(srv.boxes[box])
			srv.mu.Unlock()
			s.send(`* STATUS "%s" (MESSAGES %d UIDNEXT %d UIDVALIDITY 1 UNSEEN 0)`, box, n, srv.next)
			s.send("%s OK status", tag)
		case "UID SEARCH", "SEARCH":
			var uids []string
			for _, m := range srv.Box(s.box) {
				uids = append(uids, strconv.Itoa(int(m.UID)))
			}
			s.send("* SEARCH %s", strings.Join(uids, " "))
			s.send("%s OK search", tag)
		case "UID FETCH", "FETCH":
			s.fetch(tag, args)
		case "UID STORE", "STORE":
			s.store(tag, args)
		case "UID MOVE", "UID COPY", "MOVE", "COPY":
			s.move(tag, args, strings.HasSuffix(cmd, "MOVE"))
		case "EXPUNGE", "UID EXPUNGE", "CLOSE":
			srv.mu.Lock()
			keep := srv.boxes[s.box][:0]
			for _, m := range srv.boxes[s.box] {
				if !hasFlag(m.Flags, `\Deleted`) {
					keep = append(keep, m)
				}
			}
			srv.boxes[s.box] = keep
			srv.mu.Unlock()
			s.send("%s OK expunged", tag)
		case "APPEND":
			s.appendMessage(tag, line)
		case "CREATE":
			srv.mu.Lock()
			srv.boxes[strings.Trim(strings.Join(args, " "), `"`)] = nil
			srv.mu.Unlock()
			s.send("%s OK created", tag)
		default:
			s.send("%s OK %s (mailtest takes it as done)", tag, strings.ToLower(cmd))
		}
	}
}

func hasFlag(flags []string, flag string) bool {
	for _, f := range flags {
		if strings.EqualFold(f, flag) {
			return true
		}
	}
	return false
}

// inSet reports whether uid is in an IMAP sequence set ("1:3,7", "4:*").
func inSet(set string, uid uint32) bool {
	for _, part := range strings.Split(set, ",") {
		from, to, ranged := strings.Cut(part, ":")
		lo, _ := strconv.Atoi(from)
		if !ranged {
			if uint32(lo) == uid {
				return true
			}
			continue
		}
		hi := int(^uint32(0) >> 1)
		if to != "*" {
			hi, _ = strconv.Atoi(to)
		}
		if lo > hi {
			lo, hi = hi, lo
		}
		if int(uid) >= lo && int(uid) <= hi {
			return true
		}
	}
	return false
}

func (s *session) fetch(tag string, args []string) {
	if len(args) < 1 {
		s.send("%s BAD fetch", tag)
		return
	}
	what := strings.ToUpper(strings.Join(args[1:], " "))
	srv := s.srv
	srv.mu.Lock()
	box := append([]*Message(nil), srv.boxes[s.box]...)
	srv.mu.Unlock()
	for i, m := range box {
		if !inSet(args[0], m.UID) {
			continue
		}
		var items []string
		items = append(items, fmt.Sprintf("UID %d", m.UID))
		if strings.Contains(what, "FLAGS") {
			items = append(items, "FLAGS ("+strings.Join(m.Flags, " ")+")")
		}
		if strings.Contains(what, "RFC822.SIZE") {
			items = append(items, fmt.Sprintf("RFC822.SIZE %d", len(m.Raw)))
		}
		if strings.Contains(what, "INTERNALDATE") {
			items = append(items, `INTERNALDATE "`+m.Date.Format("02-Jan-2006 15:04:05 -0700")+`"`)
		}
		if strings.Contains(what, "ENVELOPE") {
			items = append(items, envelope(m))
		}
		var literal string
		switch {
		case strings.Contains(what, "BODY.PEEK[]") || strings.Contains(what, "BODY[]") || strings.Contains(what, "RFC822") && !strings.Contains(what, "RFC822.SIZE") && !strings.Contains(what, "RFC822.HEADER"):
			literal = "BODY[] {" + strconv.Itoa(len(m.Raw)) + "}\r\n" + m.Raw
		case strings.Contains(what, "HEADER"):
			header, _, _ := strings.Cut(m.Raw, "\r\n\r\n")
			header += "\r\n\r\n"
			literal = "BODY[HEADER] {" + strconv.Itoa(len(header)) + "}\r\n" + header
		}
		line := fmt.Sprintf("* %d FETCH (%s", i+1, strings.Join(items, " "))
		if literal != "" {
			line += " " + literal
		}
		s.w.WriteString(line + ")\r\n")
		s.w.Flush()
	}
	s.send("%s OK fetch", tag)
}

// envelope is m's ENVELOPE, from its headers.
func envelope(m *Message) string {
	parsed, err := mail.ReadMessage(strings.NewReader(m.Raw))
	if err != nil {
		return "ENVELOPE NIL"
	}
	h := parsed.Header
	address := func(field string) string {
		list, err := h.AddressList(field)
		if err != nil || len(list) == 0 {
			return "NIL"
		}
		var out []string
		for _, a := range list {
			user, host, _ := strings.Cut(a.Address, "@")
			out = append(out, fmt.Sprintf(`(%s NIL "%s" "%s")`, quoted(a.Name), user, host))
		}
		return "(" + strings.Join(out, "") + ")"
	}
	from := address("From")
	return fmt.Sprintf(`ENVELOPE (%s %s %s %s %s %s %s NIL NIL %s)`,
		quoted(h.Get("Date")), quoted(h.Get("Subject")), from, from, from, address("To"), address("Cc"), quoted(h.Get("Message-ID")))
}

func quoted(s string) string {
	if s == "" {
		return "NIL"
	}
	return strconv.Quote(s)
}

func (s *session) store(tag string, args []string) {
	if len(args) < 3 {
		s.send("%s BAD store", tag)
		return
	}
	op := strings.ToUpper(args[1])
	flags := strings.Fields(strings.Trim(strings.Join(args[2:], " "), "()"))
	srv := s.srv
	srv.mu.Lock()
	for _, m := range srv.boxes[s.box] {
		if !inSet(args[0], m.UID) {
			continue
		}
		switch {
		case strings.HasPrefix(op, "+"):
			for _, f := range flags {
				if !hasFlag(m.Flags, f) {
					m.Flags = append(m.Flags, f)
				}
			}
		case strings.HasPrefix(op, "-"):
			var keep []string
			for _, f := range m.Flags {
				if !hasFlag(flags, f) {
					keep = append(keep, f)
				}
			}
			m.Flags = keep
		default:
			m.Flags = flags
		}
	}
	srv.mu.Unlock()
	s.send("%s OK store", tag)
}

func (s *session) move(tag string, args []string, move bool) {
	if len(args) < 2 {
		s.send("%s BAD move", tag)
		return
	}
	dest := strings.Trim(strings.Join(args[1:], " "), `"`)
	srv := s.srv
	srv.mu.Lock()
	var from, to []string
	keep := srv.boxes[s.box][:0]
	for _, m := range srv.boxes[s.box] {
		if inSet(args[0], m.UID) {
			uid := srv.next
			srv.next++
			srv.boxes[dest] = append(srv.boxes[dest], &Message{UID: uid, Raw: m.Raw, Flags: append([]string(nil), m.Flags...), Date: m.Date})
			from, to = append(from, strconv.Itoa(int(m.UID))), append(to, strconv.Itoa(int(uid)))
			if move {
				continue
			}
		}
		keep = append(keep, m)
	}
	srv.boxes[s.box] = keep
	srv.mu.Unlock()
	if len(from) > 0 {
		s.send("* OK [COPYUID 1 %s %s] done", strings.Join(from, ","), strings.Join(to, ","))
	}
	s.send("%s OK done", tag)
}

func (s *session) appendMessage(tag, line string) {
	// APPEND box (flags) {n}
	open := strings.LastIndex(line, "{")
	n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSuffix(line[open+1:], "}"), "+"))
	head := strings.Fields(line[:open])
	box := strings.Trim(head[2], `"`)
	var flags []string
	if i, j := strings.Index(line, "("), strings.Index(line, ")"); i >= 0 && j > i && j < open {
		flags = strings.Fields(line[i+1 : j])
	}
	if !strings.HasSuffix(line, "+}") {
		s.send("+ go on")
	}
	raw := make([]byte, n)
	if _, err := io.ReadFull(s.r, raw); err != nil {
		return
	}
	s.r.ReadString('\n')
	uid := s.srv.put(box, string(raw), flags, time.Now())
	s.send("%s OK [APPENDUID 1 %d] appended", tag, uid)
}

// SMTP is the SMTP server: it takes every message, AUTH included.
type SMTP struct {
	Addr string
	// OnMessage, when set, is given each message taken (a program keeps
	// them in files); set it before the first is sent.
	OnMessage func(data string)

	mu     sync.Mutex
	got    []string
	ln     net.Listener
	config *tls.Config
}

// NewSMTP starts an SMTP server, stopped when the test ends.
func NewSMTP(t testing.TB) *SMTP {
	t.Helper()
	srv, err := ListenSMTP("127.0.0.1:0", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	return srv
}

// ListenSMTP starts NewSMTP's server at addr, for a program: Close stops
// it. With config it offers STARTTLS (as on port 587).
func ListenSMTP(addr string, config *tls.Config) (*SMTP, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	srv := &SMTP{Addr: ln.Addr().String(), ln: ln, config: config}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.serve(c)
		}
	}()
	return srv, nil
}

// Close stops the server listening.
func (srv *SMTP) Close() error { return srv.ln.Close() }

// Delivered are the messages taken, as their DATA came.
func (srv *SMTP) Delivered() []string {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	return append([]string(nil), srv.got...)
}

func (srv *SMTP) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(s string) { c.Write([]byte(s + "\r\n")) }
	secure := false
	say("220 mailtest")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			say("250-mailtest")
			say("250-8BITMIME")
			if srv.config != nil && !secure {
				say("250-STARTTLS")
			}
			say("250 AUTH PLAIN LOGIN")
		case strings.HasPrefix(cmd, "STARTTLS") && srv.config != nil && !secure:
			say("220 go ahead")
			upgraded := tls.Server(c, srv.config)
			if upgraded.Handshake() != nil {
				return
			}
			c, r, secure = upgraded, bufio.NewReader(upgraded), true
		case strings.HasPrefix(cmd, "HELO"):
			say("250 mailtest")
		case strings.HasPrefix(cmd, "AUTH"):
			say("235 welcome")
		case strings.HasPrefix(cmd, "DATA"):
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
				b.WriteString(strings.TrimPrefix(l, "."))
			}
			srv.mu.Lock()
			srv.got = append(srv.got, b.String())
			srv.mu.Unlock()
			if srv.OnMessage != nil {
				srv.OnMessage(b.String())
			}
			say("250 queued")
		case strings.HasPrefix(cmd, "QUIT"):
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

// Certificate is a self-signed certificate for 127.0.0.1 and localhost, a
// day long: the servers' TLS configuration, and the certificate as PEM for
// the client to trust (SSL_CERT_FILE).
func Certificate() (*tls.Config, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "mailtest"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}, DNSNames: []string{"localhost"},
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	return config, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), nil
}
