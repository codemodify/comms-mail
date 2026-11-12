package mailcore

import (
	"bytes"
	"encoding/base64"
	"testing"
)

// FuzzBinaryPlist reads a property list as macOS writes them (binary, or
// XML through decodePlist), and an NSKeyedArchiver archive in it, as the
// Apple Mail importer reads Accounts4.sqlite's values and its plists.
func FuzzBinaryPlist(f *testing.F) {
	for _, s := range []string{bplistPlain, bplistArchStr, bplistArchTrue, bplistArchNum, bplistArchNumStr, bplistArchAliases} {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>MailAccounts</key><array><dict><key>Hostname</key><string>imap.example.com</string><key>PortNumber</key><integer>993</integer><key>SSLEnabled</key><true/><key>Ratio</key><real>1.5</real></dict></array></dict></plist>`))
	f.Add(doublingBplist())
	for _, o := range hugeLengthObjects {
		f.Add(oneObjectBplist(o))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if v, err := decodeBinaryPlist(data); err == nil {
			_, _ = unarchiveKeyed(v)
		}
		_ = appleAliasAddress(appleArchivedValue(data))
		_, _ = decodePlist(bytes.NewReader(data))
	})
}

// doublingBplist is a binary plist of 64 arrays, each holding the next
// one twice, and the last an integer: read by following references, 2^63
// integers, all valid, within the depth limit. The regression for
// bplist's budget, which ends it.
func doublingBplist() []byte {
	const n = 64
	b := []byte("bplist00")
	offsets := make([]byte, 0, n)
	for i := 0; i < n-1; i++ {
		offsets = append(offsets, byte(len(b)))
		b = append(b, 0xA2, byte(i+1), byte(i+1))
	}
	offsets = append(offsets, byte(len(b)))
	b = append(b, 0x10, 0x07)
	table := len(b)
	b = append(b, offsets...)
	trailer := make([]byte, 32)
	trailer[6], trailer[7] = 1, 1 // offset and ref sizes
	trailer[15] = n               // the number of objects
	trailer[31] = byte(table)     // where the offset table is
	return append(b, trailer...)
}

// The doubling list is refused once the budget is spent, not read for
// ever.
func TestBinaryPlistDoublingEnds(t *testing.T) {
	if _, err := decodeBinaryPlist(doublingBplist()); err == nil {
		t.Fatal("2^63 objects were read")
	}
}

// hugeLengthObjects are a string, a UTF-16 string and a data object whose
// lengths are near 2^64 and 2^63: added to the offset, they wrapped
// around to pass the bounds check, and the slice or make that followed
// panicked.
var hugeLengthObjects = [][]byte{
	{0x5F, 0x13, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xF0},
	{0x6F, 0x13, 0x80, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	{0x4F, 0x13, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF},
}

// oneObjectBplist is a binary plist of the one object obj.
func oneObjectBplist(obj []byte) []byte {
	b := append([]byte("bplist00"), obj...)
	table := len(b)
	b = append(b, 8)
	trailer := make([]byte, 32)
	trailer[6], trailer[7] = 1, 1
	trailer[15] = 1
	trailer[31] = byte(table)
	return append(b, trailer...)
}

func TestBinaryPlistHugeLengthIsRefused(t *testing.T) {
	for _, o := range hugeLengthObjects {
		if v, err := decodeBinaryPlist(oneObjectBplist(o)); err == nil {
			t.Fatalf("% x read as %v", o, v)
		}
	}
}
