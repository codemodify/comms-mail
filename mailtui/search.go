package mailtui

import (
	"fmt"
	"strings"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// Search (Ctrl+F, the title bar's Search): the window's dialog — the words,
// All folders, On the server too — and the server's hits merged into the
// list as they come (mailui/search.go, serversearch.go).

// serverSearch is On the server too: the hits for the scope and words
// last asked, merged into the list.
type serverSearch struct {
	on    bool
	key   string // the scope and words hits answers
	hits  []mailcore.Message
	asked string // the scope and words last sent
	gen   uint64
	timer *ui.Timer
}

// serverSearchDelay is how long the words settle before the server is
// asked, as the window's.
var serverSearchDelay = 700 * time.Millisecond

func (u *UI) openSearch() {
	if u.screen != u.main {
		return
	}
	field := widgets.NewInput("Subject, people or text")
	field.SetWidth(ui.Cells(50))
	field.SetText(u.filter.Query)
	field.SetName("search")
	all := widgets.NewCheckbox("All folders", u.searchAll, nil)
	server := widgets.NewCheckbox("On the server too", u.srv.on, nil)
	note := widgets.NewLabel("Finds words in mail not downloaded yet; the mail server is asked as well.")
	note.SetWrap(true)
	note.SetTone(widgets.ToneMuted)
	var dialog *widgets.Dialog
	apply := func() {
		dialog.Close()
		u.setSearch(field.Text(), all.Checked(), server.Checked())
	}
	field.OnSubmit(func(string) { apply() })
	clear := widgets.NewButton("Clear", func() {
		dialog.Close()
		u.setSearch("", false, server.Checked())
	})
	cancel := widgets.NewButton("Cancel", func() { dialog.Close() })
	search := widgets.NewButton("Search", apply)
	search.SetPrimary(true)
	dialog = widgets.ShowDialog(u.app, "Search", ui.Column(field, all, server, note), clear, cancel, search)
	field.Focus()
}

// setSearch narrows the list to query, in the folder or every folder,
// with the server asked too or not.
func (u *UI) setSearch(query string, all, server bool) {
	query = strings.TrimSpace(query)
	u.filter.Query = query
	u.searchAll = all && query != ""
	if server != u.srv.on {
		u.srv.on = server
		u.srv.asked, u.srv.key, u.srv.hits = "", "", nil
	}
	u.syncSearchBtn()
	u.picked = nil
	u.setCursor(0)
	u.reloadMessages()
	switch {
	case query == "":
		u.say("Search cleared")
	case u.searchAll:
		u.say("Searching all folders for “" + query + "”")
	default:
		u.say("Searching for “" + query + "”")
	}
	u.listFocus()
}

// syncSearchBtn shows the search on the title bar's Search.
func (u *UI) syncSearchBtn() {
	q := strings.TrimSpace(u.filter.Query)
	u.searchBtn.SetOn(q != "")
	switch {
	case q == "":
		u.searchBtn.SetTitle("Search")
	default:
		u.searchBtn.SetTitle("Search: “" + q + "”")
	}
}

func (u *UI) serverScope() (folder mailcore.FolderID, query, key string) {
	query = strings.TrimSpace(u.filter.Query)
	if !u.searchAll {
		folder = u.folder.ID
	}
	return folder, query, string(folder) + "\x00" + query
}

// maybeSearchServer asks the server once the words settle, when On the
// server too is on.
func (u *UI) maybeSearchServer() {
	folder, query, key := u.serverScope()
	if !u.srv.on || query == "" || mailcore.IsVirtual(folder) || key == u.srv.asked {
		return
	}
	u.srv.asked = key
	u.srv.gen++
	gen := u.srv.gen
	run := func() {
		if gen != u.srv.gen {
			return // a newer query took its place
		}
		u.say("Searching the server for “" + query + "”…")
		u.async(func() (any, error) { return u.cli.SearchServer(folder, query) }, func(v any, err error) {
			if gen != u.srv.gen {
				return
			}
			if err != nil {
				u.say("Server search: " + err.Error())
				return
			}
			u.srv.key, u.srv.hits = key, v.([]mailcore.Message)
			u.reloadMessages()
			switch u.srvAdded {
			case 0:
				u.say("The server found nothing more")
			case 1:
				u.say("The server found 1 more message")
			default:
				u.say(fmt.Sprintf("The server found %d more messages", u.srvAdded))
			}
		})
	}
	if u.srv.timer != nil {
		u.srv.timer.Stop()
	}
	u.srv.timer = u.app.After(serverSearchDelay, run)
}

// mergeServerHits adds the server's hits the list lacks.
func (u *UI) mergeServerHits(all []mailcore.Message) ([]mailcore.Message, int) {
	_, _, key := u.serverScope()
	if !u.srv.on || key != u.srv.key || len(u.srv.hits) == 0 {
		return all, 0
	}
	have := make(map[mailcore.MessageID]bool, len(all))
	for _, m := range all {
		have[m.ID] = true
	}
	pins := u.filter
	pins.Query = "" // the server matched the words
	added := 0
	for _, m := range u.srv.hits {
		if have[m.ID] || !pins.Match(m) {
			continue
		}
		have[m.ID] = true
		all = append(all, m)
		added++
	}
	return all, added
}
