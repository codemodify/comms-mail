package mailtui

import (
	"fmt"
	"strings"

	"github.com/codemodify/comms-mail/internal/mailwords"
	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// Import (Settings › Accounts › Import): what each other mail program of
// yours offers — its accounts, its mail kept on disk, its contacts, its
// filters — each behind its own tick, a folder or mailbox file of your own
// added, then Import, as the window's.

type importSection struct {
	src       mailcore.ImportSource
	accounts  []mailcore.ImportedAccount
	acctBoxes []*widgets.Checkbox
	mail      *widgets.Checkbox
	contacts  *widgets.Checkbox
	filters   *widgets.Checkbox
}

func (u *UI) startImport() {
	have := map[string]bool{}
	for _, a := range u.accounts {
		have[strings.ToLower(a.Address)] = true
	}
	u.async(func() (any, error) { return u.cli.ImportScan() }, func(v any, err error) {
		if err != nil {
			u.warn("Import", err.Error())
			return
		}
		u.importDialog(v.([]mailcore.ImportSource), have)
	})
}

func (u *UI) importDialog(sources []mailcore.ImportSource, have map[string]bool) {
	list := ui.Column(widgets.NewLabel("Import from other mail clients"),
		wrapped("Pick what to bring in from each client. Passwords are never imported — set one for each account (or sign in) afterward. Mail kept on an IMAP server is not listed: it syncs down once its account is added."))
	none := wrapped("No other mail client was found. Add a folder or mailbox file below — an mbox, a maildir, an MH folder, or .eml / .emlx files.")
	none.SetHidden(len(sources) > 0)
	list.Add(none)
	var sections []*importSection
	add := func(src mailcore.ImportSource) {
		none.SetHidden(true)
		sec := &importSection{src: src}
		for _, a := range src.Accounts {
			if !have[strings.ToLower(a.Account.Address)] {
				sec.accounts = append(sec.accounts, a)
			}
		}
		list.Add(widgets.NewLabel("— " + src.Source))
		if src.Note != "" {
			list.Add(wrapped(src.Note))
		}
		switch {
		case len(sec.accounts) > 0:
			var cfg *widgets.Checkbox
			cfg = widgets.NewCheckbox(fmt.Sprintf("Config — %d account(s): servers, identities, signatures", len(sec.accounts)), true, func(on bool) {
				for _, b := range sec.acctBoxes {
					b.SetChecked(on)
				}
			})
			list.Add(cfg)
			for _, a := range sec.accounts {
				b := widgets.NewCheckbox(mailwords.AccountLine(a.Account), true, nil)
				b.SetPadding(ui.Edges{Left: 3})
				sec.acctBoxes = append(sec.acctBoxes, b)
				list.Add(b)
			}
		case len(src.Accounts) > 0:
			list.Add(widgets.NewLabel("   Config — every account here is already set up."))
		}
		if len(src.Mail) > 0 {
			sec.mail = widgets.NewCheckbox(fmt.Sprintf("Emails — %d folder(s) kept on disk", len(src.Mail)), true, nil)
			list.Add(sec.mail)
			stores := widgets.NewLabel(mailwords.StoreList(src.Mail, 8))
			stores.SetPadding(ui.Edges{Left: 3})
			list.Add(stores)
		}
		if len(src.Contacts) > 0 {
			sec.contacts = widgets.NewCheckbox(fmt.Sprintf("Contacts — %d people from its address book", len(src.Contacts)), true, nil)
			list.Add(sec.contacts)
		}
		if n := mailwords.FilterCount(src.Filters); n > 0 {
			sec.filters = widgets.NewCheckbox(fmt.Sprintf("Filters — %d, as rules (the Filters tab in Settings)", n), true, nil)
			list.Add(sec.filters)
		}
		sections = append(sections, sec)
	}
	for _, src := range sources {
		add(src)
	}
	status := widgets.NewLabel("")
	addFrom := func(title string, folder bool) {
		pick := u.chooseFile
		if folder {
			pick = u.chooseFolder
		}
		pick(title, func(path string) {
			status.SetText("Looking for mail in " + path + "…")
			u.async(func() (any, error) { return u.cli.ImportScanPath(path) }, func(v any, err error) {
				status.SetText("")
				if err != nil {
					u.warn("Import", err.Error())
					return
				}
				src := v.(mailcore.ImportSource)
				if len(src.Mail) == 0 && src.Note != "" {
					u.warn("Import", src.Note)
					return
				}
				add(src)
			})
		})
	}
	addFolder := widgets.NewButton("Add a folder…", func() { addFrom("Choose a mail folder", true) })
	addFile := widgets.NewButton("Add a mailbox file…", func() { addFrom("Choose a mailbox file", false) })
	scroll := widgets.NewScrollView(list)
	scroll.SetWidth(ui.Cells(84))
	scroll.SetHeight(ui.Cells(20))
	var dialog *widgets.Dialog
	var imp *widgets.Button
	imp = widgets.NewButton("Import", func() {
		var accounts []mailcore.AccountConfig
		var stores []mailcore.LocalMailStore
		var people []mailcore.Contact
		var filters []mailcore.FilterSet
		seen := map[string]bool{}
		for _, sec := range sections {
			for i, b := range sec.acctBoxes {
				acc := sec.accounts[i].Account
				key := strings.ToLower(acc.Address)
				if b.Checked() && !seen[key] {
					seen[key] = true
					accounts = append(accounts, acc)
				}
			}
			if sec.mail != nil && sec.mail.Checked() {
				stores = append(stores, sec.src.Mail...)
			}
			if sec.contacts != nil && sec.contacts.Checked() {
				people = append(people, sec.src.Contacts...)
			}
			if sec.filters != nil && sec.filters.Checked() {
				filters = append(filters, sec.src.Filters...)
			}
		}
		if len(accounts) == 0 && len(stores) == 0 && len(people) == 0 && len(filters) == 0 {
			u.warn("Import", "Nothing is ticked.")
			return
		}
		imp.SetDisabled(true)
		status.SetText("Importing…")
		u.async(func() (any, error) {
			var r mailwords.ImportOutcome
			for _, acc := range accounts {
				if _, err := u.cli.PutAccount(acc); err != nil {
					r.Errs = append(r.Errs, acc.Address+": "+err.Error())
					continue
				}
				r.Accounts++
			}
			if len(stores) > 0 {
				r.DidMail = true
				r.Mail, r.MailErr = u.cli.ImportMail(stores)
			}
			if len(people) > 0 {
				if n, err := u.cli.ImportContacts(people); err != nil {
					r.Errs = append(r.Errs, "Contacts: "+err.Error())
				} else {
					r.People, r.PeopleOK = n, true
				}
			}
			if len(filters) > 0 {
				if res, err := u.cli.ImportFilters(filters); err != nil {
					r.Errs = append(r.Errs, "Filters: "+err.Error())
				} else {
					r.Filters = &res
				}
			}
			return r, nil
		}, func(v any, _ error) {
			dialog.Close()
			u.reloadAll()
			if u.afterAccounts != nil {
				u.afterAccounts()
			}
			u.warn("Import", mailwords.ImportSummary(v.(mailwords.ImportOutcome)))
		})
	})
	cancel := widgets.NewButton("Cancel", func() { dialog.Close() })
	dialog = widgets.ShowDialog(u.app, "Import", ui.Column(scroll, status, ui.Row(addFolder, addFile)), cancel, imp)
}
