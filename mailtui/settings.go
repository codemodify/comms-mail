package mailtui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/comms-mail/internal/mailwords"
	"github.com/codemodify/comms-mail/internal/secwords"
	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/terminal-ui"
	text "goframework.io/terminal-ui-text"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/owntheme"
)

// Settings (Ctrl+,, the Menu's Settings): the window's tabs — Accounts,
// Signatures, Tags, Filters, Security (Passwords, Keys, Remote images,
// Educate), Appearance (Light or Dark, the terminal's two looks) — then
// Close, over the config file's path. Each does what the window's does,
// through the same comms-maild calls.
type settings struct {
	u    *UI
	root *ui.Flex
	tabs *widgets.Tabs
}

func (u *UI) openSettings() {
	if u.screen != u.main {
		return
	}
	s := &settings{u: u}
	s.tabs = widgets.NewTabs()
	s.tabs.AddTab("Accounts", s.accountsTab())
	s.tabs.AddTab("Signatures", s.signaturesTab())
	s.tabs.AddTab("Tags", s.tagsTab())
	s.tabs.AddTab("Filters", s.filtersTab())
	sec, shown := s.securityTab()
	s.tabs.AddTab("Security", sec)
	s.tabs.AddTab("Appearance", s.appearanceTab())
	s.tabs.SetHeight(ui.Fill(1))
	s.tabs.SetName("settings-tabs")
	// the first tab's first control takes the focus; the tab bar is a
	// stop of its own (Shift+Tab), its Left and Right switch, as the
	// window's tab bar
	firsts := []string{"accounts", "signatures-from", "tags", "rules", "security-topics", "looks"}
	focusTab := func(i int) {
		if i >= 0 && i < len(firsts) {
			if w := u.app.Find(firsts[i]); w != nil {
				ui.NodeOf(w).Focus()
			}
		}
	}
	s.tabs.OnChange(func(i int) {
		if i == 4 {
			shown()
		}
	})
	closeBtn := widgets.NewButton("Close", func() {
		u.reloadAll()
		u.showIndex()
	})
	closeBtn.SetName("close-settings")
	path := widgets.NewLabel(mailcore.ConfigPath())
	path.SetTone(widgets.ToneMuted)
	path.SetWidth(ui.Fill(1))
	s.root = ui.Column(s.tabs, ui.Row(path, closeBtn))
	s.root.SetHeight(ui.Fill(1))
	s.root.SetName("settings")
	u.show(s.root)
	focusTab(0)
}

// buttons is a row of buttons, as the window's foldRow.
func buttons(bs ...*widgets.Button) *ui.Flex {
	row := ui.Row()
	for _, b := range bs {
		row.Add(b)
	}
	return row
}

func wrapped(text string) *widgets.Label {
	l := widgets.NewLabel(text)
	l.SetWrap(true)
	return l
}

// ------------------------------------------------------------- Accounts

func (s *settings) accountsTab() ui.Widget {
	u := s.u
	st, _ := u.cli.Status()
	accounts, _ := u.cli.Accounts()
	table := widgets.NewTable([]widgets.Column{
		{Title: "Name", Width: ui.Cells(20)}, {Title: "Address", Width: ui.Fill(1)},
		{Title: "Protocol", Width: ui.Cells(12)}, {Title: "ID", Width: ui.Cells(12)},
	}, len(accounts), func(row, col int) string {
		if row < 0 || row >= len(accounts) {
			return ""
		}
		a := accounts[row]
		switch col {
		case 1:
			return a.Address
		case 2:
			if l := mailcore.ProtocolLabel(a); l != "" {
				return l
			}
			if a.Transport == "" {
				return st.Backend
			}
			return a.Transport
		case 3:
			return a.ID
		}
		return a.Name
	})
	table.SetHeight(ui.Fill(1))
	table.SetName("accounts")
	refresh := func() {
		accounts, _ = u.cli.Accounts()
		table.SetCount(len(accounts))
		u.reloadAll()
	}
	u.afterAccounts = refresh
	pick := func(what string) (mailcore.Account, bool) {
		i := table.Selected()
		if i < 0 || i >= len(accounts) {
			u.warn(what, "Select an account first.")
			return mailcore.Account{}, false
		}
		return accounts[i], true
	}
	edit := func() {
		if a, ok := pick("Edit account"); ok {
			u.editAccount(a)
		}
	}
	table.OnActivate(func(int) { edit() })
	add := widgets.NewButton("Add", func() { u.accountForm(nil) })
	add.SetName("account-add")
	editBtn := widgets.NewButton("Edit", edit)
	remove := widgets.NewButton("Remove", func() {
		if a, ok := pick("Remove account"); ok {
			u.removeAccount(a)
		}
	})
	importBtn := widgets.NewButton("Import", u.startImport)
	return ui.Column(table, buttons(add, editBtn, remove, importBtn))
}

// ------------------------------------------------------------- Signatures

