package mailcore

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	charsets "goframework.io/codecs-text-charsets"
	email "goframework.io/codecs-text-email"
	"golang.org/x/text/encoding/htmlindex" // R80: multibyte charsets
	"golang.org/x/text/encoding/ianaindex" // R80: multibyte charsets
)

var wordDec = &mime.WordDecoder{
	CharsetReader: charsetReader,
}

// charsetReader decodes a part's charset: the 8-bit pages through
// goframework's codecs-text-charsets, as WHATWG's encoding standard reads
// them (ISO-8859-1's and ASCII's labels as windows-1252, as browsers and
// Thunderbird do); the multibyte ones (ISO-2022-JP, Shift_JIS, EUC-JP,
// GBK, GB18030, Big5, EUC-KR) and UTF-16, which it lacks, through
// golang.org/x/text (R80). codecs-text-email will read messages (R73).
func charsetReader(charset string, input io.Reader) (io.Reader, error) {
	charset = strings.TrimSpace(charset)
	if charset == "" || strings.EqualFold(charset, "utf-8") || strings.EqualFold(charset, "us-ascii") {
		return input, nil
	}
	if page := charsets.Lookup(charset); page != nil {
		return page.Reader(input), nil
	}
	if e, err := ianaindex.MIME.Encoding(charset); err == nil && e != nil { // R80
		return e.NewDecoder().Reader(input), nil
	}
	if e, err := htmlindex.Get(charset); err == nil && e != nil { // R80
		return e.NewDecoder().Reader(input), nil
	}
	return input, nil
}

func decodeRFC2047(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	out, err := wordDec.DecodeHeader(s)
	if err != nil {
		return s
	}
	return out
}

// rawAsText is RFC822 bytes as a TextArea string (UTF-8, else Latin-1).
func rawAsText(raw []byte) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	runes := make([]rune, len(raw))
	for i, c := range raw {
		runes[i] = rune(c)
	}
	return string(runes)
}

// ParseRFC822 fills a Message from a raw message. Attachments stay as Parts.
// It reads with the standard library (net/mail, mime/multipart): goframework's
// codecs-text-email writes messages but reads none yet. // R73
func ParseRFC822(raw []byte, folder FolderID, accountID string) (Message, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return Message{}, err
	}
	h := msg.Header
	out := Message{
		Folder:       folder,
		AccountID:    accountID,
		From:         decodeRFC2047(h.Get("From")),
		To:           decodeRFC2047(h.Get("To")),
		Cc:           decodeRFC2047(h.Get("Cc")),
		Bcc:          decodeRFC2047(h.Get("Bcc")),
		ReplyTo:      decodeRFC2047(h.Get("Reply-To")),
		Subject:      decodeRFC2047(h.Get("Subject")),
		Size:         len(raw),
		RFCMessageID: h.Get("Message-Id"),
		InReplyTo:    h.Get("In-Reply-To"),
		References:   h.Get("References"),
	}
	out.ThreadID = ThreadIDOf(out)
	if t, err := mail.ParseDate(h.Get("Date")); err == nil {
		out.Date = t
	}
	ct := h.Get("Content-Type")
	media, params, _ := mime.ParseMediaType(ct)
	if media == "" {
		media = "text/plain"
	}
	body, _ := io.ReadAll(io.LimitReader(msg.Body, maxPartBytes))
	if strings.HasPrefix(strings.ToLower(media), "multipart/") {
		parseMultipart(&out, media, params["boundary"], body, "")
	} else {
		decoded := decodeTransfer(body, h.Get("Content-Transfer-Encoding"))
		decoded = decodeCharset(decoded, params["charset"])
		applyTextPart(&out, media, decoded, params["name"], false, "1")
		out.Parts = append(out.Parts, Part{
			ID: "1", MIMEType: media, Size: len(decoded), Charset: params["charset"],
			Filename: params["name"],
		})
	}
	out.Signed, out.Encrypted = recogniseProtection(media, params, out.Body)
	out.Autocrypt = h.Get("Autocrypt") != ""
	out.Auth, out.AuthWhy = authVerdict(h, out.From)
	out.AuthServer, out.DeliveredBy = authServerOf(h), deliveredBy(h)
	if out.Signed {
		// A detached signature is the signing's, not an attachment.
		dropSignatureParts(&out)
	}
	if out.Encrypted || isOpaqueSMIME(media) {
		// What can be read here is ciphertext (or, for S/MIME's opaque
		// signature, the text wrapped in it): none of it is a body to
		// show or index, and its container is no attachment.
		out.Body, out.HTML, out.Snippet = "", "", ""
		out.HasAttach, out.Attachments = false, nil
	}
	if out.Snippet == "" {
		out.Snippet = SnippetOf(DisplayBody(out))
	}
	return out, nil
}

