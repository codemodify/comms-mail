package mailwui

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/codemodify/comms-mail/mailwui/frontend"
)

func readPage(t *testing.T, name string) string {
	t.Helper()
	data, err := fs.ReadFile(frontend.Files, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func readSource(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("web/src/main.ts")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestThePageIsTheWindow: the page has what the signed-off window has, in
// its words (the owner, 2026-11-18): the title bar's Menu, Fetch, Write and
// Search; the app menu (View, Notify, Settings); the folder menu (Move
// Folder To, Empty Trash, Remove Account…) and the message menu (Tag, Move
// to, Print…, Save As…); the reader's four tabs; the search dialog; the
// Settings tabs; Light and Dark only. The page built from web/src holds
// them (build.sh was run).
func TestThePageIsTheWindow(t *testing.T) {
	html, script := readPage(t, "index.html"), readPage(t, "app.js")
	for _, id := range []string{`id="act-menu"`, `id="act-fetch"`, `id="act-write"`, `id="act-search"`, `id="tabs"`,
		`id="r-tab-message"`, `id="r-tab-security"`, `id="r-tab-source"`, `id="r-tab-markdown"`, `id="r-invite"`, `id="r-open-html"`,
		`id="r-show-images"`, `id="r-always"`, `id="dlg-search"`, `id="search-server"`, `id="dlg-settings"`,
		`id="set-tab-accounts"`, `id="set-tab-signatures"`, `id="set-tab-tags"`, `id="set-tab-filters"`, `id="set-tab-security"`,
		`id="set-tab-appearance"`, `id="theme-light"`, `id="theme-dark"`, `id="dlg-rule"`, `id="dlg-tag"`, `id="dlg-import"`,
		`id="w-sign"`, `id="w-encrypt"`, `id="dlg-source"`, `id="dlg-name"`} {
		if !strings.Contains(html, id) {
			t.Errorf("index.html has no %s", id)
		}
	}
	// the keys list is gone too: the window shows none (the owner, 2026-11-18)
	for _, gone := range []string{`id="act-accounts"`, `id="act-help"`, `id="r-show-html"`, `id="r-reply"`, `id="act-folder"`, `prefers-color-scheme`,
		`id="dlg-help"`, `Keyboard shortcuts`} {
		if strings.Contains(html, gone) || strings.Contains(readPage(t, "app.css"), gone) || strings.Contains(script, gone) {
			t.Errorf("the page still has %s, which the window does not", gone)
		}
	}
	for _, words := range []string{"Open in New Tab", "Reply All", "Mark as Unread", "Mute Thread", "Add sender to VIP", "Move to", "Print…", "Save As…",
		"Mark Folder Read", "New Folder…", "New Subfolder…", "Rename Folder…", "Move Folder To", "Top Level", "Delete Folder…", "Compact Folder",
		"Remove Account…", "Empty Trash", "Permanently delete ", "(demo store only)", "Trash emptied",
		"Vertical (3-pane)", "Classic (preview below)", "Table view", "Card view", "Compact", "Default density", "Relaxed", "Threaded",
		"Hide muted threads", "Notify on new mail", "VIP senders only", "Desktop notifications",
		"(no tags — add them in Settings)", "Tagged ", "Took off ", "The server found nothing more", "Searching the server for",
		"Remote images are not shown — loading them tells the sender you opened this.", "Images from ",
		"The rules acted on ", "Run Now", "Turn Off", "Turn On", "Make an OpenPGP key", "Save a backup…", "Import S/MIME…", "Copy public key",
		"Other people's keys", "Change passphrase…", "Leave the keys behind?", "Muted thread", "VIP: ", "Folder marked read",
		"Test failed: ", "What goes wrong", "Ports, then and now", "none answered:", "Its password is in secretvault.", "Downloaded ", "No new messages on "} {
		if !strings.Contains(script, words) && !strings.Contains(script, escapeNonASCII(words)) {
			t.Errorf("app.js has no %q", words)
		}
	}
	for _, call := range []string{".MarkFolderRead", ".CreateFolder", ".RenameFolder", ".MoveFolder", ".DeleteFolder", ".CompactFolder", ".MuteThread",
		".PutVIP", ".Source", ".SearchServer", ".AnswerInvite", ".PutTag", ".DeleteTag", ".PutIdentity", ".KeysView", ".UseKeys", ".KeyBackup",
		".ImportSMIME", ".ImportKeys", ".MakePGPKey", ".RemoveKey", ".AllowRemoteImages", ".PutNotifyPrefs", ".ImportScan", ".ImportMail",
		".SigningKeys", ".CheckDomain", ".ApplyRules", ".Delete("} {
		if !strings.Contains(script, call) {
			t.Errorf("app.js makes no %s call", call)
		}
	}
	for _, path := range []string{"/mail/security", "/mail/markdown", "/mail/open", "/mail/print", "/mail/eml", "/mail/invite", "/mail/rules", "/mail/rule", "/mail/educate"} {
		if !strings.Contains(script, path) {
			t.Errorf("app.js does not ask for %s", path)
		}
	}
}

// TestThePageHasTheWindowsKeysOnly: the page's keys are the window's
// (ui.go handleKey): its letters, Ctrl+S keeps a draft in Write and
// Ctrl+Enter sends; none of the page's own keys of round 1 (mutt's and
// aerc's: j, k, o, /, \, $, !, u, N, F, A, ?) is left in its key table.
func TestThePageHasTheWindowsKeysOnly(t *testing.T) {
	src := readSource(t)
	table := src[strings.Index(src, "const keys: Record<string, () => void> = {"):]
	table = table[:strings.Index(table, "};")]
	keys := regexp.MustCompile(`(?m)^\s*(?:"([^"]+)"|([A-Za-z]+)):`).FindAllStringSubmatch(table, -1)
	want := map[string]bool{"n": true, "p": true, "d": true, "t": true, "e": true, "r": true, "a": true, "f": true, "c": true, "m": true, "s": true, "j": true}
	for _, k := range keys {
		key := k[1] + k[2]
		if !want[key] {
			t.Errorf("the page's key table has %q, which is not the window's", key)
		}
		delete(want, key)
	}
	for k := range want {
		t.Errorf("the page's key table lacks the window's %q", k)
	}
	for _, needs := range []string{`ctrl && !e.shiftKey && key === "s"`, `ctrl && e.key === "Enter"`, `key === "u"`, `key === "p"`, `key === "f"`,
		`key === ","`, `e.key === "F10"`, `"ContextMenu"`, `e.shiftKey && key === "r"`, `key === "z"`, `e.key === "Delete" || e.key === "#"`} {
		if !strings.Contains(src, needs) {
			t.Errorf("main.ts has no %s", needs)
		}
	}
	if regexp.MustCompile(`e\.ctrlKey && e\.key\.toLowerCase\(\) === "p"\) \{\s*e\.preventDefault\(\);\s*void keepDraft`).MatchString(src) {
		t.Error("Ctrl+P still keeps a draft (the window's Ctrl+P prints)")
	}
}

func escapeNonASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 128 {
			b.WriteRune(r)
			continue
		}
		b.WriteString(`\u` + hex4(r))
	}
	return b.String()
}

func hex4(r rune) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[r>>12&15], digits[r>>8&15], digits[r>>4&15], digits[r&15]})
}