// signaturesTab is each From on the left and its signature on the right,
// saved as it is typed (a moment after the typing stops, and at once when
// another From is picked).
func (s *settings) signaturesTab() ui.Widget {
	u := s.u
	idents, _ := u.cli.Identities("")
	if len(idents) == 0 {
		return wrapped("Add an account first; each address you send from gets its own signature.")
	}
	cur := 0
	sig := text.NewTextArea("Signature (plain text)")
	sig.SetRows(6, 1000)
	sig.SetText(idents[0].Signature)
	sig.SetWidth(ui.Fill(1))
	sig.SetHeight(ui.Fill(1))
	sig.SetBorder(true, "")
	save := func(i int, text string) {
		if i < 0 || i >= len(idents) {
			return
		}
		next := idents[i]
		next.Signature = strings.TrimRight(text, "\n")
		if next.Signature == idents[i].Signature {
			return
		}
		idents[i].Signature = next.Signature
		u.async(func() (any, error) { return u.cli.PutIdentity(next) }, func(v any, err error) {
			if err != nil {
				u.warn("Signature", err.Error())
				return
			}
			idents[i] = v.(mailcore.Identity)
		})
	}
	var timer *ui.Timer
	sig.OnChange(func(string) {
		if timer != nil {
			timer.Stop()
		}
		i := cur
		timer = u.app.After(600*time.Millisecond, func() {
			if i == cur {
				save(cur, sig.Text())
			}
		})
	})
	list := widgets.NewList(len(idents), func(painter *ui.Painter, i int, style ui.Style) {
		if i >= 0 && i < len(idents) {
			painter.Text(1, 0, idents[i].DisplayFrom(), style)
		}
	})
	list.SetWidth(ui.Cells(36))
	list.SetBorder(true, "From")
	list.SetName("signatures-from")
	list.OnSelect(func(i int) {
		if i < 0 || i >= len(idents) || i == cur {
			return
		}
		save(cur, sig.Text())
		cur = i
		sig.SetText(idents[i].Signature)
	})
	return ui.Row(list, sig)
}

// ------------------------------------------------------------- Tags

func (s *settings) tagsTab() ui.Widget {
	u := s.u
	tags, _ := u.cli.Tags()
	table := widgets.NewTable([]widgets.Column{{Title: "Tag", Width: ui.Fill(1)}, {Title: "Color", Width: ui.Cells(10)}}, len(tags),
		func(row, col int) string {
			if row < 0 || row >= len(tags) {
				return ""
			}
			if col == 1 {
				return tags[row].Color
			}
			return tags[row].Name
		})
	table.SetHeight(ui.Fill(1))
	table.SetName("tags")
	refresh := func() {
		tags, _ = u.cli.Tags()
		table.SetCount(len(tags))
		u.reloadAll()
	}
	selected := func() (mailcore.Tag, bool) {
		i := table.Selected()
		if i < 0 || i >= len(tags) {
			u.warn("Tags", "Select a tag first.")
			return mailcore.Tag{}, false
		}
		return tags[i], true
	}
	put := func(t mailcore.Tag) {
		if _, err := u.cli.PutTag(t); err != nil {
			u.warn("Tags", err.Error())
			return
		}
		refresh()
	}
	add := widgets.NewButton("Add", func() { u.tagEditor(mailcore.Tag{Color: "#7f8c8d"}, false, put) })
	add.SetName("tag-add")
	edit := widgets.NewButton("Edit", func() {
		t, ok := selected()
		if !ok {
			return
		}
		locked := t.System || mailcore.IsSystemTag(t.Name)
		u.tagEditor(t, locked, func(next mailcore.Tag) {
			if locked {
				next.Name, next.System = t.Name, true
			} else if !strings.EqualFold(next.Name, t.Name) {
				next.Previous = t.Name
			}
			put(next)
		})
	})
	remove := widgets.NewButton("Remove", func() {
		t, ok := selected()
		if !ok {
			return
		}
		if t.System || mailcore.IsSystemTag(t.Name) {
			u.warn("Tags", t.Name+" is a system tag and cannot be removed.")
			return
		}
		widgets.Confirm(u.app, "Remove tag", "Remove "+t.Name+"?", []string{"Yes", "No"}, func(i int) {
			if i != 0 {
				return
			}
			if err := u.cli.DeleteTag(t.Name); err != nil {
				u.warn("Tags", err.Error())
				return
			}
			refresh()
		}, widgets.PrimaryButton(0), widgets.DefaultButton(1))
	})
	return ui.Column(table, buttons(add, edit, remove))
}

// tagEditor is Add tag / Edit tag: a name and a #rrggbb colour.
func (u *UI) tagEditor(initial mailcore.Tag, nameLocked bool, onSave func(mailcore.Tag)) {
	title := "Add tag"
	if strings.TrimSpace(initial.Name) != "" {
		title = "Edit tag"
	}
	form := widgets.NewForm()
	name := widgets.NewTextField("Name")
	name.SetText(initial.Name)
	color := widgets.NewTextField("#rrggbb")
	color.SetText(initial.Color)
	if nameLocked {
		form.AddField("name", "Name", widgets.NewReadOnlyField(initial.Name))
	} else {
		form.AddField("name", "Name", name)
	}
	form.AddField("color", "Color", color)
	hint := "Color is #rrggbb. Unread, Starred, and Attachment cannot be renamed or removed."
	if nameLocked {
		hint = initial.Name + " is a system tag. You can change its color."
	}
	form.AddText(hint)
	form.SetButtons("Save", "Cancel")
	var layer *ui.Layer
	form.OnSubmit(func(map[string]any) {
		t := mailcore.Tag{Name: strings.TrimSpace(name.Text()), Color: strings.TrimSpace(color.Text()), System: initial.System || nameLocked}
		if t.Name == "" {
			u.warn(title, "Name is required.")
			return
		}
		if t.Color == "" {
			t.Color = "#7f8c8d"
		}
		layer.Close()
		onSave(t)
	})
	form.OnCancel(func() { layer.Close() })
	layer = widgets.ShowForm(u.app, title, form)
	name.Focus()
}

// ------------------------------------------------------------- Filters

// moveTargets is every folder a rule can move mail to, with its words.
func (u *UI) moveTargets() ([]mailcore.Folder, []string) {
	var folders []mailcore.Folder
	var labels []string
	accts, _ := u.cli.Accounts()
	for _, a := range accts {
		fs, _ := u.cli.ListFolders(a.ID)
		for _, f := range fs {
			if f.Virtual || f.NoSelect {
				continue
			}
			folders = append(folders, f)
			labels = append(labels, a.Address+" · "+f.Name)
		}
	}
	return folders, labels
}

