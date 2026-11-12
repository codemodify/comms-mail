package mailcore

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

var mimeRawSeeds = []string{
	"From: a@example.com\r\nTo: b@example.com\r\nSubject: =?utf-8?q?caf=C3=A9?=\r\nMIME-Version: 1.0\r\nContent-Type: multipart/signed; boundary=\"b1\"; protocol=\"application/pkcs7-signature\"; micalg=sha-256\r\n\r\n--b1\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\nh\xc3\xa9llo\r\n--b1\r\nContent-Type: application/pkcs7-signature; name=smime.p7s\r\nContent-Transfer-Encoding: base64\r\n\r\nMIIB\r\n--b1--\r\n",
	"Content-Type: multipart/encrypted; protocol=\"application/pgp-encrypted\"; boundary=x\r\n\r\n--x\r\nContent-Type: application/pgp-encrypted\r\n\r\nVersion: 1\r\n--x\r\nContent-Type: application/octet-stream\r\n\r\n-----BEGIN PGP MESSAGE-----\r\n\r\nhQ\r\n-----END PGP MESSAGE-----\r\n--x--\r\n",
	"Content-Type: application/pkcs7-mime; smime-type=enveloped-data\r\nContent-Transfer-Encoding: base64\r\n\r\nMIAGCSqGSIb3DQEHA6CAMIACAQA=\r\n",
	"Subject: folded\r\n over\r\n\tlines\r\nContent-Type: text/plain\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n-----BEGIN PGP SIGNED MESSAGE-----\r\nHash: SHA256\r\n\r\nhi=\r\n there\r\n",
	"Content-Type: multipart/mixed; boundary=o\r\n\r\npreamble\r\n--o\r\nContent-Type: multipart/alternative; boundary=i\r\n\r\n--i\r\nContent-Type: application/pgp-keys\r\nContent-Transfer-Encoding: base64\r\n\r\nAAEC\r\n--i\r\n\r\nno headers\r\n--o\r\nContent-Type: image/png\r\n\r\n\x89PNG\x00\xff\r\n",
	"\r\nbody without a header",
	"Content-Type: multipart/mixed\r\n\r\n--\r\n",
}

// FuzzMIMERaw cuts a message into its MIME structure byte for byte, as
// signing and the reading of signed and encrypted mail do: fields (folded
// ones whole), multipart bodies, transfer encodings, the format of the
// outer protection, parts of a type at any depth, and the 7-bit form a
// signature is made over, which must come out the same when made again.
func FuzzMIMERaw(f *testing.F) {
	for _, s := range mimeRawSeeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		_ = messageFormat(raw)
		entity := crlf(raw)
		_ = partsOfType(entity, "application/pgp-keys", 0)
		fields, body := splitEntity(entity)
		n := 0
		for _, fl := range fields {
			n += len(fl.raw)
			_ = fl.value()
		}
		if n+len(body) > len(entity) {
			t.Fatalf("fields and body of %d bytes from %d", n+len(body), len(entity))
		}
		media, params := contentType(fields)
		_, _ = decodedBody(fields, body)
		if strings.HasPrefix(media, "multipart/") {
			parts, _ := multipartParts(body, params["boundary"])
			for _, p := range parts {
				if !bytes.Contains(body, p) {
					t.Fatalf("a part that is not in the body")
				}
			}
		}
		_ = outerSubject(fields)
		outer, inner := splitMessage(raw)
		_ = withProtectedHeaders(outer, inner)
		_ = wrapMessage(outer, true, "multipart/mixed; boundary=x", []string{"X-A: b"}, inner)
		seven := sevenBit(inner)
		if !bytes.Equal(sevenBit(seven), seven) {
			t.Fatalf("sevenBit is not the same made again:\n%q\n%q", seven, sevenBit(seven))
		}
	})
}

// A header folded into a million lines is cut into its fields in one
// pass: adding each line to the field's text so far made it quadratic.
func TestSplitEntityIsLinear(t *testing.T) {
	raw := []byte("Subject: a" + strings.Repeat("\r\n b", 1<<20) + "\r\n\r\nbody")
	done := make(chan []mimeField, 1)
	go func() { fields, _ := splitEntity(raw); done <- fields }()
	select {
	case fields := <-done:
		if len(fields) != 1 || len(fields[0].raw) != len(raw)-len("\r\nbody") {
			t.Fatalf("%d fields", len(fields))
		}
	case <-time.After(30 * time.Second):
		t.Fatal("cutting a 4 MB header took over 30 s")
	}
}
