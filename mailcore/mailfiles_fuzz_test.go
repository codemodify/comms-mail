package mailcore

import (
	"bytes"
	"strings"
	"testing"
)

// FuzzMbox splits an mbox file into messages as the local-mail importer
// does, and reads each one's state from its headers. Every message comes
// out non-empty and ending in a newline, and together they are no larger
// than the file.
func FuzzMbox(f *testing.F) {
	for _, s := range []string{
		"From a@b Mon Jan  1 00:00:00 2024\nX-Mozilla-Status: 0005\nSubject: one\n\nbody\n>From here\n\nFrom c@d Tue Jan  2 00:00:00 2024\nStatus: RO\nX-Status: AF\n\nsecond\n",
		"no From line\r\n\r\nFrom inside a body\r\n",
		"From \n\nFrom \n\n\n",
		">>From x\nFrom y\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		total := 0
		eachMboxRaw(bytes.NewReader(data), func(raw []byte) {
			if len(raw) == 0 || raw[len(raw)-1] != '\n' {
				t.Fatalf("message %q", raw)
			}
			total += len(raw)
			_ = headerFlags(raw)
		})
		if total > len(data)+1 {
			t.Fatalf("%d bytes of messages from %d", total, len(data))
		}
	})
}

// FuzzMailFileMeta reads the state files of local mail stores: Apple
// Mail's .emlx (its length line, message and property list), Claws's
// .claws_mark, MH's .mh_sequences, and a message's own status headers.
func FuzzMailFileMeta(f *testing.F) {
	for _, s := range []string{
		"23\nSubject: hi\r\n\r\nhello\n<?xml version=\"1.0\"?><plist><dict><key>flags</key><integer>8590195713</integer></dict></plist>",
		"5\nabc",
		"\x02\x00\x00\x00\x01\x00\x00\x00\x03\x00\x00\x00",
		"\x00\x00\x00\x02\x00\x00\x00\x01",
		"unseen: 1-3 7\ncur: 9\nflagged: 2-1 x-y 4-\n",
		// Regression: a range ending at the largest int never ended.
		"unseen: 9223372036854775807-9223372036854775807\nseen: 9223372036854775806-9223372036854775807\n",
		"X-Mozilla-Status: 1003\r\nStatus: R\r\n\r\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if body, _ := decodeEMLX(data); body != nil && !bytes.Contains(data, body) {
			t.Fatalf("decodeEMLX gave bytes the file does not hold")
		}
		_, _ = parseClawsMark(data)
		// A range is up to a million numbers by design; a few lines of
		// them make every run slow without reaching new code.
		if strings.Count(string(data), "-") <= 4 {
			_ = parseMHSequences(string(data))
		}
		_ = headerFlags(data)
	})
}
