package mailcore

import (
	"strings"

	"goframework.io/codecs-text-email/reader"
)

// OriginalHTML is a message's HTML part exactly as it was sent — only its
// transfer encoding and charset undone — for opening in a browser. The
// copy the window keeps (Message.HTML) has had its scripts, styles and
// frames taken out for the in-app view; this one has not. ok is false for
// a message with no HTML part. An attached .html file is not the message's
// HTML and is not taken.
func OriginalHTML(raw []byte) (html string, ok bool) {
	root, _ := reader.Parse(raw, reader.DefaultLimits)
	if root == nil {
		return "", false
	}
	return findHTMLPart(root, 0)
}

func findHTMLPart(p *reader.Entity, depth int) (string, bool) {
	if depth > 20 || p.Disposition == "attachment" {
		return "", false
	}
	switch {
	case p.Type == "text/html":
		return string(decodeCharset(capped(p.Data()), p.Params["charset"])), true
	case strings.HasPrefix(p.Type, "multipart/"):
		for _, part := range p.Parts {
			if html, ok := findHTMLPart(part, depth+1); ok {
				return html, true
			}
		}
	}
	return "", false
}