// parseMultipart walks a multipart body. Part ids follow RFC 3501 section
// numbering: top-level parts are "1", "2", … and nested parts are
// "<parent>.<n>". The old code re-based the first nested multipart onto the
// top level, so a mixed[alternative[plain,html], pdf] message produced the
// ids 1, 2, 2 — the attachment collided with the HTML part.
func parseMultipart(out *Message, media, boundary string, body []byte, prefix string) {
	if boundary == "" {
		out.Body = string(body)
		return
	}
	r := multipart.NewReader(bytes.NewReader(body), boundary)
	i := 0
	for {
		p, err := r.NextPart()
		if err != nil {
			break
		}
		i++
		id := strconv.Itoa(i)
		if prefix != "" {
			id = prefix + "." + id
		}
		pct := p.Header.Get("Content-Type")
		pmedia, params, _ := mime.ParseMediaType(pct)
		if pmedia == "" {
			pmedia = "text/plain"
		}
		raw, _ := io.ReadAll(io.LimitReader(p, maxPartBytes))
		disp, dparams, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
		filename := dparams["filename"]
		if filename == "" {
			filename = params["name"]
		}
		filename = decodeRFC2047(filename)
		if strings.HasPrefix(strings.ToLower(pmedia), "multipart/") {
			parseMultipart(out, pmedia, params["boundary"], raw, id)
			continue
		}
		decoded := decodeTransfer(raw, p.Header.Get("Content-Transfer-Encoding"))
		inline := !strings.EqualFold(disp, "attachment")
		if strings.HasPrefix(strings.ToLower(pmedia), "text/") && filename == "" {
			decoded = decodeCharset(decoded, params["charset"])
			applyTextPart(out, pmedia, decoded, filename, strings.EqualFold(disp, "attachment"), id)
		} else if filename != "" || strings.EqualFold(disp, "attachment") {
			out.HasAttach = true
			if filename != "" && !containsStr(out.Attachments, filename) {
				out.Attachments = append(out.Attachments, filename)
			}
		}
		out.Parts = append(out.Parts, Part{
			ID: id, MIMEType: pmedia, Filename: filename, Size: len(decoded),
			Charset: params["charset"], Inline: inline && filename == "",
		})
	}
}

// maxPartBytes caps one decoded MIME part. A hostile message (or a zip-bomb
// style nesting) cannot make the daemon allocate without bound.
const maxPartBytes = 64 << 20

// PartFromRaw decodes one MIME section out of a complete RFC822 message.
// partID uses the same numbering as Message.Parts ("1", "2.1", …); an empty
// id returns the displayable text body.
func PartFromRaw(raw []byte, partID string) (PartData, bool) {
	msg, err := ParseRFC822(raw, "", "")
	if err != nil {
		return PartData{}, false
	}
	if partID == "" {
		return PartData{
			Part: Part{ID: "1", MIMEType: "text/plain", Size: len(msg.Body)},
			Data: []byte(msg.Body),
		}, true
	}
	var want Part
	found := false
	for _, p := range msg.Parts {
		if p.ID == partID {
			want = p
			found = true
			break
		}
	}
	if !found {
		if partID == "1" && len(msg.Parts) == 0 {
			return PartData{
				Part: Part{ID: "1", MIMEType: "text/plain", Size: len(msg.Body)},
				Data: []byte(msg.Body),
			}, true
		}
		return PartData{}, false
	}
	data, ok := sectionBytes(raw, partID)
	if !ok {
		return PartData{Part: want}, true
	}
	want.Size = len(data)
	return PartData{Part: want, Data: data}, true
}

