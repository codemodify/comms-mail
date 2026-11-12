package mailcore

import (
	"strings"
	"testing"
)

// FuzzHeaderValues builds header values from what a person types — an
// address list, a subject, Message-IDs, a file name — and checks that no
// value that is accepted can carry a CR, LF or NUL into the header.
func FuzzHeaderValues(f *testing.F) {
	for _, s := range []string{
		`"Ada, L." <ada@example.com>, b@example.com`,
		"Café — résumé",
		"<a@b> <c@d> junk <<e@f>>",
		"name\"with\\quotes.pdf",
		"x@y\r\nBcc: evil@example.com",
		"=?utf-8?q?\r\n?=",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		check := func(what, out string, err error) {
			if err == nil && hasCTL(out) {
				t.Fatalf("%s(%q) = %q", what, v, out)
			}
		}
		out, err := encodeAddressList("To", v)
		check("encodeAddressList", out, err)
		out, err = encodeUnstructured("Subject", v)
		check("encodeUnstructured", out, err)
		out, err = encodeMsgIDList("References", v)
		check("encodeMsgIDList", out, err)
		out, err = paramValue("filename", v)
		check("paramValue", out, err)
		if err == nil && strings.ContainsAny(out, `"\`) {
			t.Fatalf("paramValue(%q) = %q", v, out)
		}
		if s := sanitizeHeaderValue(v); hasCTL(s) {
			t.Fatalf("sanitizeHeaderValue(%q) = %q", v, s)
		}
	})
}
