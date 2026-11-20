package mailtui

import (
	"fmt"

	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"

	"github.com/codemodify/comms-mail/mailcore"
)

// What the window's folder menu and message menu do, in its words,
// through the same comms-maild calls.

func (u *UI) markFolderRead(f mailcore.Folder) {
	u.say("Marking read…")
	u.async(func() (any, error) { return nil, u.cli.MarkFolderRead(f.ID) }, func(_ any, err error) {
		if err != nil {
			u.warn("Mark Folder Read", err.Error())
			return
		}
		u.reloadAll()
		u.say("Folder marked read")
	})
}

// newFolder makes a folder: at the top of the account acted on, or
// inside parent.
func (u *UI) newFolder(parent *mailcore.Folder) {
	account, under, title := u.accountID(), mailcore.FolderID(""), "New Folder"
	if parent != nil {
		account, under, title = parent.AccountID, parent.ID, "New Folder in “"+parent.Name+"”"
	}
	if account == "" {
		u.say("No account yet: Settings › Accounts › Add.")
		return
	}
	u.prompt(title+": folder name", "", func(name string) {
		u.async(func() (any, error) { return u.cli.CreateFolder(account, name, under) }, func(_ any, err error) {
			if err != nil {
				u.warn("New Folder", err.Error())
				return
			}
			u.reloadAll()
			u.say("Created " + name)
		})
	})
}

func (u *UI) renameFolder(f mailcore.Folder) {
	u.prompt("Rename Folder: new name for “"+f.Name+"”", f.Name, func(name string) {
		if name == f.Name {
			return
		}
		u.async(func() (any, error) { return u.cli.RenameFolder(f.ID, name) }, func(_ any, err error) {
			if err != nil {
				u.warn("Rename Folder", err.Error())
				return
			}
			u.reloadAll()
			u.say("Renamed " + f.Name + " to " + name)
		})
	})
}

// moveFolder puts f under parent ("" the top level).
func (u *UI) moveFolder(f mailcore.Folder, parent mailcore.FolderID) {
	u.async(func() (any, error) { return u.cli.MoveFolder(f.ID, parent) }, func(_ any, err error) {
		if err != nil {
			u.warn("Move Folder", err.Error())
			return
		}
		u.reloadAll()
		u.say("Moved " + f.Name)
	})
}

func (u *UI) deleteFolder(f mailcore.Folder) {
	keepActionAccent(widgets.Confirm(u.app, "Delete folder?", fmt.Sprintf("Delete %q and its messages from the server? This cannot be undone.", f.Name),
		[]string{"Delete", "Keep it"}, func(i int) {
			if i != 0 {
				return
			}
			u.async(func() (any, error) { return nil, u.cli.DeleteFolder(f.ID) }, func(_ any, err error) {
				if err != nil {
					u.warn("Delete Folder", err.Error())
					return
				}
				u.folder = mailcore.Folder{}
				u.reloadAll()
				u.say("Deleted " + f.Name)
			})
		}, widgets.DefaultButton(1)))
}

func (u *UI) compactFolder(f mailcore.Folder) {
	u.say("Compacting " + f.Name + "…")
	u.async(func() (any, error) { return nil, u.cli.CompactFolder(f.ID) }, func(_ any, err error) {
		if err != nil {
			u.warn("Compact Folder", err.Error())
			return
		}
		u.reloadAll()
		u.say("Compacted " + f.Name)
	})
}

// emptyTrash deletes every message of the account's Trash, once asked.
func (u *UI) emptyTrash() {
	trash, ok := mailcore.SpecialFolderClient(u.cli, u.accountID(), mailcore.FolderTrash)
	if !ok {
		u.say("No Trash")
		return
	}
	list, _ := u.cli.ListMessages(trash.ID, mailcore.Filter{})
	if len(list) == 0 {
		u.say("Trash is empty")
		return
	}
	keepActionAccent(widgets.Confirm(u.app, "Empty Trash?", fmt.Sprintf("Permanently delete %d messages? (demo store only)", len(list)),
		[]string{"Yes", "No"}, func(i int) {
			if i != 0 {
				u.say("Kept trash")
				return
			}
			ids := make([]mailcore.MessageID, len(list))
			for i, m := range list {
				ids[i] = m.ID
			}
			u.say("Emptying Trash…")
			u.async(func() (any, error) { return nil, u.cli.Delete(ids) }, func(_ any, err error) {
				if err != nil {
					u.warn("Empty Trash", err.Error())
				} else {
					u.say("Trash emptied")
				}
				u.picked = nil
				u.reloadAll()
			})
		}, widgets.DefaultButton(1)))
}

// removeCurrentAccount is Remove Account…: the account acted on.
func (u *UI) removeCurrentAccount() {
	id := u.accountID()
	for _, a := range u.accounts {
		if a.ID == id {
			u.removeAccount(a)
			return
		}
	}
	u.warn("Remove account", "There is no account to remove.")
}

func (u *UI) muteThread() {
	m, ok := u.current()
	if !ok {
		u.say("No message")
		return
	}
	tid := m.ThreadID
	if tid == "" {
		tid = mailcore.ThreadIDOf(m)
	}
	if err := u.cli.MuteThread(tid, true); err != nil {
		u.fail("Mute Thread", err)
		return
	}
	u.say("Muted thread")
	u.reloadMessages()
}

func (u *UI) addVIP() {
	m, ok := u.current()
	if !ok {
		u.say("No message")
		return
	}
	v, err := u.cli.PutVIP(mailcore.VIP{Address: mailcore.ExtractAddr(m.From), Name: mailcore.DisplayName(m.From)})
	if err != nil {
		u.fail("Add sender to VIP", err)
		return
	}
	u.say("VIP: " + v.Address)
}

// keepActionAccent draws a destructive question's action (its first
// button) as the dialog's main action while the safe answer (its second)
// stays the default, focused and pressed by Enter (the owner, 2026-11-20:
// "Delete keeps its accent colour"; goframework R211):
// terminal-ui-widgets' DefaultButton(1) makes the safe one primary too
// (dialog.go, Confirm), so the faces are set back here.
func keepActionAccent(d *widgets.Dialog) *widgets.Dialog {
	var buttons []*widgets.Button
	var walk func(w ui.Widget)
	walk = func(w ui.Widget) {
		if b, ok := w.(*widgets.Button); ok {
			buttons = append(buttons, b)
		}
		if parent, ok := w.(interface{ Children() []ui.Widget }); ok {
			for _, child := range parent.Children() {
				walk(child)
			}
		}
	}
	if d != nil {
		walk(d)
	}
	if len(buttons) >= 2 {
		buttons[0].SetPrimary(true)
		buttons[0].SetDefault(false)
		buttons[1].SetPrimary(false)
		buttons[1].SetDefault(true)
	}
	return d
}