func (s *settings) filtersTab() ui.Widget {
	u := s.u
	rules, _ := u.cli.Rules()
	names := map[mailcore.FolderID]string{}
	folders, labels := u.moveTargets()
	for i, f := range folders {
		names[f.ID] = labels[i]
	}
	folderName := func(id mailcore.FolderID) string {
		if n := names[id]; n != "" {
			return n
		}
		return string(id)
	}
	table := widgets.NewTable([]widgets.Column{
		{Title: "Rule", Width: ui.Cells(24)}, {Title: "On", Width: ui.Cells(4)}, {Title: "What it does", Width: ui.Fill(1)},
	}, len(rules), func(row, col int) string {
		if row < 0 || row >= len(rules) {
			return ""
		}
		r := rules[row]
		switch col {
		case 1:
			if r.Enabled {
				return "yes"
			}
			return "no"
		case 2:
			return mailwords.RuleSummary(r, folderName)
		}
		return r.Name
	})
	table.SetHeight(ui.Fill(1))
	table.SetName("rules")
	var toggle, edit *widgets.Button
	selected := func() (mailcore.FilterRule, bool) {
		if i := table.Selected(); i >= 0 && i < len(rules) {
			return rules[i], true
		}
		return mailcore.FilterRule{}, false
	}
	sync := func() {
		r, ok := selected()
		toggle.SetTitle("Turn Off")
		if ok && !r.Enabled {
			toggle.SetTitle("Turn On")
		}
		edit.SetDisabled(!ok || !mailwords.EditableRule(r))
	}
	refresh := func() {
		rules, _ = u.cli.Rules()
		table.SetCount(len(rules))
		sync()
	}
	table.OnSelect(func(int) { sync() })
	add := widgets.NewButton("Add…", func() {
		u.ruleEditor(mailcore.FilterRule{Enabled: true, Conditions: []mailcore.RuleCondition{{Field: "inbox"}}}, refresh)
	})
	add.SetName("rule-add")
	edit = widgets.NewButton("Edit…", func() {
		if r, ok := selected(); ok {
			u.ruleEditor(r, refresh)
		}
	})
	toggle = widgets.NewButton("Turn Off", func() {
		r, ok := selected()
		if !ok {
			return
		}
		r.Enabled = !r.Enabled
		if _, err := u.cli.PutRule(r); err != nil {
			u.warn("Filters", err.Error())
			return
		}
		refresh()
	})
	del := widgets.NewButton("Delete", func() {
		r, ok := selected()
		if !ok {
			return
		}
		widgets.Confirm(u.app, "Delete rule", "Delete “"+r.Name+"”?", []string{"Yes", "No"}, func(i int) {
			if i != 0 {
				return
			}
			if err := u.cli.DeleteRule(r.ID); err != nil {
				u.warn("Filters", err.Error())
				return
			}
			refresh()
		}, widgets.PrimaryButton(0), widgets.DefaultButton(1))
	})
	run := widgets.NewButton("Run Now", func() {
		n := 0
		accts, _ := u.cli.Accounts()
		for _, acct := range accts {
			if inbox, ok := mailcore.SpecialFolderClient(u.cli, acct.ID, mailcore.FolderInbox); ok {
				c, err := u.cli.ApplyRules(inbox.ID)
				if err != nil {
					u.warn("Filters", err.Error())
					return
				}
				n += c
			}
		}
		u.warn("Filters", fmt.Sprintf("The rules acted on %d message(s) in your Inboxes.", n))
	})
	run.SetName("rule-run")
	sync()
	return ui.Column(table, buttons(add, edit, toggle, del, run))
}

