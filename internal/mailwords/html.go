package mailwords

import (
	"encoding/base64"
	stdhtml "html"
	"regexp"
	"strings"

	"github.com/codemodify/comms-mail/mailcore"
)

// A message's HTML as the window's and the terminal's Open HTML hand it to
// the browser: as it was sent, its inline images embedded, scripts blocked.

// BrowserCSP is what the page opened in the browser may not do: run
// scripts (a local file would run them), embed plugins or frames, send a
// form. Everything else — styles, remote images — is as the sender made it.
const BrowserCSP = "script-src 'none'; object-src 'none'; frame-src 'none'; base-uri 'none'; form-action 'none'"

// HTMLViewPattern names the pages handed to the browser.
const HTMLViewPattern = "comms-mail-html-*.html"

// BrowserPage is the HTML as sent, its inline images embedded, under the
// policy above. A charset of our own comes first: the text is UTF-8 now,
// whatever the part said.
func BrowserPage(html string, images []mailcore.InlineImage) string {
	return "<!doctype html>\n<meta charset=\"utf-8\">\n<meta http-equiv=\"Content-Security-Policy\" content=\"" + BrowserCSP + "\">\n" +
		InlineCIDImages(html, images)
}

// remoteSrcRe finds an element's image sources: src, srcset, background.
var remoteSrcRe = regexp.MustCompile(`(?i)\s(src|srcset|background)\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)

// InlineCIDImages embeds the message's inline images (src="cid:…") as
// data: URIs, which a browser can show from a file; every other source is
// left as it was sent.
func InlineCIDImages(body string, images []mailcore.InlineImage) string {
	if len(images) == 0 {
		return body
	}
	byCID := map[string]mailcore.InlineImage{}
	for _, im := range images {
		byCID[strings.ToLower(im.CID)] = im
	}
	return remoteSrcRe.ReplaceAllStringFunc(body, func(attr string) string {
		m := remoteSrcRe.FindStringSubmatch(attr)
		if strings.ToLower(m[1]) != "src" {
			return attr
		}
		val := stdhtml.UnescapeString(strings.Trim(m[2], `"'`))
		if rest, ok := cutFold(strings.TrimSpace(val), "cid:"); ok {
			if im, ok := byCID[strings.ToLower(strings.Trim(rest, "<>"))]; ok {
				return ` src="data:` + im.MIME + `;base64,` + base64.StdEncoding.EncodeToString(im.Data) + `"`
			}
		}
		return attr
	})
}

func cutFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return "", false
}
