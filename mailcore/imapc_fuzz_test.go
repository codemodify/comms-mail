package mailcore

import (
	"bufio"
	"bytes"
	"net"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// fuzzConn is a connection whose peer sends data and then closes: what a
// server (IMAP, POP3) says, from a fuzz input. What the client writes is
// thrown away.
type fuzzConn struct{ r *bytes.Reader }

func newFuzzConn(data []byte) *fuzzConn { return &fuzzConn{r: bytes.NewReader(data)} }

func (c *fuzzConn) Read(p []byte) (int, error)       { return c.r.Read(p) }
func (c *fuzzConn) Write(p []byte) (int, error)      { return len(p), nil }
func (c *fuzzConn) Close() error                     { return nil }
func (c *fuzzConn) LocalAddr() net.Addr              { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }
func (c *fuzzConn) RemoteAddr() net.Addr             { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }
func (c *fuzzConn) SetDeadline(time.Time) error      { return nil }
func (c *fuzzConn) SetReadDeadline(time.Time) error  { return nil }
func (c *fuzzConn) SetWriteDeadline(time.Time) error { return nil }

// fuzzIMAPClient is an IMAP client already connected, with INBOX
// selected, to a server that answers data.
func fuzzIMAPClient(data []byte) *imapClient {
	c := newIMAPClient(ServerConfig{}, "fuzz@example.com")
	conn := newFuzzConn(data)
	c.conn, c.r, c.selected = conn, bufio.NewReader(conn), "INBOX"
	return c
}

// imapSeeds are server responses of every kind the client reads, as
// servers write them.
var imapSeeds = []string{
	"* LIST (\\HasNoChildren \\Sent) \"/\" \"Sent\"\r\n* LIST () \".\" \"&AMk-l&AOk-ments\"\r\n* LSUB () \"/\" INBOX\r\nA001 OK LIST done\r\n",
	"* LIST (\\Noselect) NIL \"\"\r\n* LIST (\\HasChildren) \"/\" {5}\r\nAr\"ch\r\n",
	"* 3 EXISTS\r\n* 0 RECENT\r\n* FLAGS (\\Seen \\Answered $Forwarded)\r\n* OK [UIDVALIDITY 1234] x\r\n* OK [UIDNEXT 9] x\r\n* OK [HIGHESTMODSEQ 77] x\r\nA001 OK [READ-WRITE] SELECT done\r\n",
	"* VANISHED (EARLIER) 1:3,7,10:12\r\n* VANISHED 41\r\nA001 OK\r\n",
	"* 1 FETCH (UID 17 FLAGS (\\Seen) RFC822.SIZE 80 ENVELOPE (\"11-Sep-2026 17:00:00 +0000\" \"uid fetch\" ((\"Bot\" NIL \"bot\" \"example.com\")) NIL NIL ((\"Ada\" NIL \"ada\" \"example.com\")) NIL NIL NIL NIL) BODYSTRUCTURE (\"text\" \"plain\" (\"charset\" \"utf-8\") NIL NIL \"7bit\" 12 1))\r\nA001 OK FETCH done\r\n",
	"* 2 FETCH (ENVELOPE (\"Mon, 1 Jan 2024 00:00:00 +0000\" \"SQUID Game =?utf-8?q?caf=C3=A9?=\" ((\"B\" NIL \"b\" \"ex.com\")) NIL NIL ((\"A\" NIL \"a\" \"ex.com\")) ((NIL NIL \"c\" \"ex.com\")) NIL \"<p@ex>\" \"<m7@ex>\") UID 7 MODSEQ (12) BODYSTRUCTURE ((\"text\" \"plain\" (\"charset\" \"utf-8\") NIL NIL \"7bit\" 12 1)((\"text\" \"html\" NIL NIL NIL \"quoted-printable\" 30 2)(\"image\" \"png\" (\"name\" \"a.png\") \"<c1>\" NIL \"base64\" 400) \"related\") (\"application\" \"octet-stream\" (\"name\" \"=?utf-8?b?w6k=?=\") NIL NIL \"base64\" 900) \"mixed\"))\r\nA001 OK\r\n",
	"* 3 FETCH (UID 8 BODY[] {11}\r\nhello world)\r\nA001 OK FETCH done\r\n",
	"* 3 FETCH (UID 8 BODY[] \"short body\")\r\nA001 OK\r\n",
	"* 1 FETCH (UID 9 BODY[HEADER.FIELDS (SUBJECT LIST-ID)] {38}\r\nSubject: hello\r\nList-Id: <a.b.c>\r\n\r\n)\r\nA001 OK\r\n",
	"* 4 FETCH (UID 10 FLAGS (\\Seen \\Flagged $Label1) MODSEQ (900))\r\n* 5 FETCH (FLAGS () UID 11)\r\nA001 OK\r\n",
	"A001 OK [COPYUID 38505 304,319:320 3956:3958] Done\r\n",
	"* OK [COPYUID 38505 304 3956] Moved\r\n* 2 EXPUNGE\r\nA001 OK [APPENDUID 38505 3955] APPEND completed\r\n",
	"* SEARCH 2 84 882\r\nA001 OK SEARCH completed\r\n",
	"* 12 FETCH (FLAGS (\\Seen) RFC822.SIZE 44827 BODY[TEXT] {5}\r\nFrom: a@b\r\nSubject: hi\r\nDate: Mon, 02 Jan 2006 15:04:05 -0700\r\nbody\r\n)\r\n",
	"+ idling\r\n* 4 EXISTS\r\nA001 NO [ALERT] nope\r\n",
	"* 1 FETCH (BODY[1] {0}\r\n)\r\nA001 BAD\r\n",
	"* 1 FETCH (UID 1 BODY[] {3}\r\nab",

	// Regressions. A range ending at the largest int never ended (atoi
	// wrapped, and n <= hi held for every n); a literal's huge length
	// overflowed the index it was added to; an index found in a line
	// upper-cased cut the line itself, which ToUpper had made longer.
	"* VANISHED 9223372036854775800:9223372036854775807\r\n",
	"A001 OK [COPYUID 1 9223372036854775800:9223372036854775807 1:8] x\r\n",
	"* 1 FETCH (UID 1 BODY[] {9223372036854775807}\r\n",
	"* 1 FETCH (UID 1 BODY[HEADER.FIELDS (SUBJECT)] {9223372036854775807}\r\n",
	"* 1 FETCH (UID 1 X {99999999999999999999}\r\n)\r\n",
	"\xff\xff\xff\xff\xff\xff* 1 FETCH (UID 1)\r\n\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff OK [COPYUID 1 2 3]\r\n\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xffVANISHED\r\n",
	"\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xffHEADER.FIELDS\r\n\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff[APPENDUID 1 2]\r\n",
}

// FuzzIMAPResponses reads what a server sends as the client reads it — line
// by line, literals included — and puts every line through each response
// parser: LIST/LSUB, SELECT's codes, VANISHED, FETCH (flags, envelope,
// body structure, literal bodies, header fields), COPYUID, APPENDUID and
// SEARCH. It then runs a few commands against the same bytes, so the
// tagged completion is read as a session reads it.
func FuzzIMAPResponses(f *testing.F) {
	for _, s := range imapSeeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		c := fuzzIMAPClient(data)
		var lines []string
		for len(lines) < 4096 {
			ln, err := c.readRawLocked()
			if ln != "" {
				lines = append(lines, ln)
			}
			if err != nil {
				break
			}
		}
		for _, ln := range lines {
			if b, ok := parseIMAPList(ln); ok {
				_ = DecodeIMAPUTF7(b.Name)
				_ = folderKindFromIMAP(b.Name, b.Attrs)
			}
			_, _ = parseListLine(ln)
			_, _ = parseCopyUID(ln)
			_, _ = parseAppendUID(ln)
			block, rest := cutHeaderLiteral(ln)
			if len(block)+len(rest) > len(ln) {
				t.Fatalf("cutHeaderLiteral(%q) gave more than it was given", ln)
			}
			_ = headersOf([]byte(block), []string{"Subject", "List-Id"})
		}
		_ = parseSelect(lines)
		_ = parseVanished(lines)
		_ = copyUIDMap(lines)
		_ = parseSearchUIDs(lines)
		for _, m := range parseUIDFetchMeta(lines) {
			for _, p := range m.Parts {
				if strings.Trim(p.ID, "0123456789.") != "" {
					t.Fatalf("part id %q", p.ID)
				}
			}
			_ = imapKeywords(m.Flags)
		}
		_ = parseFetchLines(lines, "INBOX")
		joined := strings.Join(lines, "")
		if body := extractLiteralBody(lines); len(body) > len(joined) {
			t.Fatalf("a body of %d bytes from %d", len(body), len(joined))
		}

		// The same bytes as the answers to commands.
		_, _ = fuzzIMAPClient(data).uidFetchMeta(1)
		_, _ = fuzzIMAPClient(data).uidFetchHeaderFields("1:*", []string{"Subject", "List-Id"})
		if body, err := fuzzIMAPClient(data).uidFetchRFC822(1); err == nil && len(body) > len(data) {
			t.Fatalf("a body of %d bytes from %d", len(body), len(data))
		}
		_, _ = fuzzIMAPClient(data).uidMoveSet([]uint32{1, 2, 3}, "Archive")
		_, _, _ = fuzzIMAPClient(data).selectSync("INBOX", true, folderMeta{})
		_, _ = fuzzIMAPClient(data).search("ALL")
	})
}