// ruleEditor is New Rule / Edit Rule: a name, all or any of the tests, the
// actions, Only mail arriving in an Inbox, Stop, On.
func (u *UI) ruleEditor(r mailcore.FilterRule, onSave func()) {
	title := "New Rule"
	if r.ID != "" {
		title = "Edit Rule"
	}
	folders, flabels := u.moveTargets()
	var tags []string
	for _, t := range u.tags {
		if !mailcore.IsSystemTag(t.Name) {
			tags = append(tags, t.Name)
		}
	}
	tests, inboxOnly := mailwords.RuleTests(r)
	acts, stop := mailwords.RuleDos(r)
	if len(tests) == 0 {
		tests = []mailwords.RuleTest{{Field: "from", Op: "contains"}}
	}
	if len(acts) == 0 {
		acts = []mailwords.RuleDo{{Type: "move"}}
	}
	name := widgets.NewInput("Name (optional)")
	name.SetText(r.Name)
	name.SetWidth(ui.Fill(1))
	matchAny := r.Any
	match := newLateButton("")
	drawMatch := func() {
		if matchAny {
			match.SetTitle("any of these ▾")
		} else {
			match.SetTitle("all of these ▾")
		}
	}
	drawMatch()
	inbox := widgets.NewCheckbox("Only mail arriving in an Inbox", inboxOnly, nil)
	stopBox := widgets.NewCheckbox("Stop: no later rule runs on it", stop, nil)
	on := widgets.NewCheckbox("On", r.Enabled || r.ID == "", nil)
	conds := ui.Column()
	actions := ui.Column()
	type condRow struct {
		test          *mailwords.RuleTest
		value, header *widgets.Input
	}
	var condRows []*condRow
	type actRow struct{ do *mailwords.RuleDo }
	var actRows []*actRow
	var drawConds, drawActs func()
	menu := func(anchor ui.Widget, choices []mailwords.Choice, pick func(string)) {
		var items []widgets.MenuItem
		for _, c := range choices {
			c := c
			items = append(items, widgets.MenuItem{Title: c.Label, Run: func() { pick(c.Key) }})
		}
		widgets.ShowMenu(u.app, items, ui.Below(anchor))
	}
	drawConds = func() {
		conds.Clear()
		for i, cr := range condRows {
			i, cr := i, cr
			field := newLateButton(mailwords.LabelOf(mailwords.EditorFields, cr.test.Field) + " ▾")
			setPress(field, func() {
				menu(field, mailwords.EditorFields, func(k string) { cr.test.Field = k; drawConds() })
			})
			row := ui.Row(field)
			switch cr.test.Field {
			case "attachment", "unread":
			case "tag":
				row.Add(cr.value)
			default:
				if cr.test.Field == "header" {
					row.Add(cr.header)
				}
				op := widgets.NewButton(mailwords.LabelOf(mailwords.RuleOps, mailwords.OrDefault(cr.test.Op, "contains"))+" ▾", nil)
				setPress(op, func() {
					menu(op, mailwords.RuleOps, func(k string) { cr.test.Op = k; drawConds() })
				})
				row.Add(op)
				row.Add(cr.value)
			}
			remove := widgets.NewButton("×", func() {
				if len(condRows) <= 1 {
					return // a rule needs a test
				}
				condRows = append(condRows[:i:i], condRows[i+1:]...)
				drawConds()
			})
			row.Add(remove)
			conds.Add(row)
		}
	}
	drawActs = func() {
		actions.Clear()
		for i, ar := range actRows {
			i, ar := i, ar
			kind := newLateButton(mailwords.LabelOf(mailwords.EditorActions, ar.do.Type) + " ▾")
			setPress(kind, func() {
				menu(kind, mailwords.EditorActions, func(k string) { ar.do.Type = k; drawActs() })
			})
			row := ui.Row(kind)
			switch ar.do.Type {
			case "move":
				label := "(choose the folder)"
				for j, f := range folders {
					if f.ID == ar.do.Folder {
						label = flabels[j]
					}
				}
				if ar.do.Folder == "" && ar.do.Path != "" {
					label = "(on the server) " + ar.do.Path
				}
				target := newLateButton(label + " ▾")
				setPress(target, func() {
					var items []widgets.MenuItem
					for j, f := range folders {
						f := f
						items = append(items, widgets.MenuItem{Title: flabels[j], Run: func() { ar.do.Folder, ar.do.Path = f.ID, ""; drawActs() }})
					}
					widgets.ShowMenu(u.app, items, ui.Below(target))
				})
				row.Add(target)
			case "tag":
				label := ar.do.Tag
				if label == "" {
					label = "(choose the tag)"
				}
				target := newLateButton(label + " ▾")
				setPress(target, func() {
					var items []widgets.MenuItem
					for _, t := range tags {
						t := t
						items = append(items, widgets.MenuItem{Title: t, Run: func() { ar.do.Tag = t; drawActs() }})
					}
					widgets.ShowMenu(u.app, items, ui.Below(target))
				})
				row.Add(target)
			}
			row.Add(widgets.NewButton("×", func() {
				if len(actRows) <= 1 {
					return // a rule needs an action
				}
				actRows = append(actRows[:i:i], actRows[i+1:]...)
				drawActs()
			}))
			actions.Add(row)
		}
	}
	addCond := func(t mailwords.RuleTest) {
		t2 := t
		value := widgets.NewInput("text")
		value.SetText(t.Value)
		value.SetWidth(ui.Fill(1))
		header := widgets.NewInput("List-Id")
		header.SetText(t.Header)
		header.SetWidth(ui.Cells(16))
		condRows = append(condRows, &condRow{test: &t2, value: value, header: header})
	}
	for _, t := range tests {
		addCond(t)
	}
	for _, a := range acts {
		a := a
		actRows = append(actRows, &actRow{do: &a})
	}
	drawConds()
	drawActs()
	setPress(match, func() { matchAny = !matchAny; drawMatch() })
	addTest := widgets.NewButton("Add a test", func() {
		addCond(mailwords.RuleTest{Field: "subject", Op: "contains"})
		drawConds()
	})
	addAction := widgets.NewButton("Add an action", func() {
		actRows = append(actRows, &actRow{do: &mailwords.RuleDo{Type: "tag"}})
		drawActs()
	})
	body := ui.Column(widgets.NewLabel("Name"), name, ui.Row(widgets.NewLabel("When a message matches "), match), conds, buttons(addTest),
		widgets.NewLabel("Then"), actions, buttons(addAction), inbox, stopBox, on)
	for _, c := range r.Conditions {
		if strings.EqualFold(c.Field, "account") {
			body.Add(wrapped("Only for account " + c.Value + " (as it was imported)."))
			break
		}
	}
	scroll := widgets.NewScrollView(body)
	scroll.SetWidth(ui.Cells(90))
	scroll.SetHeight(ui.Cells(22))
	var dialog *widgets.Dialog
	save := widgets.NewButton("Save", func() {
		var ts []mailwords.RuleTest
		for _, cr := range condRows {
			t := *cr.test
			t.Value, t.Header = cr.value.Text(), cr.header.Text()
			ts = append(ts, t)
		}
		var ds []mailwords.RuleDo
		for _, ar := range actRows {
			ds = append(ds, *ar.do)
		}
		rule, err := mailwords.BuildRule(r, name.Text(), matchAny, inbox.Checked(), stopBox.Checked(), on.Checked(), ts, ds)
		if err == nil {
			_, err = u.cli.PutRule(rule)
		}
		if err != nil {
			u.warn(title, err.Error())
			return
		}
		dialog.Close()
		onSave()
	})
	save.SetPrimary(true)
	cancel := widgets.NewButton("Cancel", func() { dialog.Close() })
	dialog = widgets.ShowDialog(u.app, title, scroll, cancel, save)
	name.Focus()
}

// ------------------------------------------------------------- Security