// sectionBytes returns the decoded bytes of one numbered section.
func sectionBytes(raw []byte, partID string) ([]byte, bool) {
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	media, params, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	body, _ := io.ReadAll(io.LimitReader(m.Body, maxPartBytes))
	if !strings.HasPrefix(strings.ToLower(media), "multipart/") {
		if partID != "1" {
			return nil, false
		}
		dec := decodeTransfer(body, m.Header.Get("Content-Transfer-Encoding"))
		return dec, true
	}
	return walkSection(body, params["boundary"], "", partID)
}

func walkSection(body []byte, boundary, prefix, want string) ([]byte, bool) {
	if boundary == "" {
		return nil, false
	}
	r := multipart.NewReader(bytes.NewReader(body), boundary)
	i := 0
	for {
		p, err := r.NextPart()
		if err != nil {
			return nil, false
		}
		i++
		id := strconv.Itoa(i)
		if prefix != "" {
			id = prefix + "." + id
		}
		media, params, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		raw, _ := io.ReadAll(io.LimitReader(p, maxPartBytes))
		if strings.HasPrefix(strings.ToLower(media), "multipart/") {
			if b, ok := walkSection(raw, params["boundary"], id, want); ok {
				return b, true
			}
			continue
		}
		if id != want {
			continue
		}
		dec := decodeTransfer(raw, p.Header.Get("Content-Transfer-Encoding"))
		if strings.HasPrefix(strings.ToLower(media), "text/") {
			dec = decodeCharset(dec, params["charset"])
		}
		return dec, true
	}
}
func applyTextPart(out *Message, media string, data []byte, filename string, attach bool, id string) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	low := strings.ToLower(media)
	if attach && filename != "" {
		out.HasAttach = true
		if !containsStr(out.Attachments, filename) {
			out.Attachments = append(out.Attachments, filename)
		}
		return
	}
	if strings.HasPrefix(low, "text/calendar") || strings.HasPrefix(low, "text/x-vcalendar") {
		// An invite's calendar object is shown as an invite card, never as
		// the body text.
		return
	}
	if strings.Contains(low, "html") {
		if out.HTML == "" {
			out.HTML = SanitizeHTML(text)
		}
		if out.Body == "" {
			out.Body, out.HTMLText = HTMLToText(text), htmlTextVersion
		}
		return
	}
	if out.Body == "" || out.HTMLText != 0 {
		// The sender's own text, over what was made of the HTML before it.
		out.Body, out.HTMLText = text, 0
	}
}

func decodeTransfer(b []byte, enc string) []byte {
	enc = strings.ToLower(strings.TrimSpace(enc))
	switch enc {
	case "base64":
		s := bytes.Join(bytes.Fields(b), nil)
		if dec, err := decodeBase64(s); err == nil {
			return dec
		}
	case "quoted-printable":
		if dec, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(b))); err == nil {
			return dec
		}
	}
	return b
}

func decodeBase64(s []byte) ([]byte, error) {
	out := make([]byte, base64.StdEncoding.DecodedLen(len(s)))
	n, err := base64.StdEncoding.Decode(out, s)
	if err != nil && n > 0 {
		// Truncated / padded-early payloads still yield the leading bytes.
		return out[:n], nil
	}
	return out[:n], err
}
func decodeCharset(b []byte, charset string) []byte {
	if utf8.Valid(b) && (charset == "" || strings.EqualFold(charset, "utf-8") || strings.EqualFold(charset, "us-ascii")) {
		return b
	}
	r, err := charsetReader(charset, bytes.NewReader(b))
	if err != nil {
		return b
	}
	out, err := io.ReadAll(r)
	if err != nil {
		return b
	}
	return out
}