// FuzzIMAPSexp reads one parenthesised FETCH attribute list, as a FETCH
// line carries it, into the message's metadata: the reader of lists,
// quoted strings, literals, atoms and NIL, then the envelope's addresses
// and the body structure's parts.
func FuzzIMAPSexp(f *testing.F) {
	for _, s := range imapSeeds {
		if i := fetchAttrStart(s); i >= 0 {
			f.Add(s[i:])
		}
	}
	f.Add(`(BODYSTRUCTURE (("text" "plain" NIL NIL NIL "7bit" 1 1)("text" "html" NIL NIL NIL "7bit" 1 1) "alternative"))`)
	f.Add(`(UID {2}` + "\r\n" + `12 FLAGS (\Seen) ENVELOPE (NIL NIL NIL NIL NIL NIL))`)
	f.Add(`(X "a\"b\\" NIL nil NILS 007 -1 {0}` + "\r\n" + `)`)
	f.Fuzz(func(t *testing.T, s string) {
		v, next, _ := parseSexp(s, 0)
		if next < 0 || next > len(s) {
			t.Fatalf("parseSexp(%q) stopped at %d", s, next)
		}
		m, _ := metaFromAttrs(v)
		applyEnvelope(&m, v)
		_ = formatAddrList(v)
		for _, p := range walkBodyStructure(v, "") {
			if strings.Trim(p.ID, "0123456789.") != "" {
				t.Fatalf("part id %q", p.ID)
			}
		}
	})
}