// securityTab is the window's Security tab: its topics on the left —
// Passwords, Keys, Remote images, Educate — and the one picked on the
// right; shown asks the page on show again.
func (s *settings) securityTab() (ui.Widget, func()) {
	u := s.u
	type topic struct {
		name  string
		page  ui.Widget
		shown func()
	}
	var topics []topic
	if st, err := u.cli.SecretsStatus(); err == nil && st.Supported {
		page, refresh := u.passwordsPage()
		topics = append(topics, topic{"Passwords", page, refresh})
	}
	keys, refreshKeys := u.keysPage()
	topics = append(topics, topic{"Keys", keys, refreshKeys}, topic{"Remote images", u.remoteImagesPage(), nil}, topic{"Educate", educatePage(), nil})
	pages := ui.Column()
	pages.SetWidth(ui.Fill(1))
	pages.SetHeight(ui.Fill(1))
	cur := -1
	show := func(i int) {
		if i == cur || i < 0 || i >= len(topics) {
			return
		}
		cur = i
		pages.Clear()
		pages.Add(topics[i].page)
		if topics[i].shown != nil {
			topics[i].shown()
		}
	}
	list := widgets.NewList(len(topics), func(painter *ui.Painter, i int, style ui.Style) {
		if i >= 0 && i < len(topics) {
			painter.Text(1, 0, topics[i].name, style)
		}
	})
	list.SetWidth(ui.Cells(18))
	list.SetName("security-topics")
	list.OnSelect(show)
	show(0)
	shown := func() {
		if cur >= 0 && topics[cur].shown != nil {
			topics[cur].shown()
		}
	}
	return ui.Row(list, pages), shown
}

// storeOption is one place secrets can be kept, as the window's chooser
// says it.
type storeOption struct{ kind, title, what, path, problem string }

func storeOptions(st mailcore.SecretsStatus) []storeOption {
	opts := []storeOption{
		{mailcore.StoreKeyring, "System Keyring", st.KeyringBackend, "", ""},
		{mailcore.StoreSecretVault, "Secret Vault", "", "", ""},
		{mailcore.StoreEncrypted, "Encrypted file", "Argon2id hashing + AES-256-GCM encryption", st.EncryptedFile, ""},
		{mailcore.StorePlain, "Plain file", "open to anyone", st.PlainFile, ""},
	}
	if !st.KeyringAvailable {
		opts[0].problem = orText(st.KeyringProblem, "not here")
	}
	if !st.SecretVaultAvailable {
		opts[1].problem = orText(st.SecretVaultProblem, "not running")
	}
	return opts
}

