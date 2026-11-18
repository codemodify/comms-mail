package mailprint

import (
	"bytes"
	"testing"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
)

// TestWritePDF: the message as the window prints it, as a PDF a viewer
// prints (the terminal's and the web page's Print), its words kept as text.
func TestWritePDF(t *testing.T) {
	m := mailcore.Message{Subject: "Quarterly figures", From: "Ada <ada@example.org>", To: "you@example.org",
		Date: time.Date(2026, 11, 18, 9, 30, 0, 0, time.UTC), Body: "The figures are in.\nSee you Monday."}
	var b bytes.Buffer
	if err := WritePDF(&b, m); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b.Bytes(), []byte("%PDF-")) || b.Len() < 500 {
		t.Fatalf("not a PDF: %d bytes, %q", b.Len(), b.Bytes()[:min(16, b.Len())])
	}
}
