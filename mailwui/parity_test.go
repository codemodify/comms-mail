package mailwui

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/codemodify/comms-mail/mailwui/frontend"
)

// TestThePageHasTheWindowsMenus: what the window does from its folder and
// message menus is in the page too (the owner signed the window off,
// 2026-11-17), with the window's keys a browser leaves to a page and the
// window's words for Test connection and Account saved; the page built
// from web/src holds them (build.sh was run).
func TestThePageHasTheWindowsMenus(t *testing.T) {
	read := func(name string) string {
		data, err := fs.ReadFile(frontend.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	html, script := read("index.html"), read("app.js")
	for _, id := range []string{`id="act-folder"`, `id="r-mute"`, `id="r-vip"`, `id="r-source"`, `id="acc-store"`, `id="dlg-folder"`,
		`id="dlg-name"`, `id="dlg-source"`} {
		if !strings.Contains(html, id) {
			t.Errorf("index.html has no %s", id)
		}
	}
	for _, words := range []string{"Mark Folder Read", "New Folder…", "New Subfolder…", "Rename Folder…", "Delete Folder…", "Compact Folder",
		"Muted thread", "VIP: ", "Folder marked read", "Test failed: ", "none answered:", "Its password is in secretvault.",
		"Ctrl+F", "Ctrl+U", "Ctrl+Z"} {
		if !strings.Contains(script, words) && !strings.Contains(script, strings.ReplaceAll(words, "…", `\u2026`)) {
			t.Errorf("app.js has no %q", words)
		}
	}
	for _, call := range []string{".MarkFolderRead", ".CreateFolder", ".RenameFolder", ".DeleteFolder", ".CompactFolder", ".MuteThread", ".PutVIP", ".Source"} {
		if !strings.Contains(script, call) {
			t.Errorf("app.js makes no %s call", call)
		}
	}
}
