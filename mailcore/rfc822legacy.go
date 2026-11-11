package mailcore

import (
	"bytes"
	"fmt"
	"mime/quotedprintable"
	"strings"
	"time"
)

// sevenBitText is the text's transfer encoding and its lines: 7bit when
// it is ASCII in lines of 998 octets at most, else quoted-printable; CRLF
// lines either way, the last one ended.
func sevenBitText(body string) (string, string) {
	text := toCRLF(body)
	if !strings.HasSuffix(text, "\r\n") {
		text += "\r\n"
	}
	plain := true
	for _, line := range strings.Split(text, "\r\n") {
		if len(line) > 998 {
			plain = false
		}
	}
	for i := 0; plain && i < len(text); i++ {
		c := text[i]
		plain = c < 0x80 && (c >= 0x20 || c == '\t' || c == '\r' || c == '\n')
	}
	if plain {
		return "7bit", text
	}
	var b bytes.Buffer
	w := quotedprintable.NewWriter(&b)
	_, _ = w.Write([]byte(text))
	_ = w.Close()
	out := b.String()
	if !strings.HasSuffix(out, "\r\n") {
		out += "\r\n"
	}
	return "quoted-printable", out
}

// legacyRFC822 is comms-mail's own writer, kept for what
// codecs-text-email does not write (see BuildRFC822Draft): a draft whose
// addresses are as typed, not yet valid ones (app-only), an iTIP object
// in it as an alternative to the text (RFC 6047), as BuildRFC822Strict
// writes it.
//
// Its text is quoted-printable when it is not ASCII, so the message is
// 7-bit and any SMTP server takes it.
//
// Two things it deliberately does NOT do:
//
//   - It never emits a Bcc header. Bcc recipients are passed to SMTP as
//     RCPT TO only; writing the header disclosed the blind list to every
//     recipient (and to the Sent copy on the server).
//   - It never copies a raw header value through. Every value is validated
//     for CR/LF (ErrHeaderInjection) and RFC 2047-encoded, so a To: field
//     containing "\r\nX-Evil: 1" cannot inject a header or a body.
func legacyRFC822(msg Message, ident Identity, files []AttachedFile) ([]byte, error) {
	from := strings.TrimSpace(msg.From)
	if from == "" && ident.Address != "" {
		from = ident.DisplayFrom()
	}
	body := msg.Body
	if ident.Signature != "" && !msg.SignatureInBody && !strings.Contains(body, ident.Signature) {
		body = strings.TrimRight(body, "\n") + "\n\n-- \n" + ident.Signature + "\n"
	}

	type field struct {
		name  string
		value string
	}
	var fields []field
	add := func(name, v string, enc func(string, string) (string, error)) error {
		out, err := enc(name, v)
		if err != nil {
			return err
		}
		if strings.TrimSpace(out) == "" {
			return nil
		}
		fields = append(fields, field{name, out})
		return nil
	}
	if err := add("From", from, encodeAddressList); err != nil {
		return nil, err
	}
	if err := add("To", msg.To, encodeAddressList); err != nil {
		return nil, err
	}
	if err := add("Cc", msg.Cc, encodeAddressList); err != nil {
		return nil, err
	}
	// Bcc is intentionally absent — see the doc comment.
	if err := add("Subject", msg.Subject, encodeUnstructured); err != nil {
		return nil, err
	}
	date := msg.Date
	if date.IsZero() {
		date = time.Now()
	}
	fields = append(fields, field{"Date", date.Format(time.RFC1123Z)})
	mid := strings.TrimSpace(msg.RFCMessageID)
	if mid == "" {
		mid = newMessageID(firstNonEmpty(ident.Address, from))
	}
	if err := add("Message-ID", mid, encodeMsgIDList); err != nil {
		return nil, err
	}
	if err := add("In-Reply-To", msg.InReplyTo, encodeMsgIDList); err != nil {
		return nil, err
	}
	if err := add("References", msg.References, encodeMsgIDList); err != nil {
		return nil, err
	}
	fields = append(fields, field{"MIME-Version", "1.0"})

	var b bytes.Buffer
	writeFields := func(extra ...field) {
		for _, f := range append(fields, extra...) {
			fmt.Fprintf(&b, "%s: %s\r\n", f.name, f.value)
		}
	}
	// An iTIP object rides as an alternative to the text; the rest are
	// attachments.
	var cal *AttachedFile
	var attach []AttachedFile
	for i, f := range files {
		if f.Method != "" && cal == nil {
			cal = &files[i]
			continue
		}
		attach = append(attach, f)
	}
	if cal != nil && !validICSMethod(cal.Method) {
		return nil, fmt.Errorf("mail: bad calendar method %q", cal.Method)
	}
	cte, text := sevenBitText(body)
	if len(attach) == 0 && cal == nil {
		writeFields(
			field{"Content-Type", `text/plain; charset="utf-8"`},
			field{"Content-Transfer-Encoding", cte},
		)
		b.WriteString("\r\n")
		b.WriteString(text)
		return b.Bytes(), nil
	}
	// writeText is the body part: the text alone, or the text and the
	// calendar object as alternatives.
	writeText := func(alt string) {
		if cal == nil {
			fmt.Fprintf(&b, "Content-Type: text/plain; charset=\"utf-8\"\r\n")
			fmt.Fprintf(&b, "Content-Transfer-Encoding: %s\r\n\r\n", cte)
			b.WriteString(text)
			return
		}
		fmt.Fprintf(&b, "Content-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n", alt)
		fmt.Fprintf(&b, "--%s\r\n", alt)
		fmt.Fprintf(&b, "Content-Type: text/plain; charset=\"utf-8\"\r\n")
		fmt.Fprintf(&b, "Content-Transfer-Encoding: %s\r\n\r\n", cte)
		b.WriteString(text)
		fmt.Fprintf(&b, "--%s\r\n", alt)
		fmt.Fprintf(&b, "Content-Type: %s\r\n", calendarContentType(strings.ToUpper(cal.Method)))
		fmt.Fprintf(&b, "Content-Transfer-Encoding: base64\r\n\r\n")
		writeBase64(&b, cal.Data)
		fmt.Fprintf(&b, "--%s--\r\n", alt)
	}
	boundary := fmt.Sprintf("uitk-%d-%s", date.UnixNano(), randID(6))
	alt := boundary + "-alt"
	if len(attach) == 0 {
		// Just the text and the calendar object: the message itself is the
		// multipart/alternative.
		writeFields()
		writeText(alt)
		return b.Bytes(), nil
	}
	writeFields(field{"Content-Type", `multipart/mixed; boundary="` + boundary + `"`})
	b.WriteString("\r\n")
	fmt.Fprintf(&b, "--%s\r\n", boundary)
	writeText(alt)
	for _, f := range attach {
		ct := f.MIME
		if ct == "" {
			ct = "application/octet-stream"
		}
		if hasCTL(ct) {
			ct = "application/octet-stream"
		}
		base := AttachFileName(f.Name)
		name, err := paramValue("filename", base)
		if err != nil {
			return nil, err
		}
		encName, err := encodeUnstructured("filename", name)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "--%s\r\n", boundary)
		fmt.Fprintf(&b, "Content-Type: %s; name=\"%s\"\r\n", ct, encName)
		fmt.Fprintf(&b, "Content-Disposition: attachment; filename=\"%s\"\r\n", encName)
		fmt.Fprintf(&b, "Content-Transfer-Encoding: base64\r\n\r\n")
		writeBase64(&b, f.Data)
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return b.Bytes(), nil
}