// SnippetOf is the one-line preview of a message body.
func SnippetOf(s string) string {
	if len(s) > 4096 {
		// Enough for 140 characters after the spaces fold; the rest of a
		// long text is not walked for them.
		n := 4096
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", " ")
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	runes := []rune(s)
	if len(runes) > 140 {
		return string(runes[:140]) + "…"
	}
	return s
}

func containsStr(in []string, s string) bool {
	for _, x := range in {
		if x == s {
			return true
		}
	}
	return false
}

// DisplayBody is the text-only message view: prefer text/plain, else strip
// HTML tags. There is no HTML engine — the UI never paints markup.
func DisplayBody(m Message) string {
	if m.Body != "" && !looksLikeHTML(m.Body) {
		return m.Body
	}
	if m.HTML != "" {
		return HTMLToText(m.HTML)
	}
	if m.Body != "" {
		return HTMLToText(m.Body)
	}
	return ""
}

func looksLikeHTML(s string) bool {
	low := strings.ToLower(s)
	return strings.Contains(low, "<html") || strings.Contains(low, "<body") ||
		strings.Contains(low, "<div") || strings.Contains(low, "<p>") ||
		strings.Contains(low, "<br") || strings.Contains(low, "<span") ||
		strings.Contains(low, "<table") || strings.Contains(low, "<!doctype")
}

// listRow is a message as a list shows it: headers, flags, parts and a
// snippet, without the text. A list of a large folder is sent whole on
// every refresh; the text is fetched for the message being read
// (messages.get).
func listRow(m Message) Message {
	if m.Snippet == "" && messageHasBody(m) {
		m.Snippet = SnippetOf(DisplayBody(m))
	}
	m.Body, m.HTML = "", ""
	return m
}

func listRows(msgs []Message) []Message {
	out := make([]Message, len(msgs))
	for i, m := range msgs {
		out[i] = listRow(m)
	}
	return out
}

// fullMessage is a single message for the preview: the text body for the
// Message tab, and the HTML part kept for Open HTML (plainMessage drops
// it, which is right for a list row but leaves the HTML pane empty for the
// message the user is reading).
func fullMessage(m Message) Message {
	body := DisplayBody(m)
	if m.Snippet == "" {
		m.Snippet = SnippetOf(body)
	}
	m.Body = body
	return m
}

func SanitizeHTML(html string) string {
	html = stripBlocks(html, "script")
	html = stripBlocks(html, "style")
	html = stripBlocks(html, "iframe")
	html = stripBlocks(html, "object")
	var b strings.Builder
	inTag := false
	var tag strings.Builder
	for i := 0; i < len(html); i++ {
		c := html[i]
		if c == '<' {
			inTag = true
			tag.Reset()
			tag.WriteByte(c)
			continue
		}
		if inTag {
			tag.WriteByte(c)
			if c == '>' {
				inTag = false
				cleaned := stripEventAttrs(tag.String())
				if cleaned != "" {
					b.WriteString(cleaned)
				}
			}
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func stripBlocks(s, tag string) string {
	low := strings.ToLower(s)
	open := "<" + tag
	close := "</" + tag + ">"
	var b strings.Builder
	for {
		i := strings.Index(low, open)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		restLow := low[i:]
		j := strings.Index(restLow, close)
		if j < 0 {
			return b.String()
		}
		skip := j + len(close)
		s = s[i+skip:]
		low = low[i+skip:]
	}
}

func stripEventAttrs(tag string) string {
	low := strings.ToLower(tag)
	if strings.HasPrefix(low, "<script") || strings.HasPrefix(low, "<iframe") {
		return ""
	}
	var b strings.Builder
	i := 0
	for i < len(tag) {
		if i+3 < len(tag) && (tag[i] == ' ' || tag[i] == '\t') && (tag[i+1] == 'o' || tag[i+1] == 'O') && (tag[i+2] == 'n' || tag[i+2] == 'N') {
			j := i + 3
			for j < len(tag) && tag[j] != '=' && tag[j] != '>' && tag[j] != ' ' {
				j++
			}
			if j < len(tag) && tag[j] == '=' {
				j++
				if j < len(tag) && (tag[j] == '"' || tag[j] == '\'') {
					q := tag[j]
					j++
					for j < len(tag) && tag[j] != q {
						j++
					}
					if j < len(tag) {
						j++
					}
				} else {
					for j < len(tag) && tag[j] != ' ' && tag[j] != '>' {
						j++
					}
				}
				i = j
				continue
			}
		}
		b.WriteByte(tag[i])
		i++
	}
	return b.String()
}

// BuildRFC822 writes a text or multipart message for SMTP / IMAP APPEND.
// It never fails: values that cannot be represented are sanitised, and a
// message codecs-text-email will not write (addresses as typed, no From)
// is written by comms-mail's own writer. Prefer BuildRFC822Strict on the
// send path so a bad address is reported instead of silently rewritten.
func BuildRFC822(msg Message, ident Identity, files []AttachedFile) []byte {
	raw, err := BuildRFC822Draft(msg, ident, files)
	if err != nil {
		msg.To = sanitizeHeaderValue(msg.To)
		msg.Cc = sanitizeHeaderValue(msg.Cc)
		msg.Bcc = sanitizeHeaderValue(msg.Bcc)
		msg.From = sanitizeHeaderValue(msg.From)
		msg.Subject = sanitizeHeaderValue(msg.Subject)
		msg.RFCMessageID = sanitizeHeaderValue(msg.RFCMessageID)
		msg.InReplyTo = sanitizeHeaderValue(msg.InReplyTo)
		msg.References = sanitizeHeaderValue(msg.References)
		raw, err = BuildRFC822Draft(msg, ident, files)
		if err != nil {
			return nil
		}
	}
	return raw
}

// BuildRFC822Draft is BuildRFC822Strict for a message that is kept, not
// sent: a draft's addresses may be half typed ("bob"), and its From
// empty. What codecs-text-email refuses as an address is then written by
// comms-mail's own writer (app-only: a mail client's drafts), which still
// refuses CR/LF in any header.
func BuildRFC822Draft(msg Message, ident Identity, files []AttachedFile) ([]byte, error) {
	raw, err := BuildRFC822Strict(msg, ident, files)
	if errors.Is(err, email.ErrAddress) {
		return legacyRFC822(msg, ident, files)
	}
	return raw, err
}

// BuildRFC822Strict serialises msg for the wire, through goframework's
// codecs-text-email: RFC 2047 headers, RFC 2231 file names, 7-bit bodies
// (quoted-printable or base64 as the text asks), CRLF lines.
//
// Two things it deliberately does NOT do:
//
//   - It never emits a Bcc header. Bcc recipients are passed to SMTP as
//     RCPT TO only; writing the header disclosed the blind list to every
//     recipient (and to the Sent copy on the server).
//   - It never copies a raw header value through. Every value is checked
//     for CR/LF (ErrHeaderInjection) and encoded, so a To: field
//     containing "\r\nX-Evil: 1" cannot inject a header or a body.
func BuildRFC822Strict(msg Message, ident Identity, files []AttachedFile) ([]byte, error) {
	from := strings.TrimSpace(msg.From)
	if from == "" && ident.Address != "" {
		from = ident.DisplayFrom()
	}
	body := msg.Body
	if ident.Signature != "" && !msg.SignatureInBody && !strings.Contains(body, ident.Signature) {
		body = strings.TrimRight(body, "\n") + "\n\n-- \n" + ident.Signature + "\n"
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
	m := &email.Message{Text: body, Date: msg.Date}
	if cal != nil {
		if !validICSMethod(cal.Method) {
			return nil, fmt.Errorf("mail: bad calendar method %q", cal.Method)
		}
		// RFC 6047: text/calendar beside the text, which Outlook and
		// Gmail act on (as an attachment they do not)
		m.Alternatives = []email.Part{{Type: calendarContentType(strings.ToUpper(cal.Method)), Data: cal.Data}}
	}
	var err error
	if m.From, err = oneAddress("From", from); err != nil {
		return nil, err
	}
	if m.To, err = addressList("To", msg.To); err != nil {
		return nil, err
	}
	if m.Cc, err = addressList("Cc", msg.Cc); err != nil {
		return nil, err
	}
	if m.Bcc, err = addressList("Bcc", msg.Bcc); err != nil { // checked, never written
		return nil, err
	}
	if hasCTL(msg.Subject) {
		return nil, ErrHeaderInjection{Field: "Subject", Value: msg.Subject}
	}
	m.Subject = strings.TrimSpace(msg.Subject)
	mid := strings.TrimSpace(msg.RFCMessageID)
	if mid == "" {
		mid = newMessageID(firstNonEmpty(ident.Address, from))
	}
	ids, err := messageIDs("Message-ID", mid)
	if err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		m.ID = ids[0]
	}
	if ids, err = messageIDs("In-Reply-To", msg.InReplyTo); err != nil {
		return nil, err
	} else if len(ids) > 0 {
		m.InReplyTo = ids[0]
	}
	if m.References, err = messageIDs("References", msg.References); err != nil {
		return nil, err
	}
	for _, f := range attach {
		ct := f.MIME
		if _, _, perr := mime.ParseMediaType(ct); ct == "" || hasCTL(ct) || perr != nil {
			ct = "application/octet-stream"
		}
		name, err := paramValue("filename", AttachFileName(f.Name))
		if err != nil {
			return nil, err
		}
		m.Attachments = append(m.Attachments, email.Part{Name: name, Type: ct, Data: f.Data})
	}
	var b bytes.Buffer
	if _, err := m.WriteTo(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// oneAddress is a header's single address ("Ada <ada@example.com>").
func oneAddress(field, v string) (email.Address, error) {
	list, err := addressList(field, v)
	if err != nil {
		return email.Address{}, err
	}
	if len(list) != 1 {
		return email.Address{}, fmt.Errorf("%w: %s needs one address, not %q", email.ErrAddress, field, v)
	}
	return list[0], nil
}

// addressList parses a header's address list; a value with CR or LF is
// ErrHeaderInjection, one that does not parse is email.ErrAddress.
func addressList(field, v string) ([]email.Address, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	if hasCTL(v) {
		return nil, ErrHeaderInjection{Field: field, Value: v}
	}
	list, err := email.ParseAddressList(v)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %q: %v", email.ErrAddress, field, v, err)
	}
	out := make([]email.Address, 0, len(list))
	for _, a := range list {
		if a.Address != "" {
			out = append(out, *a)
		}
	}
	return out, nil
}

// messageIDs are the IDs of Message-ID, In-Reply-To or References,
// without their brackets. Only angle-addr tokens survive; anything else is
// dropped rather than guessed.
func messageIDs(field, v string) ([]string, error) {
	if hasCTL(v) {
		return nil, ErrHeaderInjection{Field: field, Value: v}
	}
	var out []string
	for _, f := range strings.Fields(v) {
		id := strings.Trim(f, "<>")
		if id == "" || strings.ContainsAny(id, "<> \t\"") {
			continue
		}
		out = append(out, id)
	}
	return out, nil
}

// writeBase64 writes data base64-encoded in 76-column lines.
func writeBase64(b *bytes.Buffer, data []byte) {
	enc := base64.StdEncoding.EncodeToString(data)
	for i := 0; i < len(enc); i += 76 {
		end := min(i+76, len(enc))
		b.WriteString(enc[i:end])
		b.WriteString("\r\n")
	}
}

// validICSMethod reports whether m is an iTIP method name (letters only),
// safe to put in a header parameter.
func validICSMethod(m string) bool {
	if m == "" || len(m) > 20 {
		return false
	}
	for _, r := range m {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') {
			return false
		}
	}
	return true
}

// toCRLF normalises line endings and dot-stuffs nothing: net/smtp's DataWriter
// handles dot-stuffing, and IMAP APPEND counts the literal we pass verbatim.
func toCRLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// AttachedFile is a compose attachment. It is JSON-serialisable so a message
// composed offline keeps its files in the outbox queue.
type AttachedFile struct {
	Name string `json:"name"`
	MIME string `json:"mime,omitempty"`
	Data []byte `json:"data,omitempty"`
	// Method marks an iCalendar object sent as an iTIP message (RFC 6047):
	// it goes beside the text body as text/calendar; method=<Method>, the
	// part calendar software acts on, rather than as an attachment.
	Method string `json:"method,omitempty"`
}

func guessMIME(name string) string {
	ext := strings.ToLower(name)
	if i := strings.LastIndex(ext, "."); i >= 0 {
		if t := mime.TypeByExtension(ext[i:]); t != "" {
			return t
		}
	}
	return "application/octet-stream"
}

// AttachFileName is the safe base name for an attachment: no directory
// part, never empty, never "." or "..".
func AttachFileName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." {
		return "attachment"
	}
	return name
}
