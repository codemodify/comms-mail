package mailcore

import "strings"

// SanitizeHTMLKeepingStyles is SanitizeHTML for a document shown in a
// sandboxed frame under a policy that loads nothing (comms-mail-wui's): the
// scripts, frames, objects and embeds, and every on… attribute, go; the
// message's <style> blocks stay, so it looks as it was sent. What a style
// could fetch (url(), @import, fonts) the frame's policy refuses, and a
// style runs nothing.
func SanitizeHTMLKeepingStyles(html string) string {
	for _, tag := range []string{"script", "iframe", "object", "embed", "frameset", "noscript"} {
		html = stripBlocks(html, tag)
	}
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
				if cleaned := stripEventAttrs(tag.String()); cleaned != "" && !openingOf(cleaned, "script", "iframe", "object", "embed", "frame", "meta", "base", "link") {
					b.WriteString(cleaned)
				}
			}
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// openingOf reports whether tag (one tag, "<...>") opens or closes an
// element of one of names.
func openingOf(tag string, names ...string) bool {
	low := strings.ToLower(strings.TrimLeft(strings.TrimPrefix(tag, "<"), "/ \t\n"))
	for _, name := range names {
		if strings.HasPrefix(low, name) && (len(low) == len(name) || strings.ContainsRune(" \t\n/>", rune(low[len(name)]))) {
			return true
		}
	}
	return false
}