func orText(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// storeChooser is the choice of where secrets are kept (the passwords',
// or a format's keys), the place in use marked, a vault for Secret Vault,
// the passphrase fields for an encrypted file moved to, and Apply.
func (u *UI) storeChooser(st mailcore.SecretsStatus, store, vault string, extra []ui.Widget, use func(kind, passphrase, vault string) error, done func()) ui.Widget {
	opts := storeOptions(st)
	var titles []string
	selected := 0
	for i, o := range opts {
		t := o.title
		if o.what != "" {
			t += " (" + o.what + ")"
		}
		if o.kind == store {
			t += "  ✓ in use"
			selected = i
		}
		if o.problem != "" {
			t += " — Not available: " + o.problem
		}
		titles = append(titles, t)
	}
	radios := widgets.NewRadioGroup(titles, selected, nil)
	radios.SetName("stores")
	vaultName := widgets.NewInput("Vault name (empty: its default)")
	vaultName.SetText(vault)
	vaultName.SetWidth(ui.Cells(40))
	first := widgets.NewPasswordField("Passphrase (at least 8 characters)")
	again := widgets.NewPasswordField("Type it again")
	apply := newLateButton("Apply")
	setPress(apply, func() {
		o := opts[radios.Selected()]
		v := ""
		if o.kind == mailcore.StoreSecretVault {
			v = strings.TrimSpace(vaultName.Text())
		}
		if o.kind == store && v == vault {
			return
		}
		if o.problem != "" {
			u.warn("Passwords", "Not available: "+o.problem)
			return
		}
		p := ""
		if o.kind == mailcore.StoreEncrypted && !st.EncryptedOpen {
			p = first.Text()
			switch {
			case len([]rune(p)) < mailcore.MinPassphrase && len(st.EncryptedUsers) == 0:
				u.warn("Passphrase", "Choose a passphrase of at least 8 characters.")
				return
			case p != again.Text() && len(st.EncryptedUsers) == 0:
				u.warn("Passphrase", "The two passphrases are not the same.")
				return
			}
		}
		first.SetText("")
		again.SetText("")
		u.async(func() (any, error) { return nil, use(o.kind, p, v) }, func(_ any, err error) {
			if err != nil {
				u.warn("Passwords", err.Error())
			}
			done()
		})
	})
	col := ui.Column(radios, ui.Row(widgets.NewLabel("Secret Vault's vault: "), vaultName))
	for _, o := range opts {
		if o.path != "" {
			col.Add(widgets.NewLabel(o.title + ": " + o.path))
		}
	}
	col.Add(widgets.NewLabel("Moving to the encrypted file:"))
	col.Add(first)
	col.Add(again)
	for _, w := range extra {
		col.Add(w)
	}
	col.Add(buttons(apply))
	return col
}

// passwordsPage is Settings › Security › Passwords: where the saved
// passwords and sign-ins are kept, and Apply, which moves them all.
func (u *UI) passwordsPage() (ui.Widget, func()) {
	page := ui.Column()
	page.SetHeight(ui.Fill(1))
	var refresh func()
	refresh = func() {
		st, err := u.cli.SecretsStatus()
		page.Clear()
		if err != nil {
			page.Add(wrapped("Could not ask comms-maild: " + err.Error()))
			return
		}
		var extra []ui.Widget
		if st.Store != "" && !st.Ready {
			text := "Locked now."
			if !st.Locked {
				text = "It cannot be read now: " + st.Problem
			}
			unlock := "Unlock…"
			if st.Store == mailcore.StoreSecretVault {
				unlock = "Unlock secretvault…"
			}
			extra = append(extra, wrapped(text), buttons(widgets.NewButton(unlock, func() { u.unlockSecrets(refresh) })))
		}
		if st.Store == mailcore.StoreEncrypted {
			extra = append(extra, buttons(widgets.NewButton("Change passphrase…", func() { u.changePassphrase(refresh) })))
		}
		page.Add(wrapped("Choose where comms-mail keeps your passwords and sign-ins. They all move there, and the copies where they are now are removed."))
		page.Add(u.storeChooser(st, st.Store, st.SecretVault, extra, func(kind, p, vault string) error {
			return u.cli.UseStoreIn(kind, p, vault)
		}, refresh))
	}
	refresh()
	return widgets.NewScrollView(page), refresh
}

// changePassphrase locks the encrypted file with a new passphrase.
func (u *UI) changePassphrase(done func()) {
	form := widgets.NewForm()
	current := widgets.NewPasswordField("")
	first := widgets.NewPasswordField("")
	again := widgets.NewPasswordField("")
	form.AddText("Everything the encrypted file keeps is locked again with the new passphrase; the old one stops working.")
	form.AddField("current", "Current passphrase", current).Required()
	form.AddField("first", "New passphrase (at least 8 characters)", first).Required()
	form.AddField("again", "Type the new one again", again).Required()
	form.OnValidate(func(map[string]any) error {
		if len([]rune(first.Text())) < mailcore.MinPassphrase {
			return widgets.FieldError("first", fmt.Errorf("at least 8 characters"))
		}
		if first.Text() != again.Text() {
			return widgets.FieldError("again", fmt.Errorf("not the same"))
		}
		return nil
	})
	form.SetButtons("Change", "Cancel")
	var layer *ui.Layer
	form.OnSubmit(func(map[string]any) {
		old, next := current.Text(), first.Text()
		layer.Close()
		u.async(func() (any, error) { return nil, u.cli.ChangePassphrase(old, next) }, func(_ any, err error) {
			if err != nil {
				u.warn("Change passphrase", err.Error())
			}
			done()
		})
	})
	form.OnCancel(func() { layer.Close() })
	layer = widgets.ShowForm(u.app, "Change passphrase", form)
	current.Focus()
}

// keysPage is Settings › Security › Keys: OpenPGP and S/MIME, one at a
// time — where its keys are, your keys for each address, and, with
// comms-mail's own, other people's keys.
func (u *UI) keysPage() (ui.Widget, func()) {
	formats := []string{mailcore.FormatOpenPGP, mailcore.FormatSMIME}
	cur := 0
	body := ui.Column()
	var refresh func()
	pick := widgets.NewRadioGroup([]string{"OpenPGP", "S/MIME"}, 0, func(i int) {
		cur = i
		refresh()
	})
	refresh = func() {
		format := formats[cur]
		name := map[string]string{mailcore.FormatOpenPGP: "OpenPGP", mailcore.FormatSMIME: "S/MIME"}[format]
		st, err := u.cli.SecretsStatus()
		var v mailcore.KeysView
		if err == nil {
			v, err = u.cli.KeysView(format)
		}
		body.Clear()
		if err != nil {
			body.Add(wrapped("Could not ask comms-maild: " + err.Error()))
			return
		}
		own := v.Place.Engine == mailcore.EngineOwn
		work := func(what string, do func() error) {
			u.async(func() (any, error) { return nil, do() }, func(_ any, err error) {
				if err != nil {
					u.warn(what, err.Error())
				}
				refresh()
			})
		}
		if st.Supported {
			place := v.Place
			kst := st
			kst.EncryptedOpen = st.EncryptedOpen
			var extra []ui.Widget
			if place.Locked || place.Problem != "" {
				text := "Locked now."
				if !place.Locked {
					text = "It cannot be read now: " + place.Problem
				}
				label := "Unlock…"
				if place.Store == mailcore.StoreSecretVault {
					label = "Unlock secretvault…"
				}
				extra = append(extra, wrapped(text), buttons(widgets.NewButton(label, func() { u.unlockKeys(format, place.Store, refresh) })))
			}
			if place.Store == mailcore.StoreEncrypted {
				extra = append(extra, buttons(widgets.NewButton("Change passphrase…", func() { u.changePassphrase(refresh) })))
			}
			kst.PlainFile = st.KeysFile
			body.Add(u.storeChooser(kst, place.Store, place.Vault, extra, func(kind, p, vault string) error {
				return u.cli.UseKeys(format, kind, vault, []byte(p))
			}, refresh))
		}
		body.Add(widgets.NewLabel("Your keys"))
		switch {
		case v.Locked:
			body.Add(wrapped("secretvault is locked, so your keys cannot be shown."))
			body.Add(buttons(widgets.NewButton("Unlock secretvault…", func() { work("secretvault", func() error { return u.cli.UnlockKeys(format, nil) }) })))
		case !v.Available || v.Why != "":
			body.Add(wrapped(v.Why))
		case len(v.Addresses) == 0:
			body.Add(wrapped("Add an account first: keys are made for the addresses you send from."))
		default:
			for _, ak := range v.Addresses {
				ak := ak
				body.Add(widgets.NewLabel(ak.Address))
				var bs []*widgets.Button
				if format == mailcore.FormatOpenPGP {
					if key := ak.PGP; key != nil {
						t := "OpenPGP key " + secwords.GroupFingerprint(key.Fingerprint)
						if !key.Created.IsZero() {
							t += ", made " + key.Created.Format("2 Jan 2006")
						}
						if !key.Expires.IsZero() {
							t += ", until " + key.Expires.Format("2 Jan 2006")
						}
						body.Add(wrapped("⚷ " + t))
						if key.PublicKey != "" {
							var cp *widgets.Button
							cp = widgets.NewButton("Copy public key", func() {
								u.app.Clipboard().Copy(key.PublicKey)
								cp.SetTitle("Copied")
							})
							bs = append(bs, cp)
						}
						if own {
							fp := key.Fingerprint
							bs = append(bs, widgets.NewButton("Save a backup…", func() { u.keyBackup(format, fp) }),
								widgets.NewButton("Remove…", func() {
									u.removeKey(format, fp, "your OpenPGP key "+secwords.GroupFingerprint(fp), refresh)
								}))
						}
					} else {
						body.Add(widgets.NewLabel("· No OpenPGP key"))
						bs = append(bs, widgets.NewButton("Make an OpenPGP key", func() {
							work(name, func() error { _, err := u.cli.MakePGPKey(ak.Address); return err })
						}))
					}
				} else {
					for _, c := range ak.SMIME {
						c := c
						t := "S/MIME certificate from " + secwords.CertName(c.Issuer)
						if !c.NotAfter.IsZero() {
							t += ", valid until " + c.NotAfter.Format("2 Jan 2006")
						}
						body.Add(wrapped("⚷ " + t))
						for _, w := range c.Warnings {
							body.Add(wrapped("! " + w))
						}
						if own {
							bs = append(bs, widgets.NewButton("Save a backup…", func() { u.keyBackup(format, c.SHA256) }),
								widgets.NewButton("Remove…", func() {
									u.removeKey(format, c.SHA256, "your S/MIME certificate from "+secwords.CertName(c.Issuer), refresh)
								}))
						}
					}
					if len(ak.SMIME) == 0 {
						body.Add(widgets.NewLabel("· No S/MIME certificate"))
					}
				}
				if len(bs) > 0 {
					body.Add(buttons(bs...))
				}
			}
			if format == mailcore.FormatSMIME {
				body.Add(buttons(widgets.NewButton("Import S/MIME…", func() { u.importP12(refresh) })))
			} else if own {
				body.Add(buttons(widgets.NewButton("Import a key…", func() { u.importKeyFile(format, name, refresh) })))
			}
		}
		if own {
			body.Add(widgets.NewLabel("Other people's keys"))
			type row struct{ addr, name, how, seen, id string }
			var rows []row
			for _, c := range v.Contacts {
				how := map[string]string{"autocrypt": "Autocrypt", "attached": "attached", "signed": "signed mail", "imported": "imported by you"}[c.Source]
				for _, a := range c.Addresses {
					rows = append(rows, row{a, c.Name, how, c.LastSeen.Format("2 Jan 2006"), c.ID})
				}
			}
			if len(rows) == 0 {
				body.Add(wrapped("None yet. Keys come with signed mail and Autocrypt headers, or bring them in from a file."))
			}
			table := widgets.NewTable([]widgets.Column{
				{Title: "Address", Width: ui.Fill(1)}, {Title: "Name", Width: ui.Cells(16)}, {Title: "Came", Width: ui.Cells(14)}, {Title: "Last seen", Width: ui.Cells(12)},
			}, len(rows), func(r, c int) string {
				if r < 0 || r >= len(rows) {
					return ""
				}
				return [4]string{rows[r].addr, rows[r].name, rows[r].how, rows[r].seen}[c]
			})
			table.SetHeight(ui.Cells(min(len(rows), 6) + 1))
			table.SetHidden(len(rows) == 0)
			body.Add(table)
			remove := widgets.NewButton("Remove", func() {
				if i := table.Selected(); i >= 0 && i < len(rows) {
					id := rows[i].id
					work(name, func() error { return u.cli.RemoveKey(format, id, false) })
				}
			})
			remove.SetDisabled(len(rows) == 0)
			body.Add(buttons(widgets.NewButton("Import…", func() { u.importKeyFile(format, name, refresh) }), remove))
		}
	}
	refresh()
	return widgets.NewScrollView(ui.Column(pick, body)), refresh
}

// unlockKeys opens where comms-mail keeps a format's keys.
func (u *UI) unlockKeys(format, store string, done func()) {
	if store == mailcore.StoreEncrypted {
		u.askPassphrase("Unlock your keys", false, func(p string) {
			u.async(func() (any, error) { return nil, u.cli.UnlockKeys(format, []byte(p)) }, func(_ any, err error) {
				if err != nil {
					u.warn("Your keys", "They stayed locked: "+err.Error())
				}
				done()
			})
		})
		return
	}
	u.async(func() (any, error) { return nil, u.cli.UnlockKeys(format, nil) }, func(_ any, err error) {
		if err != nil {
			u.warn("Your keys", "It stayed locked: "+err.Error())
		}
		done()
	})
}

// keyBackup saves your key, private half and all, locked with a
// passphrase chosen now, where the save dialog says (saveBackup).
func (u *UI) keyBackup(format, id string) {
	u.askPassphrase("Save a backup", true, func(p string) {
		pass := []byte(p)
		u.async(func() (any, error) {
			defer clear(pass)
			data, name, err := u.cli.KeyBackup(format, id, pass)
			return [2]any{data, name}, err
		}, func(v any, err error) {
			if err != nil {
				u.warn("Save a backup", err.Error())
				return
			}
			r := v.([2]any)
			u.saveBackup(r[0].([]byte), r[1].(string))
		})
	})
}

// saveBackup asks where to save the backup data named name, as the
// window's: the save dialog, the home folder first, the name under the
// list (a question before a file there is replaced, the picker's own);
// written there (0600), data cleared after, or when cancelled.
func (u *UI) saveBackup(data []byte, name string) {
	home, _ := os.UserHomeDir()
	picker := widgets.NewFilePicker(os.DirFS("/"), strings.TrimPrefix(filepath.ToSlash(home), "/"), widgets.ChooseSave)
	picker.SetFileName(name)
	widgets.ShowFilePicker(u.app, "Save the backup", picker, func(paths []string) {
		defer clear(data)
		if len(paths) != 1 {
			return
		}
		path := "/" + strings.TrimPrefix(paths[0], "/")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			u.warn("Save a backup", err.Error())
			return
		}
		u.say("Saved " + path)
	})
}

