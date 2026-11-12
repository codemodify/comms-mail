package mailcore

import (
	"bufio"
	"strings"
	"testing"
	"time"
)

// FuzzPOP3Responses runs a session's reading commands — CAPA, STAT, UIDL,
// RETR — against a server that answers with the fuzz input: status
// lines, dot-terminated listings, dot-stuffed messages, and the message
// ids made from the UIDLs it lists.
func FuzzPOP3Responses(f *testing.F) {
	for _, s := range []string{
		"+OK\r\nSTLS\r\nUIDL\r\n.\r\n+OK 2 320\r\n+OK\r\n1 whqtswO00WBw418f9t5JxYwZ\r\n2 QhdPYR:00WBw1Ph7x7\r\n.\r\n+OK 120 octets\r\nSubject: hi\r\n\r\n..dot-stuffed\r\n.\r\n",
		"-ERR no CAPA\r\n+OK 0 0\r\n+OK\r\n.\r\n-ERR no such message\r\n",
		"+OK\r\nUSER\r\n.\r\n+OK x\r\n+OK\r\n1\r\nnot-a-number uid\r\n3 ../../etc\x00/passwd\r\n.\r\n+OK\r\nline\r\n",
		"+OK\n.\n+OK 1 1\n+OK\n1 a\n.\n+OK\n.\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		conn := newFuzzConn(data)
		c := &pop3Client{conn: conn, r: bufio.NewReader(conn), timeout: time.Second}
		_ = c.serverHasSTLS()
		_, _ = c.stat()
		list, _ := c.uidl()
		for _, u := range list {
			id := popMessageID("acct-1", u.UIDL)
			if !strings.HasPrefix(string(id), "acct-1-pop-") || strings.ContainsAny(string(id), "/\\\x00 ") {
				t.Fatalf("popMessageID(%q) = %q", u.UIDL, id)
			}
		}
		if raw, err := c.retr(1); err == nil && len(raw) > len(data)*2 {
			t.Fatalf("a message of %d bytes from %d", len(raw), len(data))
		}
		c.close()
	})
}