// FuzzIMAPUTF7 decodes mailbox names as a server writes them (modified
// UTF-7), and checks that every UTF-8 name survives encoding and decoding
// unchanged, and that its encoding is printable ASCII.
func FuzzIMAPUTF7(f *testing.F) {
	for _, s := range []string{"INBOX", "&AMk-l&AOk-ments", "Entw&APw-rfe", "&ZeVnLIqe-", "a&-b", "&", "&-", "&Jjo-!", "&2D3eAQ-", "Sent/Ärger", "日本語", "a&b\x00\x7f"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_ = DecodeIMAPUTF7(s)
		_ = ValidPartID(s)
		_, _ = IMAPMailbox(s)
		if !utf8.ValidString(s) {
			return
		}
		enc := EncodeIMAPUTF7(s)
		for i := 0; i < len(enc); i++ {
			if enc[i] < 0x20 || enc[i] >= 0x7f {
				t.Fatalf("EncodeIMAPUTF7(%q) = %q: not printable ASCII", s, enc)
			}
		}
		if dec := DecodeIMAPUTF7(enc); dec != s {
			t.Fatalf("EncodeIMAPUTF7(%q) = %q, which decodes to %q", s, enc, dec)
		}
	})
}

// A server's list nested past any body structure is refused with an
// error at maxSexpDepth: each level was a frame of the reader's stack, and
// a line of a few hundred MB of "(" overflowed it.
func TestIMAPSexpDepthIsBounded(t *testing.T) {
	_, _, err := parseSexp(strings.Repeat("(", 1<<20), 0)
	if err == nil {
		t.Fatal("a list nested a million deep was read")
	}
	if _, _, err := parseSexp(strings.Repeat("(", 50)+strings.Repeat(")", 50), 0); err != nil {
		t.Fatalf("50 levels: %v", err)
	}
}