// removeKey forgets one of your keys, once asked.
func (u *UI) removeKey(format, id, what string, done func()) {
	widgets.Confirm(u.app, "Remove "+what+"?", "Its private half is deleted. Mail encrypted to it can no longer be opened, unless you have a backup.",
		[]string{"Yes", "No"}, func(i int) {
			if i != 0 {
				return
			}
			u.async(func() (any, error) { return nil, u.cli.RemoveKey(format, id, true) }, func(_ any, err error) {
				if err != nil {
					u.warn("Remove", err.Error())
				}
				done()
			})
		}, widgets.PrimaryButton(0), widgets.DefaultButton(1))
}

// chooseFile asks for a file, from the home folder.
func (u *UI) chooseFile(title string, done func(path string)) {
	home, _ := os.UserHomeDir()
	picker := widgets.NewFilePicker(os.DirFS("/"), strings.TrimPrefix(filepath.ToSlash(home), "/"), widgets.ChooseFile)
	widgets.ShowFilePicker(u.app, title, picker, func(paths []string) {
		if len(paths) == 1 {
			done("/" + strings.TrimPrefix(paths[0], "/"))
		}
	})
}

// importP12 brings in a certificate and its key from a .p12 or .pfx file.
func (u *UI) importP12(done func()) {
	u.chooseFile("Choose your certificate (.p12, .pfx)", func(path string) {
		data, err := os.ReadFile(path)
		if err != nil {
			u.warn("Import S/MIME", err.Error())
			return
		}
		u.askPassphrase("Import S/MIME: the password that opens "+filepath.Base(path), false, func(p string) {
			pw := []byte(p)
			u.async(func() (any, error) {
				defer clear(data)
				defer clear(pw)
				_, err := u.cli.ImportSMIME(data, pw)
				return nil, err
			}, func(_ any, err error) {
				if err != nil {
					u.warn("Import S/MIME", err.Error())
				}
				done()
			})
		})
	})
}

