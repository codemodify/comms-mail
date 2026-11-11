package mailcore

import (
	"bytes"
	"io"
	"testing"

	"golang.org/x/text/encoding/ianaindex"
)

func readCharset(t *testing.T, charset string, b []byte) string {
	t.Helper()
	r, err := charsetReader(charset, bytes.NewReader(b))
	if err != nil {
		t.Fatalf("%s: %v", charset, err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("%s: %v", charset, err)
	}
	return string(out)
}

// The 8-bit pages are codecs-text-charsets', and read every byte outside
// 0x80 to 0x9F as golang.org/x/text read them before. Within it they read
// WHATWG's way, as browsers and Thunderbird do: Windows' punctuation where
// the label says ISO-8859-1, and C1 controls where x/text gave U+FFFD.
func TestEightBitCharsetsReadAsBefore(t *testing.T) {
	var all []byte
	for i := 0; i < 256; i++ {
		if i < 0x80 || i > 0x9f {
			all = append(all, byte(i))
		}
	}
	for _, label := range []string{
		"iso-8859-2", "ISO-8859-3", "iso-8859-4", "iso-8859-5", "iso-8859-6", "iso-8859-7", "iso-8859-8",
		"iso-8859-10", "iso-8859-13", "iso-8859-14", "iso-8859-15", "latin-9", "iso-8859-16",
		"windows-1250", "windows-1251", "Windows-1252", "windows-1253", "windows-1254", "windows-1255",
		"windows-1256", "windows-1257", "windows-1258", "koi8-r", "KOI8-U", "windows-874", "latin2",
		"iso-8859-1", "latin1", "cp1251",
	} {
		e, err := ianaindex.MIME.Encoding(label)
		if err != nil || e == nil {
			continue // not one x/text's MIME index knows by this name
		}
		want, err := e.NewDecoder().Bytes(all)
		if err != nil {
			t.Fatal(label, err)
		}
		if got := readCharset(t, label, all); got != string(want) {
			t.Errorf("%s: %q, x/text read %q", label, got, want)
		}
	}
	if got := readCharset(t, "ISO-8859-1", []byte("\x93quoted\x94 \x80 caf\xe9")); got != "“quoted” € café" {
		t.Errorf("ISO-8859-1 as windows-1252: %q", got)
	}
	if got := readCharset(t, "koi8-r", []byte("\xf0\xd2\xc9\xd7\xc5\xd4")); got != "Привет" {
		t.Errorf("KOI8-R: %q", got)
	}
	if got := decodeRFC2047("=?ISO-8859-2?Q?=AEilina?="); got != "Žilina" {
		t.Errorf("RFC 2047 in ISO-8859-2: %q", got)
	}
	raw := []byte("caf\xe9 \xff")
	if got := readCharset(t, "us-ascii", raw); got != string(raw) {
		t.Errorf("us-ascii is read as it is: %q", got)
	}
}

// The multibyte charsets, which codecs-text-charsets lacks (R80), are
// still read through golang.org/x/text.
func TestMultibyteCharsetsStillRead(t *testing.T) {
	for _, c := range []struct{ charset, in, want string }{
		{"ISO-2022-JP", "\x1b$B$3$s$K$A$O\x1b(B", "こんにちは"},
		{"Shift_JIS", "\x82\xb1\x82\xf1\x82\xc9\x82\xbf\x82\xcd", "こんにちは"},
		{"EUC-JP", "\xa4\xb3\xa4\xf3\xa4\xcb\xa4\xc1\xa4\xcf", "こんにちは"},
		{"GB2312", "\xc4\xe3\xba\xc3", "你好"},
		{"GBK", "\xc4\xe3\xba\xc3", "你好"},
		{"GB18030", "\xc4\xe3\xba\xc3", "你好"},
		{"Big5", "\xa7\x41\xa6\x6e", "你好"},
		{"EUC-KR", "\xbe\xc8\xb3\xe7", "안녕"},
		{"UTF-16LE", "h\x00i\x00", "hi"},
	} {
		if got := readCharset(t, c.charset, []byte(c.in)); got != c.want {
			t.Errorf("%s: %q, want %q", c.charset, got, c.want)
		}
	}
}
