package mailui

import (
	"fmt"

	"github.com/codemodify/comms-mail/internal/mailwords"
	"github.com/codemodify/comms-mail/mailcore"
)

// HTML: nothing of the HTML is drawn in the window. A message that has an
// HTML part has an Open HTML button (reader.go) that opens it in the
// browser, as it was sent — its styles, its remote images — with scripts
// blocked, since it opens as a local file.

const htmlViewPattern = mailwords.HTMLViewPattern

func browserPage(html string, images []mailcore.InlineImage) string {
	return mailwords.BrowserPage(html, images)
}

func errNoBrowser(path string) error {
	return fmt.Errorf("no browser to open it with — the page is %s", path)
}