// importKeyFile brings in keys from a file, asking for the passphrase that
// opens them when they need one.
func (u *UI) importKeyFile(format, name string, done func()) {
	u.chooseFile("Choose a file of "+name+" keys", func(path string) {
		data, err := os.ReadFile(path)
		if err != nil {
			u.warn("Import", err.Error())
			return
		}
		var try func(pass []byte)
		try = func(pass []byte) {
			u.async(func() (any, error) { return u.cli.ImportKeys(format, data, pass) }, func(v any, err error) {
				if err != nil && strings.Contains(err.Error(), mailcore.ErrPassphraseNeeded.Error()) {
					u.askPassphrase("Import: the key in "+filepath.Base(path)+" is locked with a passphrase", false, func(p string) { try([]byte(p)) })
					return
				}
				clear(data)
				if err != nil {
					u.warn("Import", err.Error())
				} else if n, _ := v.(int); n == 0 {
					u.warn("Import", "There was nothing in "+filepath.Base(path)+" to bring in.")
				}
				done()
			})
		}
		try(nil)
	})
}

// remoteImagesPage lists the senders whose remote images load without
// asking, and takes them back.
func (u *UI) remoteImagesPage() ui.Widget {
	senders, _ := u.cli.RemoteImageSenders()
	list := widgets.NewList(len(senders), func(painter *ui.Painter, i int, style ui.Style) {
		if i >= 0 && i < len(senders) {
			painter.Text(1, 0, senders[i], style)
		}
	})
	list.SetHeight(ui.Fill(1))
	list.SetBorder(true, "Sender")
	remove := newLateButton("Remove")
	setPress(remove, func() {
		i := list.Selected()
		if i < 0 || i >= len(senders) {
			return
		}
		if err := u.cli.AllowRemoteImages(senders[i], false); err != nil {
			u.warn("Remote images", err.Error())
			return
		}
		senders, _ = u.cli.RemoteImageSenders()
		list.SetCount(len(senders))
		remove.SetDisabled(len(senders) == 0)
	})
	remove.SetDisabled(len(senders) == 0)
	return ui.Column(wrapped("Images on the web are not loaded unless you ask: loading one tells the sender you opened the message, and from where. These senders' images load without asking (Always, in the reading pane). Remove one to be asked again."),
		list, buttons(remove))
}

// ------------------------------------------------------------- Appearance

// appearanceTab is the terminal's two looks, Light (the default) and Dark
// (the owner, 2026-11-18): the window's theme list is the window's.
func (s *settings) appearanceTab() ui.Widget {
	u := s.u
	// terminal-ui-widgets/owntheme's page (goframework R301), the pick kept
	// with the rest in comms-mail-tui.json, the words as before
	page := owntheme.New(u.app, "", "comms-mail-tui")
	page.Note().SetHidden(true)
	page.Use(u.prefs.themeName())
	page.OnChange(func(name string) {
		u.prefs.Dark = name == owntheme.Dark
		u.savePrefs()
	})
	page.Themes().SetName("looks")
	return ui.Column(widgets.NewLabel("The look of comms-mail-tui:"), page)
}

// presses are the buttons' presses set after the button is made (a
// button whose press names it).
var presses = map[*widgets.Button]func(){}

func newLateButton(title string) *widgets.Button {
	var b *widgets.Button
	b = widgets.NewButton(title, func() {
		if f := presses[b]; f != nil {
			f()
		}
	})
	return b
}

func setPress(b *widgets.Button, f func()) { presses[b] = f }
